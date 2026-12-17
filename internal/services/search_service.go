package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"azursql/internal/oracle"
)

type QuickSearchRequest struct {
	TabID           string   `json:"tabId"`
	Owner           string   `json:"owner"`
	SearchValue     string   `json:"searchValue"`
	ExactMatch      bool     `json:"exactMatch"`
	TableFilter     string   `json:"tableFilter"`     // optional LIKE pattern e.g. PPSFC%
	SkipPatterns    []string `json:"skipPatterns"`    // e.g. *_LOG, *TEMP*, *_HIS
	MaxRows         int64    `json:"maxRows"`         // skip tables with NVL(num_rows,0) >= MaxRows (0 = unlimited)
	Workers         int      `json:"workers"`         // 1..8 concurrent worker sessions
	SlowThresholdMs int64    `json:"slowThresholdMs"` // default 2000ms
}

type SearchHit struct {
	Owner      string `json:"owner"`
	TableName  string `json:"tableName"`
	ColumnName string `json:"columnName"`
	MatchCount int64  `json:"matchCount"`
	SampleSQL  string `json:"sampleSql"`
	ElapsedMs  int64  `json:"elapsedMs"`
}

type SlowTableNotice struct {
	Owner     string `json:"owner"`
	TableName string `json:"tableName"`
	NumRows   int64  `json:"numRows"`
	ElapsedMs int64  `json:"elapsedMs"`
}

type QuickSearchSummary struct {
	SearchID      string            `json:"searchId"`
	TotalTables   int               `json:"totalTables"`
	ScannedTables int               `json:"scannedTables"`
	MatchedTables int               `json:"matchedTables"`
	TotalHits     int               `json:"totalHits"`
	ElapsedMs     int64             `json:"elapsedMs"`
	Canceled      bool              `json:"canceled"`
	Hits          []SearchHit       `json:"hits"`
	SlowTables    []SlowTableNotice `json:"slowTables"`
	Error         string            `json:"error"`
}

// SearchService runs multi-threaded 1-pass schema-wide Oracle data searches
// using 1..8 independent worker connections, skip-table wildcard filters, and live event streaming.
type SearchService struct {
	driver   oracle.Driver
	sessions *oracle.SessionManager
	emitter  oracle.EventEmitter
	seq      atomic.Int64

	mu      sync.Mutex
	cancels map[string]context.CancelFunc // key: searchID and tab:<tabID>
}

func NewSearchService(driver oracle.Driver, sessions *oracle.SessionManager, emitter oracle.EventEmitter) *SearchService {
	if emitter == nil {
		emitter = oracle.NoopEmitter{}
	}
	return &SearchService{
		driver:   driver,
		sessions: sessions,
		emitter:  emitter,
		cancels:  make(map[string]context.CancelFunc),
	}
}

