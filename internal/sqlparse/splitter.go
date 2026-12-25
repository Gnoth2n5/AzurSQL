package sqlparse

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

type StatementKind string

const (
	KindQuery     StatementKind = "query"
	KindDML       StatementKind = "dml"
	KindPLSQL     StatementKind = "plsql"
	KindDDL       StatementKind = "ddl"
	KindTxControl StatementKind = "tx"
	KindOther     StatementKind = "other"
)

type EditableTarget struct {
	Owner       string `json:"owner"`
	TableName   string `json:"tableName"`
	Alias       string `json:"alias"`
	RawTableRef string `json:"rawTableRef,omitempty"`
	RawAlias    string `json:"rawAlias,omitempty"`
	HasRowID    bool   `json:"hasRowId"`
	IsForUpdate bool   `json:"isForUpdate"`
}

const SyntheticRowIDAlias = "__AZUR_ROWID__"

type Statement struct {
	Text           string          `json:"text"`
	Trimmed        string          `json:"trimmed"`
	StartOffset    int             `json:"startOffset"`
	EndOffset      int             `json:"endOffset"`
	StartLine      int             `json:"startLine"` // 1-based
	StartCol       int             `json:"startCol"`  // 1-based
	EndLine        int             `json:"endLine"`   // 1-based
	EndCol         int             `json:"endCol"`    // 1-based
	Kind           StatementKind   `json:"kind"`
	EditableTarget *EditableTarget `json:"editableTarget,omitempty"`
}

type tokKind int

const (
	tokWord tokKind = iota
	tokSemi
	tokSlashLine
	tokOther
)

type token struct {
	kind  tokKind
	text  string
	upper string
	start int
	end   int
}

// lex tokenizes Oracle SQL/PLSQL while skipping comments and properly handling
// 'a''b', q'[...]', q'(...)', q'{...}', q'<...>', q'!...!', and "IDENT".
func lex(src string) []token {
	tokens := make([]token, 0, 64)
	n := len(src)
	i := 0

	for i < n {
		c := src[i]

		// Line comment --
		if c == '-' && i+1 < n && src[i+1] == '-' {
			i += 2
			for i < n && src[i] != '\n' {
				i++
			}
			continue
		}

		// Block comment /* ... */
		if c == '/' && i+1 < n && src[i+1] == '*' {
			i += 2
			for i+1 < n && !(src[i] == '*' && src[i+1] == '/') {
				i++
			}
			if i+1 < n {
				i += 2
			} else {
				i = n
			}
			continue
		}

		// Standalone '/' on its own line (SQL*Plus / PL/SQL Developer block terminator)
		if c == '/' && isStandaloneSlashLine(src, i) {
			tokens = append(tokens, token{kind: tokSlashLine, text: "/", upper: "/", start: i, end: i + 1})
			i++
			continue
		}

		// Whitespace
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			i++
			continue
		}

		// Alternative quote literal: q'...' / Q'...'
		if (c == 'q' || c == 'Q') && i+2 < n && src[i+1] == '\'' {
			delim := src[i+2]
			endDelim := matchingQuoteEnd(delim)
			j := i + 3
			closed := false
			for j+1 < n {
				if src[j] == endDelim && src[j+1] == '\'' {
					j += 2
					closed = true
					break
				}
				j++
			}
			if !closed {
				j = n
			}
			tokens = append(tokens, token{kind: tokOther, text: src[i:j], start: i, end: j})
			i = j
			continue
		}

		// Standard single-quoted string
		if c == '\'' {
			j := i + 1
			for j < n {
				if src[j] == '\'' {
					if j+1 < n && src[j+1] == '\'' {
						j += 2
						continue
					}
					j++
					break
				}
				j++
			}
			tokens = append(tokens, token{kind: tokOther, text: src[i:j], start: i, end: j})
			i = j
			continue
		}

		// Double-quoted identifier
		if c == '"' {
			j := i + 1
			for j < n && src[j] != '"' {
				j++
			}
			if j < n {
				j++
			}
			tokens = append(tokens, token{kind: tokOther, text: src[i:j], start: i, end: j})
			i = j
			continue
		}

		if c == ';' {
			tokens = append(tokens, token{kind: tokSemi, text: ";", upper: ";", start: i, end: i + 1})
			i++
			continue
		}

		// Word / keyword
		if isWordStart(c) {
			j := i + 1
			for j < n && isWordPart(src[j]) {
				j++
			}
			w := src[i:j]
			tokens = append(tokens, token{
				kind:  tokWord,
				text:  w,
				upper: strings.ToUpper(w),
				start: i,
				end:   j,
			})
			i = j
			continue
		}

		tokens = append(tokens, token{kind: tokOther, text: src[i : i+1], start: i, end: i + 1})
		i++
	}
	return tokens
}

