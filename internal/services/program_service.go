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
	"time"

	"azursql/internal/oracle"
	"azursql/internal/sqlparse"
)

type CompileError struct {
	Section    string `json:"section"` // "spec" | "body"
	Owner      string `json:"owner"`
	ObjectName string `json:"objectName"`
	ObjectType string `json:"objectType"`
	Line       int    `json:"line"`
	Position   int    `json:"position"`
	Text       string `json:"text"`
	Attribute  string `json:"attribute"` // "ERROR" | "WARNING"
}

type ProgramSource struct {
	Owner      string         `json:"owner"`
	ObjectName string         `json:"objectName"`
	ObjectType string         `json:"objectType"` // PACKAGE | PROCEDURE | FUNCTION | TRIGGER | TYPE | VIEW
	SpecSource string         `json:"specSource"`
	BodySource string         `json:"bodySource"`
	HasBody    bool           `json:"hasBody"`
	FilePath   string         `json:"filePath"`
	SpecStatus string         `json:"specStatus"`
	BodyStatus string         `json:"bodyStatus"`
	Errors     []CompileError `json:"errors"`
}

type CompileRequest struct {
	Owner      string `json:"owner"`
	ObjectName string `json:"objectName"`
	ObjectType string `json:"objectType"`
	Section    string `json:"section"` // "spec" | "body" | "both"
	SpecSource string `json:"specSource"`
	BodySource string `json:"bodySource"`
}

type CompileResult struct {
	OK         bool           `json:"ok"`
	Owner      string         `json:"owner"`
	ObjectName string         `json:"objectName"`
	ObjectType string         `json:"objectType"`
	SpecStatus string         `json:"specStatus"`
	BodyStatus string         `json:"bodyStatus"`
	Message    string         `json:"message"`
	ElapsedMs  int64          `json:"elapsedMs"`
	Errors     []CompileError `json:"errors"`
}

type InvalidObject struct {
	Owner      string `json:"owner"`
	ObjectName string `json:"objectName"`
	ObjectType string `json:"objectType"`
	Status     string `json:"status"`
}

type InvalidCompileOutcome struct {
	Owner      string `json:"owner"`
	ObjectName string `json:"objectName"`
	ObjectType string `json:"objectType"`
	Status     string `json:"status"`
	ErrorCount int    `json:"errorCount"`
	Message    string `json:"message"`
}

// ProgramService handles loading PL/SQL & View sources from ALL_SOURCE/ALL_VIEWS,
// compiling units with ALL_ERRORS mapping, batch invalid-object compilation,
// and local .pck/.spc/.bdy/.prc/.fnc/.trg/.vw file parsing.
type ProgramService struct {
	sessions *oracle.SessionManager
	emitter  oracle.EventEmitter

	mu             sync.Mutex
	invalidCancels map[string]context.CancelFunc
}

func NewProgramService(sessions *oracle.SessionManager, emitter oracle.EventEmitter) *ProgramService {
	if emitter == nil {
		emitter = oracle.NoopEmitter{}
	}
	return &ProgramService{
		sessions:       sessions,
		emitter:        emitter,
		invalidCancels: make(map[string]context.CancelFunc),
	}
}

