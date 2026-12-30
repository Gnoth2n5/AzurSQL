package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"cmp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"azursql/internal/oracle"
	"azursql/internal/sqlparse"
	"azursql/internal/storage"

	go_ora "github.com/sijms/go-ora/v2"
)

type BindVariable struct {
	Name      string `json:"name"`
	Type      string `json:"type"`      // String | Integer | Float | Date | CLOB | Cursor
	Direction string `json:"direction"` // IN | OUT | IN OUT
	Value     string `json:"value"`
	IsNull    bool   `json:"isNull"`
}

type GeneratedTestScript struct {
	Script    string         `json:"script"`
	Binds     []BindVariable `json:"binds"`
	ScriptKey string         `json:"scriptKey"`
}

type TestExecuteRequest struct {
	TabID            string         `json:"tabId"`
	Script           string         `json:"script"`
	ScriptKey        string         `json:"scriptKey"`
	Binds            []BindVariable `json:"binds"`
	EnableDBMSOutput bool           `json:"enableDbmsOutput"`
	MaxCursorRows    int            `json:"maxCursorRows"`
}

type TestExecuteResponse struct {
	Binds      []BindVariable            `json:"binds"`
	Cursors    map[string]QueryResultSet `json:"cursors"`
	DBMSOutput []string                  `json:"dbmsOutput"`
	ElapsedMs  int64                     `json:"elapsedMs"`
	DirtyTx    bool                      `json:"dirtyTx"`
	Message    string                    `json:"message"`
	Error      string                    `json:"error"`
}

// TestService powers PL/SQL Test Window script generation from ALL_ARGUMENTS,
// typed bind parameter execution (IN/OUT/IN OUT + SYS_REFCURSOR + CLOB),
// DBMS_OUTPUT capture, and bind history persistence.
type TestService struct {
	sessions *oracle.SessionManager
	repo     *storage.TestRepo

	mu      sync.Mutex
	cancels map[string]context.CancelFunc
}

func NewTestService(sessions *oracle.SessionManager, repo *storage.TestRepo) *TestService {
	return &TestService{
		sessions: sessions,
		repo:     repo,
		cancels:  make(map[string]context.CancelFunc),
	}
}

func (s *TestService) CancelTab(tabID string) {
	s.mu.Lock()
	cancel := s.cancels[tabID]
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *TestService) setCancel(tabID string, cancel context.CancelFunc) {
	s.mu.Lock()
	if prev := s.cancels[tabID]; prev != nil {
		prev()
	}
	s.cancels[tabID] = cancel
	s.mu.Unlock()
}

func (s *TestService) clearCancel(tabID string) {
	s.mu.Lock()
	delete(s.cancels, tabID)
	s.mu.Unlock()
}

func (s *TestService) LoadBindValues(scriptKey string) ([]storage.BindValueRecord, error) {
	if s.repo == nil {
		return nil, nil
	}
	return s.repo.LoadBindValues(scriptKey)
}

type argMeta struct {
	ArgName   string
	Position  int
	Sequence  int
	DataType  string
	InOut     string
	DataScale int
}