func matchingQuoteEnd(open byte) byte {
	switch open {
	case '[':
		return ']'
	case '(':
		return ')'
	case '{':
		return '}'
	case '<':
		return '>'
	default:
		return open
	}
}

func isStandaloneSlashLine(src string, idx int) bool {
	// Look backwards to start of line
	p := idx - 1
	for p >= 0 && src[p] != '\n' {
		if src[p] != ' ' && src[p] != '\t' && src[p] != '\r' {
			return false
		}
		p--
	}
	// Look forwards to end of line
	q := idx + 1
	for q < len(src) && src[q] != '\n' {
		if src[q] != ' ' && src[q] != '\t' && src[q] != '\r' {
			return false
		}
		q++
	}
	return true
}

func isWordStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_' || b == '$' || b == '#'
}

func isWordPart(b byte) bool {
	return isWordStart(b) || (b >= '0' && b <= '9')
}

var sqlPlusSetOptions = map[string]bool{
	"DEFINE": true, "FEEDBACK": true, "FEED": true, "SCAN": true,
	"ECHO": true, "SERVEROUTPUT": true, "TIMING": true, "TIME": true,
	"VERIFY": true, "VER": true, "HEADING": true, "HEAD": true,
	"PAGESIZE": true, "PAGES": true, "LINESIZE": true, "LINES": true,
	"TRIMSPOOL": true, "TRIMOUT": true, "TERMOUT": true, "AUTOCOMMIT": true,
	"SQLBLANKLINES": true, "LONG": true, "ARRAYSIZE": true, "NUMWIDTH": true,
	"PAUSE": true, "WRAP": true, "TAB": true, "NEWPAGE": true,
	"RECSEP": true, "COLSEP": true, "NULL": true, "ESCAPE": true,
	"CONCAT": true, "APPINFO": true, "CMDSEP": true, "MARKUP": true,
	"UNDERLINE": true, "SPACE": true, "FLAGGER": true, "INSTANCE": true,
}

func skipSQLPlusDirective(src string, tokens []token, idx int) (int, bool) {
	if idx >= len(tokens) || tokens[idx].kind != tokWord {
		return idx, false
	}
	lineEnd := strings.IndexByte(src[tokens[idx].start:], '\n')
	if lineEnd < 0 {
		lineEnd = len(src)
	} else {
		lineEnd += tokens[idx].start
	}
	advanceToLineEnd := func() int {
		k := idx + 1
		for k < len(tokens) && tokens[k].start < lineEnd {
			k++
		}
		return k
	}
	advanceToSemiOrLineEnd := func() int {
		k := idx + 1
		for k < len(tokens) && tokens[k].start < lineEnd {
			if tokens[k].kind == tokSemi {
				return k + 1
			}
			k++
		}
		return k
	}
	switch tokens[idx].upper {
	case "PROMPT", "REM", "REMARK":
		return advanceToLineEnd(), true
	case "SPOOL", "WHENEVER", "DEFINE", "UNDEFINE":
		return advanceToSemiOrLineEnd(), true
	case "SET":
		if idx+1 < len(tokens) && tokens[idx+1].kind == tokWord &&
			tokens[idx+1].start < lineEnd && sqlPlusSetOptions[tokens[idx+1].upper] {
			return advanceToSemiOrLineEnd(), true
		}
	}
	return idx, false
}