func (p *ProgramService) CancelInvalidCompile(tabID string) {
	p.mu.Lock()
	cancel := p.invalidCancels[tabID]
	delete(p.invalidCancels, tabID)
	p.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (p *ProgramService) setInvalidCancel(tabID string, cancel context.CancelFunc) {
	p.mu.Lock()
	if prev := p.invalidCancels[tabID]; prev != nil {
		prev()
	}
	p.invalidCancels[tabID] = cancel
	p.mu.Unlock()
}

func (p *ProgramService) clearInvalidCancel(tabID string) {
	p.mu.Lock()
	delete(p.invalidCancels, tabID)
	p.mu.Unlock()
}

func (p *ProgramService) LoadProgramSource(ctx context.Context, tabID, owner, objectType, objectName string) (ProgramSource, error) {
	if tabID == "" {
		return ProgramSource{}, errors.New("tabId is required")
	}
	sess, err := p.sessions.GetSession(tabID)
	if err != nil {
		return ProgramSource{}, err
	}

	own := strings.ToUpper(strings.TrimSpace(owner))
	if own == "" {
		own, err = queryCurrentUser(ctx, sess)
		if err != nil {
			p.sessions.HandleError(tabID, err)
			return ProgramSource{}, err
		}
	}
	name := strings.ToUpper(strings.TrimSpace(objectName))
	normType, ok := normalizeOracleObjectType(objectType)
	if !ok {
		return ProgramSource{}, fmt.Errorf("unsupported program object type %q", objectType)
	}

	baseType := normType
	if normType == "PACKAGE BODY" {
		baseType = "PACKAGE"
	} else if normType == "TYPE BODY" {
		baseType = "TYPE"
	}

	out := ProgramSource{
		Owner:      own,
		ObjectName: name,
		ObjectType: baseType,
		Errors:     make([]CompileError, 0),
	}

	if baseType == "VIEW" {
		src, err := p.LoadProgramFromSession(ctx, sess, own, "VIEW", name, "spec")
		if err != nil {
			p.sessions.HandleError(tabID, err)
			return ProgramSource{}, err
		}
		out.SpecSource = src
		out.SpecStatus = queryObjectStatus(ctx, sess, own, "VIEW", name)
		errs, _ := queryAllErrors(ctx, sess, own, "VIEW", name, "spec")
		out.Errors = append(out.Errors, errs...)
		return out, nil
	}

	specSrc, specErr := p.LoadProgramFromSession(ctx, sess, own, baseType, name, "spec")
	if specErr == nil {
		out.SpecSource = specSrc
		out.SpecStatus = queryObjectStatus(ctx, sess, own, baseType, name)
		errs, _ := queryAllErrors(ctx, sess, own, baseType, name, "spec")
		out.Errors = append(out.Errors, errs...)
	}

	if baseType == "PACKAGE" || baseType == "TYPE" {
		bodyType := baseType + " BODY"
		bodySrc, bodyErr := p.LoadProgramFromSession(ctx, sess, own, bodyType, name, "body")
		if bodyErr == nil && strings.TrimSpace(bodySrc) != "" {
			out.BodySource = bodySrc
			out.HasBody = true
			out.BodyStatus = queryObjectStatus(ctx, sess, own, bodyType, name)
			bErrs, _ := queryAllErrors(ctx, sess, own, bodyType, name, "body")
			out.Errors = append(out.Errors, bErrs...)
		} else if normType == "PACKAGE BODY" || normType == "TYPE BODY" {
			return ProgramSource{}, bodyErr
		}
	}

	if out.SpecSource == "" && out.BodySource == "" {
		if specErr != nil {
			p.sessions.HandleError(tabID, specErr)
			return ProgramSource{}, specErr
		}
		return ProgramSource{}, fmt.Errorf("no source found for %s %s.%s", baseType, own, name)
	}
	return out, nil
}

// LoadProgramFromSession loads the DDL/source for a single object section using an already open RawSession.
// Reusable for side-by-side Diff comparison against secondary DB connections.
func (p *ProgramService) LoadProgramFromSession(ctx context.Context, sess oracle.RawSession, owner, objectType, objectName, section string) (string, error) {
	if sess == nil {
		return "", errors.New("session is nil")
	}
	own := strings.ToUpper(strings.TrimSpace(owner))
	if own == "" {
		var err error
		own, err = queryCurrentUser(ctx, sess)
		if err != nil {
			return "", err
		}
	}
	name := strings.ToUpper(strings.TrimSpace(objectName))
	normType, ok := normalizeOracleObjectType(objectType)
	if !ok {
		return "", fmt.Errorf("unsupported object type %q", objectType)
	}

	sec := strings.ToLower(strings.TrimSpace(section))
	if sec == "body" {
		if normType == "PACKAGE" {
			normType = "PACKAGE BODY"
		} else if normType == "TYPE" {
			normType = "TYPE BODY"
		}
	} else if sec == "spec" {
		if normType == "PACKAGE BODY" {
			normType = "PACKAGE"
		} else if normType == "TYPE BODY" {
			normType = "TYPE"
		}
	}

	if normType == "VIEW" {
		rows, err := sess.QueryContext(ctx, `SELECT text FROM all_views WHERE owner = :1 AND view_name = :2`, own, name)
		if err == nil {
			defer rows.Close()
			if rows.Next() {
				var vwText sql.NullString
				if scanErr := rows.Scan(&vwText); scanErr == nil && strings.TrimSpace(vwText.String) != "" {
					return fmt.Sprintf("CREATE OR REPLACE FORCE VIEW %s AS\n%s;",
						quoteQualifiedIdent(own, name), strings.TrimSpace(vwText.String)), nil
				}
			}
		}
		// Fallback to DBMS_METADATA.GET_DDL
		ddlRows, ddlErr := sess.QueryContext(ctx, `SELECT DBMS_METADATA.GET_DDL('VIEW', :1, :2) FROM DUAL`, name, own)
		if ddlErr != nil {
			return "", ddlErr
		}
		defer ddlRows.Close()
		if ddlRows.Next() {
			var ddl sql.NullString
			if err := ddlRows.Scan(&ddl); err != nil {
				return "", err
			}
			if strings.TrimSpace(ddl.String) != "" {
				return strings.TrimSpace(ddl.String), nil
			}
		}
		return "", fmt.Errorf("view %s.%s not found", own, name)
	}

	rows, err := sess.QueryContext(
		ctx,
		`SELECT text FROM all_source WHERE owner = :1 AND type = :2 AND name = :3 ORDER BY line ASC`,
		own, normType, name,
	)
	if err != nil {
		return "", err
	}
	defer rows.Close()

	var sb strings.Builder
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return "", err
		}
		sb.WriteString(line)
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	if sb.Len() == 0 {
		return "", fmt.Errorf("no source in ALL_SOURCE for %s %s.%s", normType, own, name)
	}

	raw := sb.String()
	trimmedUpper := strings.ToUpper(strings.TrimLeft(raw, " \t\r\n"))
	if !strings.HasPrefix(trimmedUpper, "CREATE") {
		raw = "CREATE OR REPLACE " + raw
	}
	return raw, nil
}

