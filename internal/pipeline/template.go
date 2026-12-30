package pipeline

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"azursql/internal/config"
)

var (
	reNumberLiteral = regexp.MustCompile(`^-?\d+(\.\d+)?$`)
	reExportToken   = regexp.MustCompile(`\{\{\s*([A-Za-z0-9_]+)\s*\}\}|\$\{\s*([A-Za-z0-9_]+)\s*\}`)
	reWinDriveAbs   = regexp.MustCompile(`^[A-Za-z]:[\\/]`)
	reDisallowedRO  = regexp.MustCompile(`\b(INSERT|UPDATE|DELETE|MERGE|DROP|ALTER|TRUNCATE|CREATE|COMMIT|ROLLBACK|GRANT|REVOKE|BEGIN|DECLARE|CALL)\b`)
)

func isIdentStart(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || b == '_'
}

func isIdentChar(b byte) bool {
	return isIdentStart(b) || (b >= '0' && b <= '9') || b == '$'
}

func quoteSQLString(val string) string {
	return "'" + strings.ReplaceAll(val, "'", "''") + "'"
}

func formatParamValue(p ParamDef, raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	switch p.Kind {
	case "", ParamString:
		return quoteSQLString(raw), nil
	case ParamNumber:
		if trimmed == "" || !reNumberLiteral.MatchString(trimmed) {
			return "", fmt.Errorf("parameter :%s must be a valid number (got %q)", p.Key, raw)
		}
		return trimmed, nil
	case ParamCSVStrings:
		parts := strings.FieldsFunc(raw, func(r rune) bool {
			return r == ',' || r == '\n' || r == '\r'
		})
		items := make([]string, 0, len(parts))
		for _, part := range parts {
			item := strings.TrimSpace(part)
			if item != "" {
				items = append(items, quoteSQLString(item))
			}
		}
		if len(items) == 0 {
			return "", fmt.Errorf("parameter :%s requires at least one comma-separated value", p.Key)
		}
		return strings.Join(items, ", "), nil
	case ParamRaw:
		if trimmed == "" {
			return "", fmt.Errorf("parameter :%s cannot be empty", p.Key)
		}
		return trimmed, nil
	default:
		return quoteSQLString(raw), nil
	}
}

// RenderSQL replaces declared :PARAM placeholders outside string literals, comments,
// assignment operators (:=), casts (::), and time masks (HH24:MI:SS).
func RenderSQL(sqlText string, params []ParamDef, values map[string]string) (string, error) {
	lookup := make(map[string]ParamDef, len(params))
	for _, p := range params {
		k := strings.ToUpper(strings.TrimSpace(p.Key))
		if k != "" {
			lookup[k] = p
		}
	}

	valByUpper := make(map[string]string, len(values))
	for k, v := range values {
		valByUpper[strings.ToUpper(strings.TrimSpace(k))] = v
	}

	var b strings.Builder
	b.Grow(len(sqlText) + 64)
	n := len(sqlText)
	for i := 0; i < n; {
		ch := sqlText[i]

		// Line comment: -- ... \n
		if ch == '-' && i+1 < n && sqlText[i+1] == '-' {
			start := i
			i += 2
			for i < n && sqlText[i] != '\n' {
				i++
			}
			b.WriteString(sqlText[start:i])
			continue
		}

		// Block comment: /* ... */
		if ch == '/' && i+1 < n && sqlText[i+1] == '*' {
			start := i
			i += 2
			for i+1 < n && !(sqlText[i] == '*' && sqlText[i+1] == '/') {
				i++
			}
			if i+1 < n {
				i += 2
			} else {
				i = n
			}
			b.WriteString(sqlText[start:i])
			continue
		}

		// Single-quoted string literal (handles '' escapes).
		if ch == '\'' {
			start := i
			i++
			for i < n {
				if sqlText[i] == '\'' {
					if i+1 < n && sqlText[i+1] == '\'' {
						i += 2
						continue
					}
					i++
					break
				}
				i++
			}
			b.WriteString(sqlText[start:i])
			continue
		}

		// Parameter token :NAME (skip :=, ::, and word:word like HH24:MI:SS).
		if ch == ':' && i+1 < n && isIdentStart(sqlText[i+1]) {
			if i > 0 && (sqlText[i-1] == ':' || isIdentChar(sqlText[i-1])) {
				b.WriteByte(ch)
				i++
				continue
			}
			if i+1 < n && sqlText[i+1] == '=' {
				b.WriteByte(ch)
				i++
				continue
			}
			j := i + 1
			for j < n && isIdentChar(sqlText[j]) {
				j++
			}
			ident := sqlText[i+1 : j]
			if p, ok := lookup[strings.ToUpper(ident)]; ok {
				raw, exists := valByUpper[strings.ToUpper(ident)]
				if !exists {
					raw = p.DefaultValue
				}
				formatted, err := formatParamValue(p, raw)
				if err != nil {
					return "", err
				}
				b.WriteString(formatted)
				i = j
				continue
			}
			b.WriteString(sqlText[i:j])
			i = j
			continue
		}

		b.WriteByte(ch)
		i++
	}
	return b.String(), nil
}