// Split divides Oracle SQL/PLSQL source into executable statements while preserving
// multi-statement PL/SQL blocks (DECLARE/BEGIN/CREATE PACKAGE/PROCEDURE/FUNCTION/TRIGGER/TYPE).
func Split(src string) []Statement {
	tokens := lex(src)
	if len(tokens) == 0 {
		return nil
	}

	lineStarts := computeLineStarts(src)
	stmts := make([]Statement, 0)

	i := 0
	for i < len(tokens) {
		// Skip stray terminators
		for i < len(tokens) && (tokens[i].kind == tokSemi || tokens[i].kind == tokSlashLine) {
			i++
		}
		if i >= len(tokens) {
			break
		}
		if nextI, skipped := skipSQLPlusDirective(src, tokens, i); skipped {
			i = nextI
			continue
		}

		startTokIdx := i
		isPLSQL, waitBody := detectBlockStart(tokens, i)

		endBodyOffset := tokens[len(tokens)-1].end
		hasTerminator := false
		nextIdx := len(tokens)

		if !isPLSQL {
			for j := i; j < len(tokens); j++ {
				if tokens[j].kind == tokSemi || tokens[j].kind == tokSlashLine {
					endBodyOffset = tokens[j].start
					hasTerminator = true
					nextIdx = j + 1
					break
				}
			}
		} else {
			// Track PL/SQL block nesting carefully so internal semicolons don't split the block.
			depth := 0
			caseExprDepth := 0
			inStmtCase := false
			sawTopBegin := false
			specOnlyHeader := waitBody // CREATE [OR REPLACE] PACKAGE/PROCEDURE/FUNCTION/TRIGGER/TYPE

			for j := i; j < len(tokens); j++ {
				t := tokens[j]
				if t.kind == tokSlashLine {
					endBodyOffset = t.start
					hasTerminator = true
					nextIdx = j + 1
					break
				}
				if t.kind == tokWord {
					switch t.upper {
					case "DECLARE":
						if depth == 0 {
							depth = 1
						}
					case "BEGIN":
						if !sawTopBegin && depth == 0 {
							depth = 1
							sawTopBegin = true
						} else if !sawTopBegin && depth == 1 && !specOnlyHeader {
							// DECLARE ... BEGIN shares outer depth 1
							sawTopBegin = true
						} else {
							depth++
						}
					case "PACKAGE", "TYPE":
						// Could be package spec (CREATE PACKAGE p IS ... END p;) which has no BEGIN
						if specOnlyHeader && depth == 0 {
							depth = 1
						}
					case "IF":
						// IF inside PL/SQL (not END IF) opens an IF..END IF block
						if depth > 0 && (j == 0 || tokens[j-1].upper != "END") {
							depth++
						}
					case "LOOP":
						// LOOP (not END LOOP) opens a LOOP..END LOOP block
						if depth > 0 && (j == 0 || tokens[j-1].upper != "END") {
							depth++
						}
					case "CASE":
						if depth > 0 && (j == 0 || tokens[j-1].upper != "END") {
							// Heuristic: SQL expression CASE inside assignment/SELECT vs PL/SQL statement CASE
							// Both close with END or END CASE, so track both safely via depth
							if j > 0 && (tokens[j-1].text == "=" || tokens[j-1].upper == "SELECT" || tokens[j-1].upper == "SET" || tokens[j-1].text == "," || tokens[j-1].text == "(") {
								caseExprDepth++
							} else {
								inStmtCase = true
								depth++
							}
						}
					case "END":
						if caseExprDepth > 0 && !(j+1 < len(tokens) && (tokens[j+1].upper == "IF" || tokens[j+1].upper == "LOOP" || tokens[j+1].upper == "CASE")) {
							caseExprDepth--
						} else if depth > 0 {
							depth--
							if inStmtCase && j+1 < len(tokens) && tokens[j+1].upper == "CASE" {
								inStmtCase = false
							}
							if depth == 0 {
								// Advance to ';' after END [name];
								k := j + 1
								for k < len(tokens) && tokens[k].kind != tokSemi && tokens[k].kind != tokSlashLine {
									k++
								}
								if k < len(tokens) && tokens[k].kind == tokSemi {
									// PL/SQL blocks keep trailing ';' when executing via SQL*Plus/go-ora!
									endBodyOffset = tokens[k].end
									nextIdx = k + 1
									// Consume optional trailing '/' on next line so it doesn't linger
									if nextIdx < len(tokens) && tokens[nextIdx].kind == tokSlashLine {
										nextIdx++
									}
								} else if k < len(tokens) && tokens[k].kind == tokSlashLine {
									endBodyOffset = tokens[k].start
									nextIdx = k + 1
								} else {
									endBodyOffset = tokens[len(tokens)-1].end
									nextIdx = len(tokens)
								}
								hasTerminator = true
								j = len(tokens) // break outer
							}
						}
					}
				}
				_ = hasTerminator
			}
			if !hasTerminator {
				endBodyOffset = tokens[len(tokens)-1].end
				nextIdx = len(tokens)
			}
		}

		rawStart := tokens[startTokIdx].start
		if endBodyOffset < rawStart {
			endBodyOffset = rawStart
		}
		rawText := src[rawStart:endBodyOffset]
		trimmed := strings.TrimSpace(rawText)
		if trimmed != "" {
			kind := classifyStatement(tokens[startTokIdx:])
			if kind == KindPLSQL && !strings.HasSuffix(trimmed, ";") {
				// Leave PL/SQL as-is if user omitted ';', Oracle may reject or accept '/' trimmed.
			}
			sl, sc := offsetToLineCol(lineStarts, rawStart)
			el, ec := offsetToLineCol(lineStarts, endBodyOffset)
			var editTarget *EditableTarget
			if kind == KindQuery {
				if et, ok := DetectEditableTable(trimmed); ok {
					editTarget = et
				}
			}
			stmts = append(stmts, Statement{
				Text:           rawText,
				Trimmed:        trimmed,
				StartOffset:    rawStart,
				EndOffset:      endBodyOffset,
				StartLine:      sl,
				StartCol:       sc,
				EndLine:        el,
				EndCol:         ec,
				Kind:           kind,
				EditableTarget: editTarget,
			})
		}
		i = nextIdx
	}

	return stmts
}