func (s *SearchService) CancelSearch(searchID string) {
	s.mu.Lock()
	cancel := s.cancels[searchID]
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *SearchService) CancelTab(tabID string) {
	s.mu.Lock()
	cancel := s.cancels["tab:"+tabID]
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

type searchTableTask struct {
	Owner     string
	TableName string
	NumRows   int64
	HasRows   bool
	Columns   []string
}

// StartQuickSearch runs a parallel 2-step (EXISTS + 15-col COUNT batch) search across schema tables.
func (s *SearchService) StartQuickSearch(ctx context.Context, req QuickSearchRequest) (QuickSearchSummary, error) {
	if strings.TrimSpace(req.TabID) == "" {
		return QuickSearchSummary{}, errors.New("tabId is required")
	}
	if req.SearchValue == "" {
		return QuickSearchSummary{}, errors.New("searchValue is required")
	}
	cfg, info, err := s.sessions.GetTabConnConfig(req.TabID)
	if err != nil {
		return QuickSearchSummary{}, err
	}

	owner := strings.ToUpper(strings.TrimSpace(req.Owner))
	if owner == "" || owner == "MY" {
		owner = strings.ToUpper(strings.TrimSpace(info.Username))
	}
	workers := req.Workers
	if workers < 1 {
		workers = 4
	}
	if workers > 8 {
		workers = 8
	}
	slowMs := req.SlowThresholdMs
	if slowMs <= 0 {
		slowMs = 2000
	}

	searchID := fmt.Sprintf("srch-%d", s.seq.Add(1))
	t0 := time.Now()
	summary := QuickSearchSummary{
		SearchID:   searchID,
		Hits:       make([]SearchHit, 0),
		SlowTables: make([]SlowTableNotice, 0),
	}

	runCtx, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	if prev := s.cancels["tab:"+req.TabID]; prev != nil {
		prev()
	}
	s.cancels[searchID] = cancel
	s.cancels["tab:"+req.TabID] = cancel
	s.mu.Unlock()
	defer func() {
		cancel()
		s.mu.Lock()
		delete(s.cancels, searchID)
		delete(s.cancels, "tab:"+req.TabID)
		s.mu.Unlock()
	}()

	// Discovery session
	discSess, err := s.driver.Open(runCtx, cfg)
	if err != nil {
		summary.Error = err.Error()
		summary.ElapsedMs = time.Since(t0).Milliseconds()
		return summary, nil
	}

	tasks, discErr := discoverSearchTables(runCtx, discSess, owner, req.TableFilter, req.SkipPatterns, req.MaxRows)
	_ = discSess.Close()
	if discErr != nil {
		summary.Canceled = runCtx.Err() != nil
		summary.Error = discErr.Error()
		summary.ElapsedMs = time.Since(t0).Milliseconds()
		return summary, nil
	}

	summary.TotalTables = len(tasks)
	s.emitter.Emit("search:progress", map[string]any{
		"searchId": searchID,
		"tabId":    req.TabID,
		"scanned":  0,
		"total":    len(tasks),
		"hits":     0,
	})

	if len(tasks) == 0 {
		summary.ElapsedMs = time.Since(t0).Milliseconds()
		return summary, nil
	}

	pattern := req.SearchValue
	if !req.ExactMatch {
		pattern = "%" + req.SearchValue + "%"
	}

	numWorkers := workers
	if len(tasks) < numWorkers {
		numWorkers = len(tasks)
	}

	jobCh := make(chan searchTableTask, len(tasks))
	for _, tk := range tasks {
		jobCh <- tk
	}
	close(jobCh)

	var (
		resMu         sync.Mutex
		scannedCount  atomic.Int64
		matchedTables atomic.Int64
		totalHits     atomic.Int64
		wg            sync.WaitGroup
	)

	for w := 0; w < numWorkers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			wSess, openErr := s.driver.Open(runCtx, cfg)
			if openErr != nil {
				return
			}
			defer wSess.Close()

			for task := range jobCh {
				if runCtx.Err() != nil {
					return
				}

				tblT0 := time.Now()
				matched := checkTableMatch(runCtx, wSess, task, req.ExactMatch, pattern)
				step1Ms := time.Since(tblT0).Milliseconds()

				if step1Ms >= slowMs && runCtx.Err() == nil {
					notice := SlowTableNotice{
						Owner:     task.Owner,
						TableName: task.TableName,
						NumRows:   task.NumRows,
						ElapsedMs: step1Ms,
					}
					resMu.Lock()
					summary.SlowTables = append(summary.SlowTables, notice)
					resMu.Unlock()
					s.emitter.Emit("search:slow", map[string]any{
						"searchId": searchID,
						"tabId":    req.TabID,
						"notice":   notice,
					})
				}

				if matched && runCtx.Err() == nil {
					hits := countMatchingColumns(runCtx, wSess, task, req.ExactMatch, req.SearchValue, pattern, step1Ms)
					if len(hits) > 0 {
						matchedTables.Add(1)
						totalHits.Add(int64(len(hits)))
						resMu.Lock()
						summary.Hits = append(summary.Hits, hits...)
						resMu.Unlock()
						for _, h := range hits {
							s.emitter.Emit("search:hit", map[string]any{
								"searchId": searchID,
								"tabId":    req.TabID,
								"hit":      h,
							})
						}
					}
				}

				done := int(scannedCount.Add(1))
				if done%5 == 0 || done == len(tasks) || matched {
					s.emitter.Emit("search:progress", map[string]any{
						"searchId": searchID,
						"tabId":    req.TabID,
						"scanned":  done,
						"total":    len(tasks),
						"hits":     totalHits.Load(),
					})
				}
			}
		}()
	}

	wg.Wait()

	sort.Slice(summary.Hits, func(i, j int) bool {
		if summary.Hits[i].TableName == summary.Hits[j].TableName {
			return summary.Hits[i].ColumnName < summary.Hits[j].ColumnName
		}
		return summary.Hits[i].TableName < summary.Hits[j].TableName
	})

	summary.ScannedTables = int(scannedCount.Load())
	summary.MatchedTables = int(matchedTables.Load())
	summary.TotalHits = len(summary.Hits)
	summary.Canceled = runCtx.Err() != nil
	summary.ElapsedMs = time.Since(t0).Milliseconds()
	return summary, nil
}