// GenerateTestScript builds a ready-to-run PL/SQL anonymous block from ALL_ARGUMENTS
// and restores any saved bind values for that callable unit.
func (s *TestService) GenerateTestScript(
	ctx context.Context,
	tabID, owner, packageName, objectName, overload string,
) (GeneratedTestScript, error) {
	sess, err := s.sessions.GetSession(tabID)
	if err != nil {
		return GeneratedTestScript{}, err
	}
	owner = strings.ToUpper(strings.TrimSpace(owner))
	packageName = strings.ToUpper(strings.TrimSpace(packageName))
	objectName = strings.ToUpper(strings.TrimSpace(objectName))
	overload = strings.TrimSpace(overload)
	if objectName == "" {
		return GeneratedTestScript{}, errors.New("objectName is required")
	}

	var rows *sql.Rows
	if packageName != "" {
		q := `
			SELECT argument_name, position, sequence,
			       data_type, in_out, data_scale
			  FROM all_arguments
			 WHERE owner = :1
			   AND package_name = :2
			   AND object_name = :3
			   AND data_level = 0`
		if overload != "" {
			q += ` AND overload = :4 ORDER BY sequence`
			rows, err = sess.QueryContext(ctx, q, owner, packageName, objectName, overload)
		} else {
			q += ` AND (overload IS NULL OR overload = (SELECT MIN(overload) FROM all_arguments WHERE owner = :4 AND package_name = :5 AND object_name = :6)) ORDER BY sequence`
			rows, err = sess.QueryContext(ctx, q, owner, packageName, objectName, owner, packageName, objectName)
		}
	} else {
		q := `
			SELECT argument_name, position, sequence,
			       data_type, in_out, data_scale
			  FROM all_arguments
			 WHERE owner = :1
			   AND package_name IS NULL
			   AND object_name = :2
			   AND data_level = 0
			 ORDER BY sequence`
		rows, err = sess.QueryContext(ctx, q, owner, objectName)
	}
	if err != nil {
		s.sessions.HandleError(tabID, err)
		return GeneratedTestScript{}, err
	}
	defer rows.Close()

	args := make([]argMeta, 0)
	for rows.Next() {
		var argName, dataType, inOut sql.NullString
		var pos, seq, scale sql.NullInt64
		if err := rows.Scan(&argName, &pos, &seq, &dataType, &inOut, &scale); err != nil {
			return GeneratedTestScript{}, err
		}
		dt := dataType.String
		if dt == "" {
			dt = "VARCHAR2"
		}
		ioDir := inOut.String
		if ioDir == "" {
			ioDir = "IN"
		}
		args = append(args, argMeta{
			ArgName:   argName.String,
			Position:  int(pos.Int64),
			Sequence:  int(seq.Int64),
			DataType:  dt,
			InOut:     ioDir,
			DataScale: int(scale.Int64),
		})
	}
	if err := rows.Err(); err != nil {
		return GeneratedTestScript{}, err
	}

	slices.SortFunc(args, func(a, b argMeta) int {
		return cmp.Compare(a.Sequence, b.Sequence)
	})

	callTarget := objectName
	if owner != "" {
		if packageName != "" {
			callTarget = fmt.Sprintf("%s.%s.%s", owner, packageName, objectName)
		} else {
			callTarget = fmt.Sprintf("%s.%s", owner, objectName)
		}
	} else if packageName != "" {
		callTarget = fmt.Sprintf("%s.%s", packageName, objectName)
	}

	scriptKey := callTarget
	if overload != "" {
		scriptKey += "#" + overload
	}

	savedMap := make(map[string]storage.BindValueRecord)
	if s.repo != nil {
		if saved, err := s.repo.LoadBindValues(scriptKey); err == nil {
			for _, rec := range saved {
				savedMap[strings.ToUpper(rec.VarName)] = rec
			}
		}
	}

	var retArg *argMeta
	params := make([]argMeta, 0, len(args))
	for i := range args {
		if args[i].Position == 0 && args[i].ArgName == "" {
			retArg = &args[i]
		} else if args[i].ArgName != "" {
			params = append(params, args[i])
		}
	}

	binds := make([]BindVariable, 0, len(args))
	bindAssigns := make([]string, 0, len(params))

	if retArg != nil {
		bType := mapOracleArgType(retArg.DataType, retArg.DataScale)
		binds = append(binds, applySavedBind(BindVariable{
			Name:      "result",
			Type:      bType,
			Direction: "OUT",
			IsNull:    false,
		}, savedMap))
	}

	for _, p := range params {
		varName := strings.ToLower(p.ArgName)
		bType := mapOracleArgType(p.DataType, p.DataScale)
		dir := normalizeBindDirection(p.InOut)
		binds = append(binds, applySavedBind(BindVariable{
			Name:      varName,
			Type:      bType,
			Direction: dir,
			IsNull:    dir == "IN",
		}, savedMap))
		bindAssigns = append(bindAssigns, fmt.Sprintf("    %s => :%s", varName, varName))
	}

	var sb strings.Builder
	sb.WriteString("BEGIN\n")
	if retArg != nil {
		sb.WriteString("  :result := ")
	} else {
		sb.WriteString("  ")
	}
	sb.WriteString(callTarget)
	if len(bindAssigns) > 0 {
		sb.WriteString("(\n")
		sb.WriteString(strings.Join(bindAssigns, ",\n"))
		sb.WriteString("\n  )")
	}
	sb.WriteString(";\nEND;\n")

	return GeneratedTestScript{
		Script:    sb.String(),
		Binds:     binds,
		ScriptKey: scriptKey,
	}, nil
}