func detectBlockStart(tokens []token, idx int) (isPLSQL bool, isCreateObject bool) {
	if idx >= len(tokens) || tokens[idx].kind != tokWord {
		return false, false
	}
	w0 := tokens[idx].upper
	if w0 == "DECLARE" || w0 == "BEGIN" {
		return true, false
	}
	if w0 == "CREATE" {
		// Scan up to 6 words for PACKAGE, PROCEDURE, FUNCTION, TRIGGER, TYPE (not VIEW/TABLE/INDEX)
		limit := idx + 6
		if limit > len(tokens) {
			limit = len(tokens)
		}
		for k := idx + 1; k < limit; k++ {
			u := tokens[k].upper
			switch u {
			case "PACKAGE", "PROCEDURE", "FUNCTION", "TRIGGER", "TYPE":
				return true, true
			case "VIEW", "TABLE", "INDEX", "SYNONYM", "SEQUENCE", "USER", "ROLE":
				return false, false
			}
		}
	}
	return false, false
}

func classifyStatement(toks []token) StatementKind {
	if len(toks) == 0 {
		return KindOther
	}
	u0 := toks[0].upper
	switch u0 {
	case "SELECT", "WITH", "EXPLAIN":
		if u0 == "EXPLAIN" {
			return KindOther
		}
		return KindQuery
	case "INSERT", "UPDATE", "DELETE", "MERGE":
		return KindDML
	case "COMMIT", "ROLLBACK":
		return KindTxControl
	case "DECLARE", "BEGIN":
		return KindPLSQL
	case "CREATE":
		isPL, _ := detectBlockStart(toks, 0)
		if isPL {
			return KindPLSQL
		}
		return KindDDL
	case "ALTER", "DROP", "TRUNCATE", "GRANT", "REVOKE", "COMMENT":
		return KindDDL
	default:
		return KindOther
	}
}