func (p *ProgramService) CompileProgram(ctx context.Context, tabID string, req CompileRequest) (CompileResult, error) {
	if tabID == "" {
		return CompileResult{}, errors.New("tabId is required")
	}
	sess, err := p.sessions.GetSession(tabID)
	if err != nil {
		return CompileResult{}, err
	}

	t0 := time.Now()
	defaultOwner := strings.ToUpper(strings.TrimSpace(req.Owner))
	if defaultOwner == "" {
		defaultOwner, err = queryCurrentUser(ctx, sess)
		if err != nil {
			p.sessions.HandleError(tabID, err)
			return CompileResult{}, err
		}
	}

	secReq := strings.ToLower(strings.TrimSpace(req.Section))
	if secReq == "" {
		secReq = "spec"
	}

	res := CompileResult{
		OK:         true,
		Owner:      defaultOwner,
		ObjectName: strings.ToUpper(strings.TrimSpace(req.ObjectName)),
		ObjectType: strings.ToUpper(strings.TrimSpace(req.ObjectType)),
		Errors:     make([]CompileError, 0),
	}

	type compileUnit struct {
		section string
		src     string
	}
	units := make([]compileUnit, 0, 2)
	if (secReq == "spec" || secReq == "both") && strings.TrimSpace(req.SpecSource) != "" {
		units = append(units, compileUnit{section: "spec", src: req.SpecSource})
	}
	if (secReq == "body" || secReq == "both") && strings.TrimSpace(req.BodySource) != "" {
		units = append(units, compileUnit{section: "body", src: req.BodySource})
	}
	if len(units) == 0 {
		return CompileResult{}, errors.New("no source code provided to compile")
	}

	for _, u := range units {
		execType := res.ObjectType
		if u.section == "body" {
			if execType == "PACKAGE" || execType == "" {
				execType = "PACKAGE BODY"
			} else if execType == "TYPE" {
				execType = "TYPE BODY"
			}
		}

		unitOwner := defaultOwner
		unitName := res.ObjectName
		if hdr, ok := sqlparse.ExtractProgramHeader(u.src); ok {
			if hdr.Owner != "" {
				unitOwner = hdr.Owner
			}
			if hdr.ObjectName != "" {
				unitName = hdr.ObjectName
			}
			if hdr.ObjectType != "" {
				execType = hdr.ObjectType
			}
		}
		if res.ObjectName == "" {
			res.ObjectName = unitName
		}
		if res.ObjectType == "" {
			res.ObjectType = strings.TrimSuffix(execType, " BODY")
		}
		if res.Owner == "" {
			res.Owner = unitOwner
		}

		ddl := sqlparse.PrepareDDLForExec(u.src, execType)
		_, execErr := sess.ExecContext(ctx, ddl)
		if execErr != nil {
			p.sessions.HandleError(tabID, execErr)
			if oracle.IsDisconnectError(execErr) {
				return CompileResult{}, execErr
			}
		}

		var errs []CompileError
		var status string
		if unitName != "" && execType != "" {
			errs, _ = queryAllErrors(ctx, sess, unitOwner, execType, unitName, u.section)
			status = queryObjectStatus(ctx, sess, unitOwner, execType, unitName)
		}

		if execErr != nil && !isSuccessWithCompError(execErr) && len(errs) == 0 {
			errs = append(errs, CompileError{
				Section:    u.section,
				Owner:      unitOwner,
				ObjectName: unitName,
				ObjectType: execType,
				Line:       1,
				Position:   1,
				Text:       execErr.Error(),
				Attribute:  "ERROR",
			})
			status = "INVALID"
		}

		if u.section == "body" {
			res.BodyStatus = status
		} else {
			res.SpecStatus = status
		}

		for _, ce := range errs {
			if strings.ToUpper(ce.Attribute) != "WARNING" {
				res.OK = false
			}
		}
		if strings.EqualFold(status, "INVALID") || (execErr != nil && !isSuccessWithCompError(execErr)) {
			res.OK = false
		}
		res.Errors = append(res.Errors, errs...)
	}

	// DDL implicitly commits open transactions in Oracle.
	_, _ = p.sessions.CommitTab(tabID)

	res.ElapsedMs = time.Since(t0).Milliseconds()
	if res.OK {
		res.Message = fmt.Sprintf("Compiled %s successfully (%d ms)", res.ObjectName, res.ElapsedMs)
	} else {
		errCnt := 0
		for _, e := range res.Errors {
			if strings.ToUpper(e.Attribute) != "WARNING" {
				errCnt++
			}
		}
		res.Message = fmt.Sprintf("Compiled with %d error(s) (%d ms)", errCnt, res.ElapsedMs)
	}
	return res, nil
}

