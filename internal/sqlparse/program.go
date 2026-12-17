package sqlparse

import (
	"regexp"
	"strings"
)

// ProgramHeader describes the object header parsed from a CREATE OR REPLACE statement.
type ProgramHeader struct {
	Owner      string `json:"owner"`
	ObjectType string `json:"objectType"` // PACKAGE, PACKAGE BODY, PROCEDURE, FUNCTION, TRIGGER, TYPE, TYPE BODY, VIEW
	ObjectName string `json:"objectName"`
}

// OutlineItem represents a navigable declaration in a PL/SQL or DDL source unit.
type OutlineItem struct {
	Kind      string `json:"kind"` // PACKAGE, PACKAGE BODY, PROCEDURE, FUNCTION, TYPE, SUBTYPE, CURSOR, TRIGGER, VIEW
	Name      string `json:"name"`
	Signature string `json:"signature"`
	Line      int    `json:"line"`    // 1-based
	Col       int    `json:"col"`     // 1-based
	Section   string `json:"section"` // "spec" | "body"
}

func isIdentToken(t token) bool {
	if t.kind == tokWord {
		return true
	}
	return t.kind == tokOther && len(t.text) >= 2 && t.text[0] == '"' && t.text[len(t.text)-1] == '"'
}

func tokenIdentValue(t token) string {
	return trimIdent(t.text)
}

// ExtractProgramHeader parses CREATE [OR REPLACE] [EDITIONABLE|NONEDITIONABLE] [FORCE|NOFORCE]
// <TYPE> [owner.]name from PL/SQL or View DDL.
func ExtractProgramHeader(src string) (ProgramHeader, bool) {
	tokens := lex(src)
	if len(tokens) < 3 {
		return ProgramHeader{}, false
	}

	i := 0
	if tokens[i].kind != tokWord || tokens[i].upper != "CREATE" {
		return ProgramHeader{}, false
	}
	i++

	if i+1 < len(tokens) && tokens[i].upper == "OR" && tokens[i+1].upper == "REPLACE" {
		i += 2
	}
	for i < len(tokens) && tokens[i].kind == tokWord {
		switch tokens[i].upper {
		case "EDITIONABLE", "NONEDITIONABLE", "FORCE", "NOFORCE":
			i++
			continue
		}
		break
	}
	if i >= len(tokens) || tokens[i].kind != tokWord {
		return ProgramHeader{}, false
	}

	objType := ""
	switch tokens[i].upper {
	case "PACKAGE":
		if i+1 < len(tokens) && tokens[i+1].upper == "BODY" {
			objType = "PACKAGE BODY"
			i += 2
		} else {
			objType = "PACKAGE"
			i++
		}
	case "TYPE":
		if i+1 < len(tokens) && tokens[i+1].upper == "BODY" {
			objType = "TYPE BODY"
			i += 2
		} else {
			objType = "TYPE"
			i++
		}
	case "PROCEDURE", "FUNCTION", "TRIGGER", "VIEW":
		objType = tokens[i].upper
		i++
	default:
		return ProgramHeader{}, false
	}

	if i >= len(tokens) || !isIdentToken(tokens[i]) {
		return ProgramHeader{}, false
	}

	first := tokenIdentValue(tokens[i])
	if i+2 < len(tokens) && tokens[i+1].text == "." && isIdentToken(tokens[i+2]) {
		return ProgramHeader{
			Owner:      first,
			ObjectType: objType,
			ObjectName: tokenIdentValue(tokens[i+2]),
		}, true
	}

	return ProgramHeader{
		Owner:      "",
		ObjectType: objType,
		ObjectName: first,
	}, true
}

var reTrailingSlash = regexp.MustCompile(`(?m)^\s*/\s*$`)