// StatementAtCursor returns the statement at 1-based (line, col), mimicking PL/SQL Developer F8:
// - If cursor falls inside a statement span, returns it.
// - If cursor sits right after a trailing ';' or on whitespace after a statement on the same line, picks that statement.
// - Otherwise picks the statement immediately preceding the cursor, or the first statement if cursor precedes all statements.
func StatementAtCursor(src string, line, col int) (Statement, bool) {
	stmts := Split(src)
	if len(stmts) == 0 {
		return Statement{}, false
	}
	if line < 1 {
		line = 1
	}
	if col < 1 {
		col = 1
	}
	lineStarts := computeLineStarts(src)
	offset := lineColToOffset(src, lineStarts, line, col)

	for _, st := range stmts {
		// Inside statement or right at its trailing semicolon / end of line
		if offset >= st.StartOffset && offset <= st.EndOffset+1 {
			return st, true
		}
	}

	// Find closest preceding statement (skipping only if a blank line clearly separates and cursor is on another statement)
	var prev *Statement
	for idx := range stmts {
		if stmts[idx].StartOffset <= offset {
			prev = &stmts[idx]
		} else {
			break
		}
	}
	if prev != nil {
		// If there is a statement starting right after on the same line, prefer it; otherwise use prev if no later statement or same/next line.
		for idx := range stmts {
			if stmts[idx].StartLine == line && stmts[idx].StartOffset >= offset {
				return stmts[idx], true
			}
		}
		return *prev, true
	}

	return stmts[0], true
}

var (
	reForUpdate = regexp.MustCompile(`(?is)\bFOR\s+UPDATE\b`)
	reHasRowID  = regexp.MustCompile(`(?is)\bROWID\b`)
	reDistinct  = regexp.MustCompile(`(?is)^\s*SELECT\s+(?:ALL\s+)?(?:DISTINCT|UNIQUE)\b`)
	reSingleTbl = regexp.MustCompile(`(?is)\bFROM\s+((?:"[^"]+"|[A-Za-z0-9_$#]+)(?:\s*\.\s*(?:"[^"]+"|[A-Za-z0-9_$#]+))?)(?:\s+(?:AS\s+)?([A-Za-z0-9_$#]+))?(?:\s+(?:WHERE|ORDER|FOR|START|CONNECT|FETCH)\b|\s*$)`)
	reJoinOrSet = regexp.MustCompile(`(?is)\b(JOIN|UNION|INTERSECT|MINUS|GROUP\s+BY)\b`)
)

// maskCommentsAndStrings replaces SQL comments and string literals with spaces
// of identical byte length (preserving '\n') so regex/offset checks match stmt 1:1.
func maskCommentsAndStrings(src string) string {
	b := []byte(src)
	n := len(b)
	i := 0
	for i < n {
		c := b[i]
		if c == '-' && i+1 < n && b[i+1] == '-' {
			b[i] = ' '
			b[i+1] = ' '
			i += 2
			for i < n && b[i] != '\n' {
				b[i] = ' '
				i++
			}
			continue
		}
		if c == '/' && i+1 < n && b[i+1] == '*' {
			b[i] = ' '
			b[i+1] = ' '
			i += 2
			for i+1 < n && !(b[i] == '*' && b[i+1] == '/') {
				if b[i] != '\n' {
					b[i] = ' '
				}
				i++
			}
			if i+1 < n {
				b[i] = ' '
				b[i+1] = ' '
				i += 2
			} else if i < n {
				if b[i] != '\n' {
					b[i] = ' '
				}
				i++
			}
			continue
		}
		if (c == 'q' || c == 'Q') && i+2 < n && b[i+1] == '\'' {
			delim := b[i+2]
			endDelim := matchingQuoteEnd(delim)
			b[i] = ' '
			b[i+1] = ' '
			b[i+2] = ' '
			i += 3
			closed := false
			for i+1 < n {
				if b[i] == endDelim && b[i+1] == '\'' {
					b[i] = ' '
					b[i+1] = ' '
					i += 2
					closed = true
					break
				}
				if b[i] != '\n' {
					b[i] = ' '
				}
				i++
			}
			if !closed {
				for i < n {
					if b[i] != '\n' {
						b[i] = ' '
					}
					i++
				}
			}
			continue
		}
		if c == '\'' {
			b[i] = ' '
			i++
			for i < n {
				if b[i] == '\'' {
					b[i] = ' '
					i++
					if i < n && b[i] == '\'' {
						b[i] = ' '
						i++
						continue
					}
					break
				}
				if b[i] != '\n' {
					b[i] = ' '
				}
				i++
			}
			continue
		}
		i++
	}
	return string(b)
}