func (p *ProgramService) ListInvalidObjects(ctx context.Context, tabID, ownerScope string) ([]InvalidObject, error) {
	if tabID == "" {
		return nil, errors.New("tabId is required")
	}
	sess, err := p.sessions.GetSession(tabID)
	if err != nil {
		return nil, err
	}

	scope := strings.ToUpper(strings.TrimSpace(ownerScope))
	if scope == "" {
		scope = "MY"
	}

	const typeFilter = `('VIEW', 'PACKAGE', 'PACKAGE BODY', 'PROCEDURE', 'FUNCTION', 'TRIGGER', 'TYPE', 'TYPE BODY')`
	var query string
	var args []any
	if scope == "MY" {
		query = fmt.Sprintf(`SELECT USER AS owner, object_name, object_type, status
		                       FROM user_objects
		                      WHERE status = 'INVALID'
		                        AND object_type IN %s
		                      ORDER BY object_type ASC, object_name ASC`, typeFilter)
	} else if scope == "ALL" {
		query = fmt.Sprintf(`SELECT owner, object_name, object_type, status
		                       FROM all_objects
		                      WHERE status = 'INVALID'
		                        AND object_type IN %s
		                      ORDER BY owner ASC, object_type ASC, object_name ASC`, typeFilter)
	} else {
		query = fmt.Sprintf(`SELECT owner, object_name, object_type, status
		                       FROM all_objects
		                      WHERE owner = :1
		                        AND status = 'INVALID'
		                        AND object_type IN %s
		                      ORDER BY object_type ASC, object_name ASC`, typeFilter)
		args = []any{scope}
	}

	rows, err := sess.QueryContext(ctx, query, args...)
	if err != nil {
		p.sessions.HandleError(tabID, err)
		return nil, err
	}
	defer rows.Close()

	out := make([]InvalidObject, 0)
	for rows.Next() {
		var it InvalidObject
		if err := rows.Scan(&it.Owner, &it.ObjectName, &it.ObjectType, &it.Status); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

var invalidCompileOrder = map[string]int{
	"TYPE":         1,
	"VIEW":         2,
	"PACKAGE":      3,
	"FUNCTION":     4,
	"PROCEDURE":    5,
	"PACKAGE BODY": 6,
	"TYPE BODY":    7,
	"TRIGGER":      8,
}

func (p *ProgramService) CompileInvalidObjects(ctx context.Context, tabID string, items []InvalidObject) ([]InvalidCompileOutcome, error) {
	if tabID == "" {
		return nil, errors.New("tabId is required")
	}
	sess, err := p.sessions.GetSession(tabID)
	if err != nil {
		return nil, err
	}

	sorted := append([]InvalidObject(nil), items...)
	sort.SliceStable(sorted, func(i, j int) bool {
		oi := invalidCompileOrder[strings.ToUpper(sorted[i].ObjectType)]
		oj := invalidCompileOrder[strings.ToUpper(sorted[j].ObjectType)]
		if oi != oj {
			return oi < oj
		}
		if sorted[i].Owner != sorted[j].Owner {
			return sorted[i].Owner < sorted[j].Owner
		}
		return sorted[i].ObjectName < sorted[j].ObjectName
	})

	runCtx, cancel := context.WithCancel(ctx)
	p.setInvalidCancel(tabID, cancel)
	defer func() {
		cancel()
		p.clearInvalidCancel(tabID)
	}()

	outcomes := make([]InvalidCompileOutcome, 0, len(sorted))
	total := len(sorted)

	for idx, it := range sorted {
		if runCtx.Err() != nil {
			break
		}
		own := strings.ToUpper(strings.TrimSpace(it.Owner))
		name := strings.ToUpper(strings.TrimSpace(it.ObjectName))
		typ := strings.ToUpper(strings.TrimSpace(it.ObjectType))

		stmt, ok := buildAlterCompileSQL(own, typ, name)
		outcome := InvalidCompileOutcome{
			Owner:      own,
			ObjectName: name,
			ObjectType: typ,
		}
		if !ok {
			outcome.Status = "SKIPPED"
			outcome.Message = fmt.Sprintf("unsupported object type %q", typ)
			outcomes = append(outcomes, outcome)
			continue
		}

		_, execErr := sess.ExecContext(runCtx, stmt)
		if execErr != nil {
			p.sessions.HandleError(tabID, execErr)
			if oracle.IsDisconnectError(execErr) {
				outcome.Status = "ERROR"
				outcome.Message = execErr.Error()
				outcomes = append(outcomes, outcome)
				return outcomes, execErr
			}
		}

		status := queryObjectStatus(runCtx, sess, own, typ, name)
		if status == "" {
			if execErr == nil {
				status = "VALID"
			} else {
				status = "INVALID"
			}
		}
		errs, _ := queryAllErrors(runCtx, sess, own, typ, name, "spec")
		outcome.Status = status
		outcome.ErrorCount = len(errs)
		if status == "VALID" {
			outcome.Message = "Valid"
		} else if len(errs) > 0 {
			outcome.Message = fmt.Sprintf("Line %d: %s", errs[0].Line, errs[0].Text)
		} else if execErr != nil {
			outcome.Message = execErr.Error()
		} else {
			outcome.Message = status
		}

		outcomes = append(outcomes, outcome)
		p.emitter.Emit("compiler:invalid-progress", map[string]any{
			"tabId":      tabID,
			"index":      idx + 1,
			"total":      total,
			"owner":      outcome.Owner,
			"objectName": outcome.ObjectName,
			"objectType": outcome.ObjectType,
			"status":     outcome.Status,
			"errorCount": outcome.ErrorCount,
			"message":    outcome.Message,
		})
	}

	return outcomes, nil
}

func buildAlterCompileSQL(owner, objType, name string) (string, bool) {
	target := quoteQualifiedIdent(owner, name)
	switch objType {
	case "VIEW", "PACKAGE", "PROCEDURE", "FUNCTION", "TRIGGER", "TYPE":
		return fmt.Sprintf("ALTER %s %s COMPILE", objType, target), true
	case "PACKAGE BODY":
		return fmt.Sprintf("ALTER PACKAGE %s COMPILE BODY", target), true
	case "TYPE BODY":
		return fmt.Sprintf("ALTER TYPE %s COMPILE BODY", target), true
	default:
		return "", false
	}
}

// ParseProgramFile splits a local .pck/.spc/.bdy/.prc/.fnc/.trg/.vw/.sql file into ProgramSource.
func ParseProgramFile(filePath, content string) ProgramSource {
	ext := strings.ToLower(filepath.Ext(filePath))
	src := ProgramSource{
		FilePath: filePath,
		Errors:   make([]CompileError, 0),
	}

	switch ext {
	case ".bdy":
		src.BodySource = content
		src.HasBody = true
		if hdr, ok := sqlparse.ExtractProgramHeader(content); ok {
			src.Owner = hdr.Owner
			src.ObjectName = hdr.ObjectName
			src.ObjectType = strings.TrimSuffix(hdr.ObjectType, " BODY")
		} else {
			src.ObjectType = "PACKAGE"
		}
		return src
	case ".spc":
		src.SpecSource = content
		src.HasBody = false
		if hdr, ok := sqlparse.ExtractProgramHeader(content); ok {
			src.Owner = hdr.Owner
			src.ObjectName = hdr.ObjectName
			src.ObjectType = strings.TrimSuffix(hdr.ObjectType, " BODY")
		} else {
			src.ObjectType = "PACKAGE"
		}
		return src
	}

	spec, body, hasBody := sqlparse.SplitProgramSections(content)
	if hasBody {
		src.SpecSource = spec
		src.BodySource = body
		src.HasBody = true
		if hdr, ok := sqlparse.ExtractProgramHeader(spec); ok {
			src.Owner = hdr.Owner
			src.ObjectName = hdr.ObjectName
			src.ObjectType = strings.TrimSuffix(hdr.ObjectType, " BODY")
		} else if hdr, ok := sqlparse.ExtractProgramHeader(body); ok {
			src.Owner = hdr.Owner
			src.ObjectName = hdr.ObjectName
			src.ObjectType = strings.TrimSuffix(hdr.ObjectType, " BODY")
		}
		return src
	}

	src.SpecSource = content
	if hdr, ok := sqlparse.ExtractProgramHeader(content); ok {
		src.Owner = hdr.Owner
		src.ObjectName = hdr.ObjectName
		src.ObjectType = hdr.ObjectType
		if src.ObjectType == "PACKAGE" || src.ObjectType == "TYPE" {
			src.HasBody = true
		}
		return src
	}

	switch ext {
	case ".prc":
		src.ObjectType = "PROCEDURE"
	case ".fnc":
		src.ObjectType = "FUNCTION"
	case ".trg":
		src.ObjectType = "TRIGGER"
	case ".vw":
		src.ObjectType = "VIEW"
	case ".pck":
		src.ObjectType = "PACKAGE"
		src.HasBody = true
	default:
		src.ObjectType = "PROCEDURE"
	}
	return src
}

// FormatProgramFile serializes ProgramSource cleanly for saving to disk (.pck combines Spec + / + Body).
func FormatProgramFile(src ProgramSource) string {
	spec := strings.TrimRight(src.SpecSource, " \t\r\n")
	body := strings.TrimRight(src.BodySource, " \t\r\n")
	if body == "" {
		if spec == "" {
			return ""
		}
		return spec + "\n"
	}
	if spec == "" {
		return body + "\n"
	}
	specClean := strings.TrimRight(strings.TrimSuffix(spec, "/"), " \t\r\n")
	bodyClean := strings.TrimRight(strings.TrimSuffix(body, "/"), " \t\r\n")
	return specClean + "\n/\n\n" + bodyClean + "\n/\n"
}

func queryCurrentUser(ctx context.Context, sess oracle.RawSession) (string, error) {
	rows, err := sess.QueryContext(ctx, `SELECT USER FROM DUAL`)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	if rows.Next() {
		var u string
		if err := rows.Scan(&u); err != nil {
			return "", err
		}
		return strings.ToUpper(strings.TrimSpace(u)), nil
	}
	return "", rows.Err()
}

func queryObjectStatus(ctx context.Context, sess oracle.RawSession, owner, objType, name string) string {
	rows, err := sess.QueryContext(
		ctx,
		`SELECT status FROM all_objects WHERE owner = :1 AND object_type = :2 AND object_name = :3`,
		owner, objType, name,
	)
	if err != nil {
		return ""
	}
	defer rows.Close()
	if rows.Next() {
		var s sql.NullString
		if err := rows.Scan(&s); err == nil && s.Valid {
			return strings.ToUpper(strings.TrimSpace(s.String))
		}
	}
	return ""
}

func queryAllErrors(ctx context.Context, sess oracle.RawSession, owner, objType, name, section string) ([]CompileError, error) {
	rows, err := sess.QueryContext(
		ctx,
		`SELECT line, position, text, NVL(attribute, 'ERROR')
		   FROM all_errors
		  WHERE owner = :1 AND type = :2 AND name = :3
		  ORDER BY sequence ASC`,
		owner, objType, name,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]CompileError, 0)
	for rows.Next() {
		var ce CompileError
		if err := rows.Scan(&ce.Line, &ce.Position, &ce.Text, &ce.Attribute); err != nil {
			return out, err
		}
		if ce.Line < 1 {
			ce.Line = 1
		}
		if ce.Position < 1 {
			ce.Position = 1
		}
		ce.Section = section
		ce.Owner = owner
		ce.ObjectType = objType
		ce.ObjectName = name
		ce.Attribute = strings.ToUpper(strings.TrimSpace(ce.Attribute))
		if ce.Attribute == "" {
			ce.Attribute = "ERROR"
		}
		out = append(out, ce)
	}
	return out, rows.Err()
}

func isSuccessWithCompError(err error) bool {
	if err == nil {
		return false
	}
	up := strings.ToUpper(err.Error())
	return strings.Contains(up, "ORA-24344") || strings.Contains(up, "SUCCESS WITH COMPILATION ERROR")
}