func applySavedBind(b BindVariable, savedMap map[string]storage.BindValueRecord) BindVariable {
	if rec, ok := savedMap[strings.ToUpper(b.Name)]; ok {
		if b.Direction == "IN" || b.Direction == "IN OUT" {
			b.Value = rec.VarValue
			b.IsNull = rec.IsNull
		}
	}
	return b
}

func mapOracleArgType(dataType string, dataScale int) string {
	up := strings.ToUpper(strings.TrimSpace(dataType))
	switch {
	case strings.Contains(up, "REF CURSOR"):
		return "Cursor"
	case strings.Contains(up, "CLOB"):
		return "CLOB"
	case strings.Contains(up, "DATE") || strings.Contains(up, "TIMESTAMP"):
		return "Date"
	case strings.Contains(up, "FLOAT") || strings.Contains(up, "BINARY_DOUBLE") || strings.Contains(up, "BINARY_FLOAT"):
		return "Float"
	case up == "NUMBER" && dataScale > 0:
		return "Float"
	case up == "NUMBER" || strings.Contains(up, "INT"):
		return "Integer"
	default:
		return "String"
	}
}

func normalizeBindDirection(dir string) string {
	up := strings.ToUpper(strings.TrimSpace(dir))
	switch up {
	case "OUT":
		return "OUT"
	case "IN/OUT", "IN OUT":
		return "IN OUT"
	default:
		return "IN"
	}
}

func normalizeBindType(t string) string {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "integer", "int":
		return "Integer"
	case "float", "number", "decimal":
		return "Float"
	case "date", "datetime", "timestamp":
		return "Date"
	case "clob":
		return "CLOB"
	case "cursor", "refcursor", "sys_refcursor":
		return "Cursor"
	default:
		return "String"
	}
}

type boundOutTarget struct {
	index     int
	bindType  string
	direction string
	strPtr    *string
	intPtr    *int64
	fltPtr    *float64
	timePtr   *time.Time
	clobPtr   *go_ora.Clob
	cursorPtr *go_ora.RefCursor
}