// PrepareDDLForExec normalizes editor text for direct execution via go-ora:
// strips standalone SQL*Plus '/' lines, and removes trailing ';' only for non-PLSQL VIEW DDL.
func PrepareDDLForExec(src string, objectType string) string {
	norm := strings.ReplaceAll(src, "\r\n", "\n")
	// Strip standalone '/' terminator lines while keeping strings intact via lex.
	tokens := lex(norm)
	if len(tokens) == 0 {
		return strings.TrimSpace(norm)
	}

	// Find last non-slash token boundary.
	endOff := len(norm)
	for i := len(tokens) - 1; i >= 0; i-- {
		if tokens[i].kind == tokSlashLine {
			endOff = tokens[i].start
			continue
		}
		break
	}
	trimmed := strings.TrimSpace(norm[:endOff])

	normType := strings.ToUpper(strings.TrimSpace(objectType))
	if normType == "" {
		if hdr, ok := ExtractProgramHeader(trimmed); ok {
			normType = hdr.ObjectType
		}
	}

	if normType == "VIEW" {
		// Standard SQL DDL must not end with ';' when executed through database/sql + go-ora.
		subTokens := lex(trimmed)
		for i := len(subTokens) - 1; i >= 0; i-- {
			if subTokens[i].kind == tokSemi {
				trimmed = strings.TrimSpace(trimmed[:subTokens[i].start])
			}
			break
		}
	}
	_ = reTrailingSlash
	return trimmed
}

// SplitProgramSections divides combined source (e.g. a .pck file with Spec and Body)
// into separate Spec and Body sections.
func SplitProgramSections(src string) (spec string, body string, hasBody bool) {
	stmts := Split(src)
	if len(stmts) == 0 {
		return strings.TrimSpace(src), "", false
	}

	var specParts []string
	var bodyParts []string
	for _, st := range stmts {
		txt := strings.TrimSpace(st.Trimmed)
		if txt == "" {
			continue
		}
		if hdr, ok := ExtractProgramHeader(txt); ok && (hdr.ObjectType == "PACKAGE BODY" || hdr.ObjectType == "TYPE BODY") {
			bodyParts = append(bodyParts, txt)
			hasBody = true
			continue
		}
		specParts = append(specParts, txt)
	}

	return strings.Join(specParts, "\n\n"), strings.Join(bodyParts, "\n\n"), hasBody
}

// ExtractOutline scans PL/SQL or View source for declarations (PACKAGE, PROCEDURE, FUNCTION,
// TYPE, SUBTYPE, CURSOR, TRIGGER, VIEW) using the Oracle lexer so comments and strings are ignored.
func ExtractOutline(src string, section string) []OutlineItem {
	tokens := lex(src)
	if len(tokens) == 0 {
		return nil
	}
	lineStarts := computeLineStarts(src)
	items := make([]OutlineItem, 0, 16)

	for i := 0; i < len(tokens); i++ {
		t := tokens[i]
		if t.kind != tokWord {
			continue
		}
		// Skip field/attribute references like rec.type or :old.function
		if i > 0 && (tokens[i-1].text == "." || tokens[i-1].upper == "END" || tokens[i-1].text == ":") {
			continue
		}

		kind := ""
		nameIdx := i + 1
		switch t.upper {
		case "PACKAGE":
			if i+1 < len(tokens) && tokens[i+1].upper == "BODY" {
				kind = "PACKAGE BODY"
				nameIdx = i + 2
			} else {
				kind = "PACKAGE"
			}
		case "TYPE":
			if i+1 < len(tokens) && tokens[i+1].upper == "BODY" {
				kind = "TYPE BODY"
				nameIdx = i + 2
			} else if isTypeDeclaration(tokens, i) {
				kind = "TYPE"
			}
		case "SUBTYPE", "CURSOR", "PROCEDURE", "FUNCTION", "TRIGGER", "VIEW":
			kind = t.upper
		}

		if kind == "" || nameIdx >= len(tokens) || !isIdentToken(tokens[nameIdx]) {
			continue
		}
		// Guard against false-positive SQL keywords like "IS NOT NULL" or "VIEW" inside SELECT/grant
		if (kind == "PROCEDURE" || kind == "FUNCTION" || kind == "TRIGGER" || kind == "VIEW") && !looksLikeDeclStart(tokens, i, kind) {
			continue
		}

		// Handle [owner.]name
		identTok := tokens[nameIdx]
		name := tokenIdentValue(identTok)
		sigStartIdx := nameIdx + 1
		if nameIdx+2 < len(tokens) && tokens[nameIdx+1].text == "." && isIdentToken(tokens[nameIdx+2]) {
			name = name + "." + tokenIdentValue(tokens[nameIdx+2])
			sigStartIdx = nameIdx + 3
		}

		line, col := offsetToLineCol(lineStarts, t.start)
		sig := collectOutlineSignature(tokens, sigStartIdx, kind)
		items = append(items, OutlineItem{
			Kind:      kind,
			Name:      name,
			Signature: sig,
			Line:      line,
			Col:       col,
			Section:   section,
		})
		i = sigStartIdx - 1
	}
	return items
}