func sanitizeFilenameToken(val string) string {
	return config.SanitizeFilename(val, "value", 80)
}

// RenderExportPath substitutes {{KEY}} / ${KEY}, {{timestamp}}, {{date}}, {{time}}, and {{datetime}} tokens,
// sanitizes forbidden Windows filename chars in substituted values, and resolves relative
// paths against defaultDir.
func RenderExportPath(tpl, defaultDir string, values map[string]string, now time.Time) (string, error) {
	trimmed := strings.TrimSpace(tpl)
	if trimmed == "" {
		return "", fmt.Errorf("export file path template is empty")
	}

	valByUpper := make(map[string]string, len(values))
	for k, v := range values {
		valByUpper[strings.ToUpper(strings.TrimSpace(k))] = v
	}

	resolved := reExportToken.ReplaceAllStringFunc(trimmed, func(match string) string {
		sub := reExportToken.FindStringSubmatch(match)
		if len(sub) < 3 {
			return match
		}
		rawKey := sub[1]
		if rawKey == "" {
			rawKey = sub[2]
		}
		key := strings.ToUpper(rawKey)
		switch key {
		case "DATE":
			return now.Format("20060102")
		case "TIME":
			return now.Format("150405")
		case "DATETIME", "TIMESTAMP":
			return now.Format("20060102_150405")
		default:
			if v, ok := valByUpper[key]; ok {
				return sanitizeFilenameToken(v)
			}
			return "unknown"
		}
	})

	resolved = strings.TrimSpace(resolved)
	if resolved == "" {
		return "", fmt.Errorf("resolved export file path is empty")
	}

	isAbs := filepath.IsAbs(resolved) || reWinDriveAbs.MatchString(resolved) || strings.HasPrefix(resolved, `\\`)
	if !isAbs && strings.TrimSpace(defaultDir) != "" {
		return filepath.Join(strings.TrimSpace(defaultDir), resolved), nil
	}
	return resolved, nil
}

// stripSQLCommentsAndStrings replaces comments with spaces and string literals with ''.
func stripSQLCommentsAndStrings(sqlText string) string {
	var b strings.Builder
	b.Grow(len(sqlText))
	n := len(sqlText)
	for i := 0; i < n; {
		ch := sqlText[i]
		if ch == '-' && i+1 < n && sqlText[i+1] == '-' {
			i += 2
			for i < n && sqlText[i] != '\n' {
				i++
			}
			b.WriteByte(' ')
			continue
		}
		if ch == '/' && i+1 < n && sqlText[i+1] == '*' {
			i += 2
			for i+1 < n && !(sqlText[i] == '*' && sqlText[i+1] == '/') {
				i++
			}
			if i+1 < n {
				i += 2
			} else {
				i = n
			}
			b.WriteByte(' ')
			continue
		}
		if ch == '\'' {
			i++
			for i < n {
				if sqlText[i] == '\'' {
					if i+1 < n && sqlText[i+1] == '\'' {
						i += 2
						continue
					}
					i++
					break
				}
				i++
			}
			b.WriteString("''")
			continue
		}
		b.WriteByte(ch)
		i++
	}
	return b.String()
}

