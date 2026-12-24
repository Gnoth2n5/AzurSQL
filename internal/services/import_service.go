package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"azursql/internal/applog"
	"azursql/internal/importer"
	"azursql/internal/oracle"

	go_ora "github.com/sijms/go-ora/v2"
)

// BulkImportRequest configures a native Go Array-Bind normal insert into Oracle.
type BulkImportRequest struct {
	TabID             string                `json:"tabId"`
	Build             importer.BuildRequest `json:"build"`
	BeforeMode        string                `json:"beforeMode"` // keep | delete | truncate
	CommitAfterImport bool                  `json:"commitAfterImport"`
}

// BulkImportResult summarizes a completed, empty, or cancelled bulk import run.
type BulkImportResult struct {
	Target       string `json:"target"`
	TotalRows    int    `json:"totalRows"`
	InsertedRows int    `json:"insertedRows"`
	Batches      int    `json:"batches"`
	BatchSize    int    `json:"batchSize"`
	ElapsedMs    int64  `json:"elapsedMs"`
	Committed    bool   `json:"committed"`
	Cancelled    bool   `json:"cancelled"`
	DirtyTx      bool   `json:"dirtyTx"`
}

// ImportProgressEvent is emitted after each array-bind batch completes.
type ImportProgressEvent struct {
	TabID        string `json:"tabId"`
	Target       string `json:"target"`
	BatchIndex   int    `json:"batchIndex"`
	TotalBatches int    `json:"totalBatches"`
	InsertedRows int    `json:"insertedRows"`
	TotalRows    int    `json:"totalRows"`
}

// ImportService executes Excel/CSV normal imports directly in Go via go-ora Array Bind.
type ImportService struct {
	sessions *oracle.SessionManager
	emitter  oracle.EventEmitter

	mu      sync.Mutex
	cancels map[string]context.CancelFunc
}

func NewImportService(sessions *oracle.SessionManager, emitter oracle.EventEmitter) *ImportService {
	if emitter == nil {
		emitter = oracle.NoopEmitter{}
	}
	return &ImportService{
		sessions: sessions,
		emitter:  emitter,
		cancels:  make(map[string]context.CancelFunc),
	}
}