func discoverSearchTables(
	ctx context.Context,
	sess oracle.RawSession,
	owner, tableFilter string,
	skipPatterns []string,
	maxRows int64,
) ([]searchTableTask, error) {
	tblFilterUp := strings.ToUpper(strings.TrimSpace(tableFilter))
	args := []any{owner}
	q := `
		SELECT table_name, num_rows
		  FROM all_tables
		 WHERE owner = :1
		   AND temporary = 'N'
		   AND secondary = 'N'
		   AND table_name NOT LIKE 'BIN$%'`
	if tblFilterUp != "" {
		if !strings.Contains(tblFilterUp, "%") && !strings.Contains(tblFilterUp, "_") {
			tblFilterUp += "%"
		}
		q += ` AND table_name LIKE :2`
		args = append(args, tblFilterUp)
	}

	rows, err := sess.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	type rawTbl struct {
		name    string
		numRows int64
		hasRows bool
	}
	candidates := make([]rawTbl, 0, 128)
	for rows.Next() {
		var name string
		var nr sql.NullInt64
		if scanErr := rows.Scan(&name, &nr); scanErr != nil {
			_ = rows.Close()
			return nil, scanErr
		}
		if maxRows > 0 && nr.Valid && nr.Int64 >= maxRows {
			continue
		}
		if matchesAnySkipPattern(name, skipPatterns) {
			continue
		}
		candidates = append(candidates, rawTbl{
			name:    name,
			numRows: nr.Int64,
			hasRows: nr.Valid,
		})
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].hasRows != candidates[j].hasRows {
			return !candidates[i].hasRows
		}
		if candidates[i].numRows != candidates[j].numRows {
			return candidates[i].numRows < candidates[j].numRows
		}
		return candidates[i].name < candidates[j].name
	})

	// Bulk-load text columns for owner
	colArgs := []any{owner}
	colQ := `
		SELECT table_name, column_name
		  FROM all_tab_columns
		 WHERE owner = :1
		   AND data_type IN ('VARCHAR2', 'CHAR', 'NVARCHAR2', 'NCHAR2')`
	if tblFilterUp != "" {
		colQ += ` AND table_name LIKE :2`
		colArgs = append(colArgs, tblFilterUp)
	}
	colQ += ` ORDER BY table_name, column_id`

	colRows, err := sess.QueryContext(ctx, colQ, colArgs...)
	if err != nil {
		return nil, err
	}
	colsByTable := make(map[string][]string, len(candidates))
	for colRows.Next() {
		var tName, cName string
		if scanErr := colRows.Scan(&tName, &cName); scanErr != nil {
			_ = colRows.Close()
			return nil, scanErr
		}
		colsByTable[strings.ToUpper(tName)] = append(colsByTable[strings.ToUpper(tName)], cName)
	}
	_ = colRows.Close()
	if err := colRows.Err(); err != nil {
		return nil, err
	}

	tasks := make([]searchTableTask, 0, len(candidates))
	for _, c := range candidates {
		cols := colsByTable[strings.ToUpper(c.name)]
		if len(cols) == 0 {
			continue
		}
		tasks = append(tasks, searchTableTask{
			Owner:     owner,
			TableName: c.name,
			NumRows:   c.numRows,
			HasRows:   c.hasRows,
			Columns:   cols,
		})
	}
	return tasks, nil
}

func matchesAnySkipPattern(tableName string, patterns []string) bool {
	up := strings.ToUpper(strings.TrimSpace(tableName))
	for _, raw := range patterns {
		pat := strings.ToUpper(strings.TrimSpace(raw))
		if pat == "" {
			continue
		}
		// Convert SQL '%' to '*' just in case user enters either wildcard convention
		glob := strings.ReplaceAll(pat, "%", "*")
		if ok, err := filepath.Match(glob, up); err == nil && ok {
			return true
		}
		// Handle multi-asterisk globs cleanly as fallback
		if wildcardMatch(glob, up) {
			return true
		}
	}
	return false
}