// CheckUnsafeDML flags TRUNCATE, DROP, and UPDATE/DELETE statements without a WHERE clause.
// ponytail: token heuristic over stripped SQL; upgrade to full SQL AST if multi-statement PL/SQL blocks need deeper analysis.
func CheckUnsafeDML(sqlText string) UnsafeCheckResult {
	cleaned := strings.ToUpper(strings.Join(strings.Fields(stripSQLCommentsAndStrings(sqlText)), " "))
	cleaned = strings.TrimRight(cleaned, "; ")
	if cleaned == "" {
		return UnsafeCheckResult{}
	}
	if strings.HasPrefix(cleaned, "TRUNCATE ") {
		return UnsafeCheckResult{Unsafe: true, Reason: "TRUNCATE statements are blocked by Unsafe DML Guard."}
	}
	if strings.HasPrefix(cleaned, "DROP ") {
		return UnsafeCheckResult{Unsafe: true, Reason: "DROP statements are blocked by Unsafe DML Guard."}
	}
	if (strings.HasPrefix(cleaned, "UPDATE ") || strings.HasPrefix(cleaned, "DELETE ")) &&
		!strings.Contains(" "+cleaned+" ", " WHERE ") {
		return UnsafeCheckResult{Unsafe: true, Reason: "UPDATE / DELETE statement is missing a WHERE clause."}
	}
	return UnsafeCheckResult{}
}

// IsReadOnlySQL validates that an ad-hoc Quick Check query is a single SELECT/WITH statement.
func IsReadOnlySQL(sqlText string) bool {
	cleaned := strings.ToUpper(strings.Join(strings.Fields(stripSQLCommentsAndStrings(sqlText)), " "))
	cleaned = strings.TrimRight(cleaned, "; ")
	if cleaned == "" {
		return false
	}
	if strings.Contains(cleaned, ";") {
		return false
	}
	if !strings.HasPrefix(cleaned, "SELECT ") && !strings.HasPrefix(cleaned, "WITH ") {
		return false
	}
	return !reDisallowedRO.MatchString(cleaned)
}

// EvaluateCondition evaluates a Condition Gate expression against an actual metric string.
func EvaluateCondition(actual, op, expected string) (bool, error) {
	act := strings.TrimSpace(actual)
	exp := strings.TrimSpace(expected)
	switch strings.TrimSpace(op) {
	case "is_empty":
		return act == "", nil
	case "contains":
		return strings.Contains(strings.ToLower(act), strings.ToLower(exp)), nil
	case "==", "=":
		if af, err1 := strconv.ParseFloat(act, 64); err1 == nil {
			if ef, err2 := strconv.ParseFloat(exp, 64); err2 == nil {
				return af == ef, nil
			}
		}
		return strings.EqualFold(act, exp), nil
	case "!=":
		if af, err1 := strconv.ParseFloat(act, 64); err1 == nil {
			if ef, err2 := strconv.ParseFloat(exp, 64); err2 == nil {
				return af != ef, nil
			}
		}
		return !strings.EqualFold(act, exp), nil
	case ">", ">=", "<", "<=":
		af, err := strconv.ParseFloat(act, 64)
		if err != nil {
			return false, fmt.Errorf("condition actual value %q is not numeric", actual)
		}
		ef, err := strconv.ParseFloat(exp, 64)
		if err != nil {
			return false, fmt.Errorf("condition expected value %q is not numeric", expected)
		}
		switch op {
		case ">":
			return af > ef, nil
		case ">=":
			return af >= ef, nil
		case "<":
			return af < ef, nil
		case "<=":
			return af <= ef, nil
		}
	}
	return false, fmt.Errorf("unsupported condition operator %q", op)
}
