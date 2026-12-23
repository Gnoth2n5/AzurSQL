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

// OutlineItem removed (frontend parses outlines in plsqlOutline.ts).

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