func (s *ImportService) CancelTab(tabID string) {
	s.mu.Lock()
	cancel := s.cancels[tabID]
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// normalizeNumberForGoOra normalizes a decimal literal into a form go_ora.NewNumberFromString
// encodes without leading-zero exponent bugs (e.g. "0.005" -> "5e-3", "007.50" -> "7.5", "-0.0" -> "0").
func normalizeNumberForGoOra(raw string) string {
	val := strings.TrimSpace(raw)
	if val == "" {
		return "0"
	}
	negative := false
	if val[0] == '-' {
		negative = true
		val = val[1:]
	} else if val[0] == '+' {
		val = val[1:]
	}

	intPart := val
	fracPart := ""
	if dot := strings.IndexByte(val, '.'); dot >= 0 {
		intPart = val[:dot]
		fracPart = val[dot+1:]
	}

	intPart = strings.TrimLeft(intPart, "0")
	fracPart = strings.TrimRight(fracPart, "0")

	if intPart == "" && fracPart == "" {
		return "0"
	}

	sign := ""
	if negative {
		sign = "-"
	}

	if intPart == "" {
		zeros := 0
		for zeros < len(fracPart) && fracPart[zeros] == '0' {
			zeros++
		}
		digits := fracPart[zeros:]
		if len(digits) == 1 {
			return fmt.Sprintf("%s%se-%d", sign, digits, zeros+1)
		}
		return fmt.Sprintf("%s%s.%se-%d", sign, digits[:1], digits[1:], zeros+1)
	}

	if fracPart == "" {
		return sign + intPart
	}
	return sign + intPart + "." + fracPart
}

type preparedBulkCol struct {
	kind       importer.BulkColumnKind
	strings    []sql.NullString
	numbers    []*go_ora.Number
	timestamps []go_ora.NullTimeStamp
}

func (c *preparedBulkCol) sliceArg(start, end int) any {
	if end-start == 1 {
		switch c.kind {
		case importer.BulkColNumber:
			return c.numbers[start]
		case importer.BulkColTimestamp:
			return c.timestamps[start]
		default:
			return c.strings[start]
		}
	}
	switch c.kind {
	case importer.BulkColNumber:
		return c.numbers[start:end]
	case importer.BulkColTimestamp:
		return c.timestamps[start:end]
	default:
		return c.strings[start:end]
	}
}

func convertBulkColumns(cols []importer.BulkColumn, totalRows int) ([]preparedBulkCol, error) {
	out := make([]preparedBulkCol, len(cols))
	for i, col := range cols {
		pc := preparedBulkCol{kind: col.Kind}
		switch col.Kind {
		case importer.BulkColNumber:
			nums := make([]*go_ora.Number, totalRows)
			for r := 0; r < totalRows; r++ {
				if !col.Strings[r].Valid {
					continue
				}
				n, err := go_ora.NewNumberFromString(normalizeNumberForGoOra(col.Strings[r].String))
				if err != nil {
					return nil, fmt.Errorf("row %d column %s: invalid number %q: %w", r+1, col.Name, col.Strings[r].String, err)
				}
				nums[r] = n
			}
			pc.numbers = nums
		case importer.BulkColTimestamp:
			ts := make([]go_ora.NullTimeStamp, totalRows)
			for r := 0; r < totalRows; r++ {
				if !col.Timestamps[r].Valid {
					continue
				}
				ts[r] = go_ora.NullTimeStamp{
					TimeStamp: go_ora.TimeStamp(col.Timestamps[r].Time),
					Valid:     true,
				}
			}
			pc.timestamps = ts
		default:
			pc.strings = col.Strings
		}
		out[i] = pc
	}
	return out, nil
}

func (s *ImportService) ExecuteBulkImport(ctx context.Context, req BulkImportRequest) (BulkImportResult, error) {
	if strings.TrimSpace(req.TabID) == "" {
		return BulkImportResult{}, errors.New("tabId is required")
	}
	sess, err := s.sessions.GetSession(req.TabID)
	if err != nil {
		return BulkImportResult{}, err
	}

	started := time.Now()
	plan, err := importer.PrepareBulkInsert(req.Build)
	if err != nil {
		return BulkImportResult{}, err
	}
	if plan.TotalRows == 0 {
		return BulkImportResult{
			Target:    plan.TargetTable,
			BatchSize: plan.BatchSize,
			ElapsedMs: time.Since(started).Milliseconds(),
			DirtyTx:   sess.InTx(),
		}, nil
	}

	runCtx, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	if prev := s.cancels[req.TabID]; prev != nil {
		prev()
	}
	s.cancels[req.TabID] = cancel
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.cancels, req.TabID)
		s.mu.Unlock()
		cancel()
	}()

	beforeMode := strings.ToLower(strings.TrimSpace(req.BeforeMode))
	switch beforeMode {
	case "truncate":
		if _, err := sess.ExecContext(runCtx, "TRUNCATE TABLE "+plan.TargetTable); err != nil {
			s.sessions.HandleError(req.TabID, err)
			return BulkImportResult{}, fmt.Errorf("TRUNCATE failed: %w", err)
		}
		applog.Warn("IMPORT", "Executed TRUNCATE TABLE target=%s tab=%s", plan.TargetTable, req.TabID)
	case "delete":
		if err := s.sessions.MarkDirty(context.Background(), req.TabID); err != nil {
			return BulkImportResult{}, err
		}
		if _, err := sess.ExecContext(runCtx, "DELETE FROM "+plan.TargetTable); err != nil {
			s.sessions.HandleError(req.TabID, err)
			return BulkImportResult{}, fmt.Errorf("DELETE failed: %w", err)
		}
		applog.Warn("IMPORT", "Executed DELETE FROM target=%s tab=%s", plan.TargetTable, req.TabID)
	}

	if err := s.sessions.MarkDirty(context.Background(), req.TabID); err != nil {
		return BulkImportResult{}, err
	}

	prepCols, err := convertBulkColumns(plan.Columns, plan.TotalRows)
	if err != nil {
		return BulkImportResult{}, err
	}

	// Special case: all columns use static literal SQL expressions with no bind parameters.
	if len(plan.BindCols) == 0 {
		inserted := 0
		for i := 0; i < plan.TotalRows; i++ {
			if runCtx.Err() != nil {
				return BulkImportResult{
					Target:       plan.TargetTable,
					TotalRows:    plan.TotalRows,
					InsertedRows: inserted,
					Batches:      inserted,
					BatchSize:    1,
					ElapsedMs:    time.Since(started).Milliseconds(),
					Cancelled:    true,
					DirtyTx:      sess.InTx(),
				}, nil
			}
			if _, err := sess.ExecContext(runCtx, plan.SQL); err != nil {
				if runCtx.Err() != nil || errors.Is(err, context.Canceled) {
					return BulkImportResult{
						Target:       plan.TargetTable,
						TotalRows:    plan.TotalRows,
						InsertedRows: inserted,
						Batches:      inserted,
						BatchSize:    1,
						ElapsedMs:    time.Since(started).Milliseconds(),
						Cancelled:    true,
						DirtyTx:      sess.InTx(),
					}, nil
				}
				s.sessions.HandleError(req.TabID, err)
				return BulkImportResult{}, fmt.Errorf("row %d failed: %w", i+1, err)
			}
			inserted++
			if inserted%100 == 0 || inserted == plan.TotalRows {
				s.emitter.Emit("import:progress", ImportProgressEvent{
					TabID:        req.TabID,
					Target:       plan.TargetTable,
					BatchIndex:   inserted,
					TotalBatches: plan.TotalRows,
					InsertedRows: inserted,
					TotalRows:    plan.TotalRows,
				})
			}
		}
		committed := false
		dirty := sess.InTx()
		if req.CommitAfterImport {
			info, err := s.sessions.CommitTab(req.TabID)
			if err != nil {
				return BulkImportResult{}, fmt.Errorf("commit failed: %w", err)
			}
			committed = true
			dirty = info.DirtyTx
		}
		elapsedMs := time.Since(started).Milliseconds()
		applog.Info("IMPORT", "Bulk import completed target=%s rows=%d batches=%d batchSize=%d committed=%v elapsedMs=%d",
			plan.TargetTable, inserted, inserted, 1, committed, elapsedMs)
		return BulkImportResult{
			Target:       plan.TargetTable,
			TotalRows:    plan.TotalRows,
			InsertedRows: inserted,
			Batches:      inserted,
			BatchSize:    1,
			ElapsedMs:    elapsedMs,
			Committed:    committed,
			DirtyTx:      dirty,
		}, nil
	}

	totalBatches := (plan.TotalRows + plan.BatchSize - 1) / plan.BatchSize
	args := make([]any, len(plan.BindCols))
	inserted := 0
	batchesDone := 0

	for start := 0; start < plan.TotalRows; start += plan.BatchSize {
		if runCtx.Err() != nil {
			elapsedMs := time.Since(started).Milliseconds()
			applog.Warn("IMPORT", "Bulk import cancelled target=%s inserted=%d/%d batches=%d/%d elapsedMs=%d",
				plan.TargetTable, inserted, plan.TotalRows, batchesDone, totalBatches, elapsedMs)
			return BulkImportResult{
				Target:       plan.TargetTable,
				TotalRows:    plan.TotalRows,
				InsertedRows: inserted,
				Batches:      batchesDone,
				BatchSize:    plan.BatchSize,
				ElapsedMs:    elapsedMs,
				Cancelled:    true,
				DirtyTx:      sess.InTx(),
			}, nil
		}

		end := start + plan.BatchSize
		if end > plan.TotalRows {
			end = plan.TotalRows
		}
		for ai, colIdx := range plan.BindCols {
			args[ai] = prepCols[colIdx].sliceArg(start, end)
		}

		if _, err := sess.ExecContext(runCtx, plan.SQL, args...); err != nil {
			if runCtx.Err() != nil || errors.Is(err, context.Canceled) {
				elapsedMs := time.Since(started).Milliseconds()
				applog.Warn("IMPORT", "Bulk import cancelled mid-batch target=%s inserted=%d/%d batch=%d/%d elapsedMs=%d",
					plan.TargetTable, inserted, plan.TotalRows, batchesDone+1, totalBatches, elapsedMs)
				return BulkImportResult{
					Target:       plan.TargetTable,
					TotalRows:    plan.TotalRows,
					InsertedRows: inserted,
					Batches:      batchesDone,
					BatchSize:    plan.BatchSize,
					ElapsedMs:    elapsedMs,
					Cancelled:    true,
					DirtyTx:      sess.InTx(),
				}, nil
			}
			s.sessions.HandleError(req.TabID, err)
			return BulkImportResult{}, fmt.Errorf("batch %d (rows %d-%d) failed: %w", batchesDone+1, start+1, end, err)
		}

		inserted = end
		batchesDone++
		s.emitter.Emit("import:progress", ImportProgressEvent{
			TabID:        req.TabID,
			Target:       plan.TargetTable,
			BatchIndex:   batchesDone,
			TotalBatches: totalBatches,
			InsertedRows: inserted,
			TotalRows:    plan.TotalRows,
		})
	}

	committed := false
	dirty := sess.InTx()
	if req.CommitAfterImport {
		info, err := s.sessions.CommitTab(req.TabID)
		if err != nil {
			return BulkImportResult{}, fmt.Errorf("commit failed: %w", err)
		}
		committed = true
		dirty = info.DirtyTx
	}

	elapsedMs := time.Since(started).Milliseconds()
	applog.Info("IMPORT", "Bulk import completed target=%s rows=%d batches=%d batchSize=%d committed=%v elapsedMs=%d",
		plan.TargetTable, inserted, batchesDone, plan.BatchSize, committed, elapsedMs)
	return BulkImportResult{
		Target:       plan.TargetTable,
		TotalRows:    plan.TotalRows,
		InsertedRows: inserted,
		Batches:      batchesDone,
		BatchSize:    plan.BatchSize,
		ElapsedMs:    elapsedMs,
		Committed:    committed,
		DirtyTx:      dirty,
	}, nil
}