func parseSingleTableTarget(stmt string, masked string) (owner, tableName, rawTable, rawAlias, alias string, ok bool) {
	up := strings.ToUpper(strings.TrimSpace(masked))
	if !strings.HasPrefix(up, "SELECT") && !strings.HasPrefix(up, "WITH") {
		return "", "", "", "", "", false
	}
	if reJoinOrSet.MatchString(masked) {
		return "", "", "", "", "", false
	}
	idx := reSingleTbl.FindStringSubmatchIndex(masked)
	if len(idx) < 4 {
		return "", "", "", "", "", false
	}
	rawTable = strings.TrimSpace(stmt[idx[2]:idx[3]])
	if rawTable == "" || strings.Contains(rawTable, "(") {
		return "", "", "", "", "", false
	}
	if dot := strings.IndexByte(rawTable, '.'); dot >= 0 {
		owner = trimIdent(rawTable[:dot])
		tableName = trimIdent(rawTable[dot+1:])
	} else {
		tableName = trimIdent(rawTable)
	}
	if tableName == "" {
		return "", "", "", "", "", false
	}
	if len(idx) >= 6 && idx[4] >= 0 && idx[5] > idx[4] {
		cand := strings.TrimSpace(stmt[idx[4]:idx[5]])
		a := strings.ToUpper(cand)
		switch a {
		case "WHERE", "ORDER", "FOR", "GROUP", "HAVING", "START", "CONNECT", "FETCH", "":
		default:
			rawAlias = cand
			alias = a
		}
	}
	return owner, tableName, rawTable, rawAlias, alias, true
}

// DetectPrimaryTable extracts the single-table owner and name from a SELECT query (even without ROWID/FOR UPDATE)
// so UI grids can display dictionary column metadata, precision, and comments.
// Uses the Oracle lexer at parenthesis depth 0 so JOIN/UNION inside subqueries or CTEs does not reject
// single-table outer queries.
func DetectPrimaryTable(stmt string) (owner, tableName string, ok bool) {
	tokens := lex(stmt)
	if len(tokens) == 0 {
		return "", "", false
	}

	// Single depth-0 pass: reject top-level UNION/INTERSECT/MINUS and find main SELECT + FROM.
	expectMainSelect := tokens[0].kind == tokWord && tokens[0].upper == "WITH"
	selectIdx := -1
	if !expectMainSelect {
		if tokens[0].kind != tokWord || tokens[0].upper != "SELECT" {
			return "", "", false
		}
		selectIdx = 0
	}
	fromIdx := -1
	depth := 0
	for i, tk := range tokens {
		if tk.text == "(" {
			depth++
			continue
		}
		if tk.text == ")" {
			if depth > 0 {
				depth--
			}
			continue
		}
		if depth != 0 || tk.kind != tokWord {
			continue
		}
		switch tk.upper {
		case "UNION", "INTERSECT", "MINUS":
			return "", "", false
		case "SELECT":
			if selectIdx < 0 {
				selectIdx = i
			}
		case "FROM":
			if selectIdx >= 0 && i > selectIdx && fromIdx < 0 {
				fromIdx = i
			}
		}
	}
	if selectIdx < 0 || fromIdx < 0 || fromIdx+1 >= len(tokens) {
		return "", "", false
	}

	isIdent := func(tk token) bool {
		return tk.kind == tokWord || (tk.kind == tokOther && len(tk.text) >= 2 && tk.text[0] == '"')
	}

	k := fromIdx + 1
	if !isIdent(tokens[k]) {
		return "", "", false
	}
	part1 := trimIdent(tokens[k].text)
	k++
	if k+1 < len(tokens) && tokens[k].text == "." && isIdent(tokens[k+1]) {
		owner = part1
		tableName = trimIdent(tokens[k+1].text)
		k += 2
	} else {
		tableName = part1
	}
	if tableName == "" {
		return "", "", false
	}

	// Skip optional @dblink suffix
	if k < len(tokens) && tokens[k].text == "@" {
		k++
		if k < len(tokens) && isIdent(tokens[k]) {
			k++
		}
		for k+1 < len(tokens) && tokens[k].text == "." && isIdent(tokens[k+1]) {
			k += 2
		}
	}

	// Consume optional table alias
	if k < len(tokens) {
		if tokens[k].kind == tokWord && tokens[k].upper == "AS" {
			k++
			if k < len(tokens) && isIdent(tokens[k]) {
				k++
			}
		} else if isIdent(tokens[k]) && !isClauseOrJoinKeyword(tokens[k].upper) {
			k++
		}
	}

	// Reject multi-table FROM list (comma join or explicit JOIN)
	if k < len(tokens) {
		if tokens[k].text == "," {
			return "", "", false
		}
		if tokens[k].kind == tokWord {
			switch tokens[k].upper {
			case "JOIN", "INNER", "LEFT", "RIGHT", "FULL", "CROSS", "NATURAL", "APPLY":
				return "", "", false
			}
		}
	}

	return owner, tableName, true
}