func wildcardMatch(pattern, s string) bool {
	pIdx, sIdx := 0, 0
	starIdx, matchIdx := -1, 0
	for sIdx < len(s) {
		if pIdx < len(pattern) && (pattern[pIdx] == '?' || pattern[pIdx] == s[sIdx]) {
			pIdx++
			sIdx++
		} else if pIdx < len(pattern) && pattern[pIdx] == '*' {
			starIdx = pIdx
			matchIdx = sIdx
			pIdx++
		} else if starIdx != -1 {
			pIdx = starIdx + 1
			matchIdx++
			sIdx = matchIdx
		} else {
			return false
		}
	}
	for pIdx < len(pattern) && pattern[pIdx] == '*' {
		pIdx++
	}
	return pIdx == len(pattern)
}

func checkTableMatch(ctx context.Context, sess oracle.RawSession, task searchTableTask, exact bool, pattern string) bool {
	op := "LIKE"
	if exact {
		op = "="
	}
	target := quoteQualifiedIdent(task.Owner, task.TableName)
	var whereBuf strings.Builder
	for i, col := range task.Columns {
		cond := fmt.Sprintf(`t."%s" %s p.val`, strings.ReplaceAll(col, `"`, `""`), op)
		if whereBuf.Len() > 0 {
			whereBuf.WriteString(" OR ")
		}
		whereBuf.WriteString(cond)

		if whereBuf.Len() > 28000 || i == len(task.Columns)-1 {
			q := fmt.Sprintf(`SELECT 1 FROM DUAL WHERE EXISTS (SELECT 1 FROM %s t, (SELECT :1 AS val FROM DUAL) p WHERE (%s))`,
				target, whereBuf.String())
			rows, err := sess.QueryContext(ctx, q, pattern)
			if err == nil {
				has := rows.Next()
				_ = rows.Close()
				if has {
					return true
				}
			}
			whereBuf.Reset()
		}
	}
	return false
}

func countMatchingColumns(
	ctx context.Context,
	sess oracle.RawSession,
	task searchTableTask,
	exact bool,
	rawValue, pattern string,
	elapsedMs int64,
) []SearchHit {
	op := "LIKE"
	if exact {
		op = "="
	}
	target := quoteQualifiedIdent(task.Owner, task.TableName)
	escapedVal := strings.ReplaceAll(rawValue, "'", "''")
	hits := make([]SearchHit, 0)

	const chunkCols = 15
	for start := 0; start < len(task.Columns); start += chunkCols {
		if ctx.Err() != nil {
			break
		}
		end := start + chunkCols
		if end > len(task.Columns) {
			end = len(task.Columns)
		}
		chunk := task.Columns[start:end]
		exprs := make([]string, len(chunk))
		for i, col := range chunk {
			safeCol := strings.ReplaceAll(col, `"`, `""`)
			exprs[i] = fmt.Sprintf(`COUNT(CASE WHEN t."%s" %s p.val THEN 1 END)`, safeCol, op)
		}
		q := fmt.Sprintf(`SELECT %s FROM %s t, (SELECT :1 AS val FROM DUAL) p`, strings.Join(exprs, ", "), target)
		rows, err := sess.QueryContext(ctx, q, pattern)
		if err != nil {
			continue
		}
		if rows.Next() {
			counts := make([]int64, len(chunk))
			ptrs := make([]any, len(chunk))
			for i := range counts {
				ptrs[i] = &counts[i]
			}
			if scanErr := rows.Scan(ptrs...); scanErr == nil {
				for i, cnt := range counts {
					if cnt <= 0 {
						continue
					}
					col := chunk[i]
					safeCol := strings.ReplaceAll(col, `"`, `""`)
					var sampleSQL string
					if exact {
						sampleSQL = fmt.Sprintf(`SELECT t.*, t.rowid FROM %s t WHERE t."%s" = '%s';`, target, safeCol, escapedVal)
					} else {
						sampleSQL = fmt.Sprintf(`SELECT t.*, t.rowid FROM %s t WHERE t."%s" LIKE '%%%s%%';`, target, safeCol, escapedVal)
					}
					hits = append(hits, SearchHit{
						Owner:      task.Owner,
						TableName:  task.TableName,
						ColumnName: col,
						MatchCount: cnt,
						SampleSQL:  sampleSQL,
						ElapsedMs:  elapsedMs,
					})
				}
			}
		}
		_ = rows.Close()
	}
	return hits
}