// ExecuteTest runs an anonymous PL/SQL block (or SQL statement) with typed IN/OUT/IN OUT bind parameters,
// captures any OUT SYS_REFCURSORs as VirtualDataGrid-ready QueryResultSets, and drains DBMS_OUTPUT.
func (s *TestService) ExecuteTest(ctx context.Context, req TestExecuteRequest) (TestExecuteResponse, error) {
	if req.TabID == "" {
		return TestExecuteResponse{}, errors.New("tabId is required")
	}
	script := sqlparse.PrepareDDLForExec(req.Script, "PL/SQL")
	if strings.TrimSpace(script) == "" {
		return TestExecuteResponse{}, errors.New("test script is empty")
	}

	sess, err := s.sessions.GetSession(req.TabID)
	if err != nil {
		return TestExecuteResponse{}, err
	}

	maxCursorRows := req.MaxCursorRows
	if maxCursorRows <= 0 {
		maxCursorRows = 10000
	}

	// Filter/sync binds to those actually present (preserving user declarations cleanly)
	binds := make([]BindVariable, len(req.Binds))
	copy(binds, req.Binds)
	for i := range binds {
		binds[i].Name = strings.TrimSpace(binds[i].Name)
		binds[i].Type = normalizeBindType(binds[i].Type)
		binds[i].Direction = normalizeBindDirection(binds[i].Direction)
	}

	runCtx, cancel := context.WithCancel(ctx)
	s.setCancel(req.TabID, cancel)
	defer func() {
		cancel()
		s.clearCancel(req.TabID)
	}()

	t0 := time.Now()
	if err := s.sessions.MarkDirty(context.Background(), req.TabID); err != nil {
		return TestExecuteResponse{
			Binds:     binds,
			Cursors:   map[string]QueryResultSet{},
			ElapsedMs: time.Since(t0).Milliseconds(),
			Error:     err.Error(),
		}, nil
	}

	if req.EnableDBMSOutput {
		if eErr := EnableDBMSOutput(runCtx, sess); eErr != nil {
			s.sessions.HandleError(req.TabID, eErr)
			return TestExecuteResponse{
				Binds:     binds,
				Cursors:   map[string]QueryResultSet{},
				ElapsedMs: time.Since(t0).Milliseconds(),
				DirtyTx:   sess.InTx(),
				Error:     eErr.Error(),
			}, nil
		}
	}

	// Build named arguments and keep references to OUT targets
	scriptLower := strings.ToLower(script)
	usedNames := sqlparse.ExtractBindVariables(script)
	usedSet := make(map[string]bool, len(usedNames))
	for _, nm := range usedNames {
		usedSet[strings.ToLower(nm)] = true
	}

	args := make([]any, 0, len(binds))
	outTargets := make([]boundOutTarget, 0, len(binds))

	for i, b := range binds {
		if b.Name == "" {
			continue
		}
		// Only bind variables that appear in the script (otherwise Oracle ORA-01006 / go-ora unused named param issue)
		if len(usedSet) > 0 && !usedSet[strings.ToLower(b.Name)] && !strings.Contains(scriptLower, ":"+strings.ToLower(b.Name)) {
			continue
		}

		if b.Direction == "IN" {
			val, convErr := parseInBindValue(b)
			if convErr != nil {
				return TestExecuteResponse{
					Binds:     binds,
					Cursors:   map[string]QueryResultSet{},
					ElapsedMs: time.Since(t0).Milliseconds(),
					DirtyTx:   sess.InTx(),
					Error:     fmt.Sprintf("bind :%s: %v", b.Name, convErr),
				}, nil
			}
			args = append(args, sql.Named(b.Name, val))
			continue
		}

		isInOut := b.Direction == "IN OUT"
		switch b.Type {
		case "Cursor":
			var cur go_ora.RefCursor
			args = append(args, sql.Named(b.Name, sql.Out{Dest: &cur}))
			outTargets = append(outTargets, boundOutTarget{index: i, bindType: "Cursor", direction: b.Direction, cursorPtr: &cur})
		case "Integer":
			var v int64
			if isInOut && !b.IsNull && strings.TrimSpace(b.Value) != "" {
				parsed, pErr := strconv.ParseInt(strings.TrimSpace(b.Value), 10, 64)
				if pErr != nil {
					return TestExecuteResponse{
						Binds: binds, Cursors: map[string]QueryResultSet{},
						Error: fmt.Sprintf("bind :%s: invalid integer %q", b.Name, b.Value),
					}, nil
				}
				v = parsed
			}
			args = append(args, sql.Named(b.Name, go_ora.Out{Dest: &v, In: isInOut}))
			outTargets = append(outTargets, boundOutTarget{index: i, bindType: "Integer", direction: b.Direction, intPtr: &v})
		case "Float":
			var v float64
			if isInOut && !b.IsNull && strings.TrimSpace(b.Value) != "" {
				parsed, pErr := strconv.ParseFloat(strings.TrimSpace(b.Value), 64)
				if pErr != nil {
					return TestExecuteResponse{
						Binds: binds, Cursors: map[string]QueryResultSet{},
						Error: fmt.Sprintf("bind :%s: invalid float %q", b.Name, b.Value),
					}, nil
				}
				v = parsed
			}
			args = append(args, sql.Named(b.Name, go_ora.Out{Dest: &v, In: isInOut}))
			outTargets = append(outTargets, boundOutTarget{index: i, bindType: "Float", direction: b.Direction, fltPtr: &v})
		case "Date":
			var v time.Time
			if isInOut && !b.IsNull && strings.TrimSpace(b.Value) != "" {
				parsed, pErr := parseDateBindValue(b.Value)
				if pErr != nil {
					return TestExecuteResponse{
						Binds: binds, Cursors: map[string]QueryResultSet{},
						Error: fmt.Sprintf("bind :%s: %v", b.Name, pErr),
					}, nil
				}
				v = parsed
			}
			args = append(args, sql.Named(b.Name, go_ora.Out{Dest: &v, In: isInOut}))
			outTargets = append(outTargets, boundOutTarget{index: i, bindType: "Date", direction: b.Direction, timePtr: &v})
		case "CLOB":
			var v go_ora.Clob
			if isInOut && !b.IsNull {
				v = go_ora.Clob{String: b.Value, Valid: true}
			}
			args = append(args, sql.Named(b.Name, go_ora.Out{Dest: &v, Size: 1024 * 1024, In: isInOut}))
			outTargets = append(outTargets, boundOutTarget{index: i, bindType: "CLOB", direction: b.Direction, clobPtr: &v})
		default: // String
			var v string
			if isInOut && !b.IsNull {
				v = b.Value
			}
			args = append(args, sql.Named(b.Name, go_ora.Out{Dest: &v, Size: 32767, In: isInOut}))
			outTargets = append(outTargets, boundOutTarget{index: i, bindType: "String", direction: b.Direction, strPtr: &v})
		}
	}

	_, execErr := sess.ExecContext(runCtx, script, args...)
	if execErr != nil {
		s.sessions.HandleError(req.TabID, execErr)
		var dbmsLines []string
		if req.EnableDBMSOutput && !oracle.IsDisconnectError(execErr) {
			dbmsLines, _ = DrainDBMSOutput(context.Background(), sess, 10000)
		}
		return TestExecuteResponse{
			Binds:      binds,
			Cursors:    map[string]QueryResultSet{},
			DBMSOutput: dbmsLines,
			ElapsedMs:  time.Since(t0).Milliseconds(),
			DirtyTx:    sess.InTx(),
			Error:      execErr.Error(),
		}, nil
	}

	// Read OUT / IN OUT values and materialize RefCursors
	cursors := make(map[string]QueryResultSet)
	for _, tgt := range outTargets {
		b := &binds[tgt.index]
		switch tgt.bindType {
		case "Cursor":
			if tgt.cursorPtr != nil {
				rs, cErr := materializeRefCursor(b.Name, tgt.cursorPtr, maxCursorRows)
				if cErr != nil {
					b.Value = "<Cursor Error>"
					rs.Error = cErr.Error()
				} else {
					b.Value = fmt.Sprintf("<Cursor: %d rows>", len(rs.Rows))
				}
				b.IsNull = false
				cursors[b.Name] = rs
			}
		case "Integer":
			b.Value = strconv.FormatInt(*tgt.intPtr, 10)
			b.IsNull = false
		case "Float":
			b.Value = strconv.FormatFloat(*tgt.fltPtr, 'g', -1, 64)
			b.IsNull = false
		case "Date":
			if tgt.timePtr.IsZero() {
				b.Value = ""
				b.IsNull = true
			} else {
				b.Value = tgt.timePtr.Format("2006-01-02 15:04:05")
				b.IsNull = false
			}
		case "CLOB":
			if !tgt.clobPtr.Valid {
				b.Value = ""
				b.IsNull = true
			} else {
				b.Value = tgt.clobPtr.String
				b.IsNull = false
			}
		default:
			b.Value = *tgt.strPtr
			b.IsNull = (*tgt.strPtr == "")
		}
	}

	var dbmsLines []string
	if req.EnableDBMSOutput {
		if lines, dErr := DrainDBMSOutput(runCtx, sess, 50000); dErr == nil {
			dbmsLines = lines
		}
	}

	// Persist latest bind definitions & values
	if s.repo != nil && strings.TrimSpace(req.ScriptKey) != "" {
		recs := make([]storage.BindValueRecord, 0, len(binds))
		for _, b := range binds {
			if b.Name == "" {
				continue
			}
			valToSave := b.Value
			if b.Type == "Cursor" {
				valToSave = ""
			}
			recs = append(recs, storage.BindValueRecord{
				ScriptKey: req.ScriptKey,
				VarName:   b.Name,
				VarType:   b.Type,
				Direction: b.Direction,
				VarValue:  valToSave,
				IsNull:    b.IsNull,
			})
		}
		_ = s.repo.SaveBindValues(req.ScriptKey, recs)
	}

	return TestExecuteResponse{
		Binds:      binds,
		Cursors:    cursors,
		DBMSOutput: dbmsLines,
		ElapsedMs:  time.Since(t0).Milliseconds(),
		DirtyTx:    sess.InTx(),
		Message:    fmt.Sprintf("Test executed in %d ms.", time.Since(t0).Milliseconds()),
	}, nil
}