func isClauseOrJoinKeyword(upper string) bool {
	switch upper {
	case "WHERE", "GROUP", "HAVING", "ORDER", "FOR", "START", "CONNECT",
		"FETCH", "OFFSET", "UNION", "INTERSECT", "MINUS",
		"JOIN", "INNER", "LEFT", "RIGHT", "FULL", "CROSS", "NATURAL",
		"PARTITION", "SUBPARTITION", "SAMPLE", "PIVOT", "UNPIVOT", "MODEL",
		"MATCH_RECOGNIZE":
		return true
	}
	return false
}

// DetectEditableTable checks if a SELECT query selects from a single table and includes ROWID or FOR UPDATE.
func DetectEditableTable(stmt string) (*EditableTarget, bool) {
	masked := maskCommentsAndStrings(stmt)
	isForUpd := reForUpdate.MatchString(masked)
	hasRowID := reHasRowID.MatchString(masked)
	if !isForUpd && !hasRowID {
		return nil, false
	}
	if isForUpd && !hasRowID && reDistinct.MatchString(masked) {
		return nil, false
	}
	owner, tbl, rawTable, rawAlias, alias, ok := parseSingleTableTarget(stmt, masked)
	if !ok {
		return nil, false
	}
	return &EditableTarget{
		Owner:       owner,
		TableName:   tbl,
		Alias:       alias,
		RawTableRef: rawTable,
		RawAlias:    rawAlias,
		HasRowID:    hasRowID,
		IsForUpdate: isForUpd,
	}, true
}

// forUpdateOffset returns the byte start offset of the last top-level FOR UPDATE clause
// outside string literals, comments, and parenthesized subqueries, or -1 if absent.
func forUpdateOffset(stmt string) int {
	tokens := lex(stmt)
	depth := 0
	forStart := -1
	for i := 0; i < len(tokens); i++ {
		if tokens[i].text == "(" {
			depth++
			continue
		}
		if tokens[i].text == ")" {
			if depth > 0 {
				depth--
			}
			continue
		}
		if depth == 0 && tokens[i].kind == tokWord && tokens[i].upper == "FOR" {
			if i+1 < len(tokens) && tokens[i+1].kind == tokWord && tokens[i+1].upper == "UPDATE" {
				forStart = tokens[i].start
			}
		}
	}
	return forStart
}

// HasForUpdateClause reports whether a query contains a top-level FOR UPDATE clause
// outside string literals, comments, and parenthesized subqueries.
func HasForUpdateClause(stmt string) bool {
	return forUpdateOffset(stmt) >= 0
}