func isTypeDeclaration(tokens []token, idx int) bool {
	// Accept TYPE name IS ... or CREATE ... TYPE name ... or TYPE name AS ...
	if idx+2 >= len(tokens) || !isIdentToken(tokens[idx+1]) {
		return false
	}
	// Skip parameter/variable type declarations like "p_id IN TYPE" (usually %TYPE anyway).
	// Valid TYPE declaration has IS, AS, UNDER, OBJECT, or "." (schema.type) shortly after name.
	j := idx + 2
	if j+1 < len(tokens) && tokens[j].text == "." && isIdentToken(tokens[j+1]) {
		j += 2
	}
	if j >= len(tokens) {
		return false
	}
	up := tokens[j].upper
	return up == "IS" || up == "AS" || up == "UNDER" || up == "FORCE" || up == "OID" || tokens[j].text == "("
}

func looksLikeDeclStart(tokens []token, idx int, kind string) bool {
	switch kind {
	case "VIEW", "TRIGGER":
		// Only match top-level CREATE [OR REPLACE] ... VIEW / TRIGGER
		if idx == 0 {
			return false
		}
		for k := idx - 1; k >= 0 && k >= idx-4; k-- {
			if tokens[k].upper == "CREATE" {
				return true
			}
			switch tokens[k].upper {
			case "OR", "REPLACE", "FORCE", "NOFORCE", "EDITIONABLE", "NONEDITIONABLE":
				continue
			default:
				return false
			}
		}
		return false
	case "PROCEDURE", "FUNCTION":
		// Reject PRAGMA RESTRICT_REFERENCES or AUTHID or GRANT EXECUTE ON ... or FROM etc.
		if idx > 0 {
			prev := tokens[idx-1].upper
			if prev == "ON" || prev == "DROP" || prev == "ALTER" || prev == "GRANT" || prev == "REVOKE" {
				return false
			}
		}
		return true
	default:
		return true
	}
}

func collectOutlineSignature(tokens []token, startIdx int, kind string) string {
	if kind != "PROCEDURE" && kind != "FUNCTION" && kind != "CURSOR" {
		return ""
	}
	var sb strings.Builder
	depth := 0
	for i := startIdx; i < len(tokens); i++ {
		t := tokens[i]
		if t.kind == tokSemi || t.kind == tokSlashLine {
			break
		}
		if depth == 0 && t.kind == tokWord {
			if t.upper == "IS" || t.upper == "AS" {
				break
			}
		}
		if t.text == "(" {
			depth++
		} else if t.text == ")" && depth > 0 {
			depth--
		}
		if sb.Len() > 0 {
			prev := tokens[i-1].text
			if t.text != "," && t.text != ")" && prev != "(" {
				sb.WriteByte(' ')
			}
		}
		sb.WriteString(t.text)
		if sb.Len() >= 80 {
			return strings.TrimSpace(sb.String()[:77]) + "..."
		}
	}
	return strings.TrimSpace(sb.String())
}