func parseInBindValue(b BindVariable) (any, error) {
	if b.IsNull {
		switch b.Type {
		case "CLOB":
			return go_ora.Clob{Valid: false}, nil
		default:
			return nil, nil
		}
	}
	switch b.Type {
	case "Integer":
		v, err := strconv.ParseInt(strings.TrimSpace(b.Value), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid integer %q", b.Value)
		}
		return v, nil
	case "Float":
		v, err := strconv.ParseFloat(strings.TrimSpace(b.Value), 64)
		if err != nil {
			return nil, fmt.Errorf("invalid float %q", b.Value)
		}
		return v, nil
	case "Date":
		return parseDateBindValue(b.Value)
	case "CLOB":
		return go_ora.Clob{String: b.Value, Valid: true}, nil
	default:
		return b.Value, nil
	}
}

func parseDateBindValue(raw string) (time.Time, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, errors.New("date value is empty (mark NULL or use YYYY-MM-DD HH:MM:SS)")
	}
	layouts := []string{
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
		"2006-01-02",
		time.RFC3339,
	}
	for _, layout := range layouts {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid date %q (expected YYYY-MM-DD or YYYY-MM-DD HH:MM:SS)", raw)
}

func materializeRefCursor(bindName string, cur *go_ora.RefCursor, maxRows int) (QueryResultSet, error) {
	t0 := time.Now()
	rs := QueryResultSet{
		ResultID:      "cursor-" + bindName,
		Statement:     "SYS_REFCURSOR :" + bindName,
		Kind:          sqlparse.KindQuery,
		RowIDColIndex: -1,
	}
	defer func() { _ = cur.Close() }()

	ds, err := cur.Query()
	if err != nil {
		return rs, err
	}
	if ds == nil {
		rs.Message = "Cursor not opened"
		return rs, nil
	}
	defer ds.Close()

	colNames := ds.Columns()
	cols := make([]ColumnMeta, len(colNames))
	for i, name := range colNames {
		dbType := strings.ToUpper(ds.ColumnTypeDatabaseTypeName(i))
		nullable := true
		if n, ok := ds.ColumnTypeNullable(i); ok {
			nullable = n
		}
		isBinary := strings.Contains(dbType, "BLOB") || strings.Contains(dbType, "RAW") || strings.Contains(dbType, "BYTE")
		isLOB := isBinary || strings.Contains(dbType, "CLOB") || strings.Contains(dbType, "LONG") || strings.Contains(dbType, "XML")
		isRowID := strings.EqualFold(name, "ROWID") || strings.Contains(dbType, "ROWID")
		cols[i] = ColumnMeta{
			Name:         name,
			DatabaseType: dbType,
			Nullable:     nullable,
			IsLOB:        isLOB,
			IsBinary:     isBinary,
			IsRowID:      isRowID,
		}
	}
	rs.Columns = cols

	colCount := len(cols)
	dest := make([]any, colCount)
	ptrs := make([]any, colCount)
	for i := range dest {
		ptrs[i] = &dest[i]
	}

	rows := make([][]CellValue, 0, 64)
	hasMore := false
	for ds.Next_() {
		if len(rows) >= maxRows {
			hasMore = true
			break
		}
		if err := ds.Scan(ptrs...); err != nil {
			return rs, err
		}
		row := make([]CellValue, colCount)
		for i, raw := range dest {
			row[i] = formatCellValue(raw, cols[i])
		}
		rows = append(rows, row)
	}
	if err := ds.Err(); err != nil {
		return rs, err
	}

	rs.Rows = rows
	rs.HasMore = hasMore
	rs.TotalFetched = len(rows)
	rs.ElapsedMs = time.Since(t0).Milliseconds()
	rs.Message = fmt.Sprintf("%d cursor row(s)", len(rows))
	return rs, nil
}