// RewriteForUpdate optionally strips trailing FOR UPDATE [...] and, when needed, injects a hidden
// ROWIDTOCHAR(<qual>.ROWID) AS "__AZUR_ROWID__" column plus table-qualifies bare '*'.
func RewriteForUpdate(stmt string, target *EditableTarget, keepForUpdate bool) (string, bool) {
	if target == nil || !target.IsForUpdate {
		return stmt, false
	}

	baseSQL := strings.TrimSpace(stmt)
	if !keepForUpdate {
		if off := forUpdateOffset(stmt); off >= 0 {
			baseSQL = strings.TrimSpace(stmt[:off])
		}
	}
	if target.HasRowID {
		return baseSQL, false
	}

	baseTokens := lex(baseSQL)
	if len(baseTokens) == 0 || baseTokens[0].kind != tokWord || baseTokens[0].upper != "SELECT" {
		return baseSQL, false
	}
	if len(baseTokens) > 1 && (baseTokens[1].upper == "DISTINCT" || baseTokens[1].upper == "UNIQUE") {
		return baseSQL, false
	}

	qual := strings.TrimSpace(target.RawAlias)
	if qual == "" {
		qual = strings.TrimSpace(target.RawTableRef)
	}
	if qual == "" {
		qual = target.TableName
	}
	if qual == "" {
		return baseSQL, false
	}

	insertPos := baseTokens[0].end
	// Preserve immediate optimizer hint /*+ ... */ if present after SELECT
	p := insertPos
	for p < len(baseSQL) && (baseSQL[p] == ' ' || baseSQL[p] == '\t' || baseSQL[p] == '\r' || baseSQL[p] == '\n') {
		p++
	}
	if strings.HasPrefix(baseSQL[p:], "/*+") {
		if endHint := strings.Index(baseSQL[p+3:], "*/"); endHint >= 0 {
			insertPos = p + 3 + endHint + 2
		}
	}
	if len(baseTokens) > 1 && baseTokens[1].upper == "ALL" && baseTokens[1].end > insertPos {
		insertPos = baseTokens[1].end
	}

	fromIdx := -1
	depth := 0
	for i := 1; i < len(baseTokens); i++ {
		if baseTokens[i].text == "(" {
			depth++
			continue
		}
		if baseTokens[i].text == ")" {
			if depth > 0 {
				depth--
			}
			continue
		}
		if depth == 0 && baseTokens[i].kind == tokWord && baseTokens[i].upper == "FROM" {
			fromIdx = i
			break
		}
	}
	if fromIdx < 0 {
		return baseSQL, false
	}

	type span struct {
		start int
		end   int
	}
	var starSpans []span
	depth = 0
	for k := 1; k < fromIdx; k++ {
		if baseTokens[k].text == "(" {
			depth++
			continue
		}
		if baseTokens[k].text == ")" {
			if depth > 0 {
				depth--
			}
			continue
		}
		if depth == 0 && baseTokens[k].text == "*" && baseTokens[k].start >= insertPos {
			prevOK := baseTokens[k-1].text != "." && (k == 1 || baseTokens[k-1].upper == "ALL" || baseTokens[k-1].text == ",")
			nextOK := k+1 == fromIdx || baseTokens[k+1].text == ","
			if prevOK && nextOK {
				starSpans = append(starSpans, span{start: baseTokens[k].start, end: baseTokens[k].end})
			}
		}
	}

	rewritten := baseSQL
	for i := len(starSpans) - 1; i >= 0; i-- {
		sp := starSpans[i]
		rewritten = rewritten[:sp.start] + qual + ".*" + rewritten[sp.end:]
	}

	injectExpr := fmt.Sprintf(` ROWIDTOCHAR(%s.ROWID) AS "%s", `, qual, SyntheticRowIDAlias)
	rewritten = rewritten[:insertPos] + injectExpr + strings.TrimLeft(rewritten[insertPos:], " \t")
	return rewritten, true
}

func trimIdent(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return s[1 : len(s)-1]
	}
	return strings.ToUpper(s)
}

func computeLineStarts(s string) []int {
	starts := []int{0}
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}

func offsetToLineCol(lineStarts []int, off int) (int, int) {
	lo, hi := 0, len(lineStarts)-1
	for lo <= hi {
		mid := (lo + hi) / 2
		if lineStarts[mid] <= off {
			lo = mid + 1
		} else {
			hi = mid - 1
		}
	}
	lineIdx := hi
	if lineIdx < 0 {
		lineIdx = 0
	}
	return lineIdx + 1, (off - lineStarts[lineIdx]) + 1
}

func lineColToOffset(src string, lineStarts []int, line, col int) int {
	idx := line - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(lineStarts) {
		return len(src)
	}
	off := lineStarts[idx] + (col - 1)
	if off > len(src) {
		return len(src)
	}
	if off < 0 {
		return 0
	}
	// Clamp within Unicode runes gently
	for off < len(src) && !utf8Start(src[off]) {
		off++
	}
	_ = unicode.IsSpace
	return off
}

func utf8Start(b byte) bool {
	return (b & 0xC0) != 0x80
}
