package sqlparse

import (
	"strings"
)

// ExtractBindVariables scans Oracle SQL / PL/SQL source and returns unique `:name` bind variable
// identifiers in first-seen order (deduplicated case-insensitively). It skips comments (`--`, `/* ... */`),
// string literals (`'...'`, `q'[...]'`), double-quoted identifiers (`"..."`), assignments (`:=`),
// double-colons (`::`), and trigger correlation prefixes (`:NEW`, `:OLD`).
func ExtractBindVariables(src string) []string {
	n := len(src)
	i := 0
	seen := make(map[string]bool)
	out := make([]string, 0, 8)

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

		// Alternative quote literal q'...' / Q'...'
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
			i = j
			continue
		}

		// Standard string literal '...' (with '' escape)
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
			i = j
			continue
		}

		// Double-quoted identifier "..."
		if c == '"' {
			j := i + 1
			for j < n {
				if src[j] == '"' {
					if j+1 < n && src[j+1] == '"' {
						j += 2
						continue
					}
					j++
					break
				}
				j++
			}
			i = j
			continue
		}

		if c == ':' {
			// Skip ::
			if i+1 < n && src[i+1] == ':' {
				i += 2
				continue
			}
			// Skip := (handled below cleanly, and := doesn't start with word char)
			if i+1 < n && src[i+1] == '=' {
				i += 2
				continue
			}
			if i+1 < n && isBindStartChar(src[i+1]) {
				j := i + 2
				for j < n && isBindContChar(src[j]) {
					j++
				}
				name := src[i+1 : j]
				up := strings.ToUpper(name)
				if up != "NEW" && up != "OLD" && !seen[up] {
					seen[up] = true
					out = append(out, name)
				}
				i = j
				continue
			}
		}

		i++
	}
	return out
}

func isBindStartChar(c byte) bool {
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || c == '_'
}

func isBindContChar(c byte) bool {
	return isBindStartChar(c) || (c >= '0' && c <= '9') || c == '$' || c == '#'
}
