package tns

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// TNSEntry represents a parsed alias descriptor from tnsnames.ora.
type TNSEntry struct {
	Alias         string   `json:"alias"`
	RawDescriptor string   `json:"rawDescriptor"`
	Host          string   `json:"host"`
	Port          string   `json:"port"`
	ServiceName   string   `json:"serviceName"`
	SID           string   `json:"sid"`
	Addresses     []string `json:"addresses"`
}

var (
	reHost        = regexp.MustCompile(`(?i)\(\s*HOST\s*=\s*([^)\s]+)\s*\)`)
	rePort        = regexp.MustCompile(`(?i)\(\s*PORT\s*=\s*([^)\s]+)\s*\)`)
	reServiceName = regexp.MustCompile(`(?i)\(\s*SERVICE_NAME\s*=\s*([^)\s]+)\s*\)`)
	reSID         = regexp.MustCompile(`(?i)\(\s*SID\s*=\s*([^)\s]+)\s*\)`)
)

// ParseFile reads and parses a tnsnames.ora file.
func ParseFile(path string) ([]TNSEntry, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read tnsnames.ora %s: %w", path, err)
	}
	return Parse(string(b))
}

// Parse parses tnsnames.ora content supporting multi-line blocks, # comments,
// comma-separated aliases (ALIAS1, ALIAS2 = (...)), nested parentheses,
// ADDRESS_LIST, SID, and SERVICE_NAME.
func Parse(content string) ([]TNSEntry, error) {
	cleaned := stripComments(content)
	entries := make([]TNSEntry, 0)

	i := 0
	n := len(cleaned)
	for i < n {
		// Skip whitespace
		for i < n && isSpace(cleaned[i]) {
			i++
		}
		if i >= n {
			break
		}

		// Read left-hand side up to '='
		eqIdx := -1
		start := i
		for i < n {
			if cleaned[i] == '=' {
				eqIdx = i
				i++
				break
			}
			if cleaned[i] == '(' {
				return nil, fmt.Errorf("unexpected '(' before '=' near offset %d", i)
			}
			i++
		}
		if eqIdx < 0 {
			rest := strings.TrimSpace(cleaned[start:])
			if rest != "" {
				return nil, fmt.Errorf("expected '=' after alias %q", rest)
			}
			break
		}

		aliasPart := strings.TrimSpace(cleaned[start:eqIdx])
		if aliasPart == "" {
			return nil, fmt.Errorf("empty alias before '=' at offset %d", eqIdx)
		}

		// Skip whitespace before '('
		for i < n && isSpace(cleaned[i]) {
			i++
		}
		if i >= n || cleaned[i] != '(' {
			return nil, fmt.Errorf("expected '(' starting descriptor for alias %q", aliasPart)
		}

		descStart := i
		depth := 0
		for i < n {
			if cleaned[i] == '(' {
				depth++
			} else if cleaned[i] == ')' {
				depth--
				if depth == 0 {
					i++
					break
				}
			}
			i++
		}
		if depth != 0 {
			return nil, fmt.Errorf("unbalanced parentheses in descriptor for alias %q", aliasPart)
		}

		rawDesc := strings.TrimSpace(cleaned[descStart:i])
		meta := extractMeta(rawDesc)
		aliases := strings.Split(aliasPart, ",")
		for _, a := range aliases {
			name := strings.TrimSpace(a)
			if name == "" {
				continue
			}
			entry := meta
			entry.Alias = name
			entry.RawDescriptor = rawDesc
			entries = append(entries, entry)
		}
	}

	return entries, nil
}

func stripComments(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	lines := strings.Split(s, "\n")
	for idx, ln := range lines {
		if cIdx := strings.IndexByte(ln, '#'); cIdx >= 0 {
			lines[idx] = ln[:cIdx]
		}
	}
	return strings.Join(lines, "\n")
}

func isSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}

func extractMeta(rawDesc string) TNSEntry {
	var e TNSEntry
	hosts := reHost.FindAllStringSubmatch(rawDesc, -1)
	ports := rePort.FindAllStringSubmatch(rawDesc, -1)
	for idx, h := range hosts {
		hostVal := strings.TrimSpace(h[1])
		portVal := "1521"
		if idx < len(ports) {
			portVal = strings.TrimSpace(ports[idx][1])
		} else if len(ports) > 0 {
			portVal = strings.TrimSpace(ports[0][1])
		}
		if e.Host == "" {
			e.Host = hostVal
			e.Port = portVal
		}
		e.Addresses = append(e.Addresses, hostVal+":"+portVal)
	}
	if m := reServiceName.FindStringSubmatch(rawDesc); len(m) > 1 {
		e.ServiceName = strings.TrimSpace(m[1])
	}
	if m := reSID.FindStringSubmatch(rawDesc); len(m) > 1 {
		e.SID = strings.TrimSpace(m[1])
	}
	return e
}

func isNetworkPath(p string) bool {
	return strings.HasPrefix(p, `\\`) || strings.HasPrefix(p, "//")
}

func collectExisting(candidates []string) []string {
	seen := make(map[string]struct{}, len(candidates))
	found := make([]string, 0, len(candidates))
	for _, c := range candidates {
		abs, err := filepath.Abs(c)
		if err != nil {
			continue
		}
		key := strings.ToLower(abs)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		if info, err := os.Stat(abs); err == nil && !info.IsDir() {
			found = append(found, abs)
		}
	}
	return found
}

// DiscoverFiles locates candidate tnsnames.ora files in 3 phased tiers with early return
// so startup avoids expensive PATH/Windows glob scans and SMB hangs on UNC paths.
func DiscoverFiles(customPath, exeDir, dataDir string) []string {
	addCandidate := func(dst *[]string, p string) {
		p = strings.TrimSpace(p)
		if p == "" || isNetworkPath(p) {
			return
		}
		if strings.HasSuffix(strings.ToLower(p), ".ora") {
			*dst = append(*dst, p)
			return
		}
		info, err := os.Stat(p)
		if err == nil && !info.IsDir() {
			*dst = append(*dst, p)
			return
		}
		*dst = append(*dst, filepath.Join(p, "tnsnames.ora"))
	}

	// Tier 1: Explicit / app-local / Oracle env locations (return immediately if found).
	tier1 := make([]string, 0, 8)
	addCandidate(&tier1, customPath)
	if exeDir != "" {
		tier1 = append(tier1, filepath.Join(exeDir, "tnsnames.ora"))
	}
	if dataDir != "" {
		tier1 = append(tier1, filepath.Join(dataDir, "tnsnames.ora"))
	}
	if cwd, err := os.Getwd(); err == nil {
		tier1 = append(tier1, filepath.Join(cwd, "tnsnames.ora"))
	}
	if tnsAdmin := os.Getenv("TNS_ADMIN"); tnsAdmin != "" {
		addCandidate(&tier1, tnsAdmin)
	}
	if oraHome := os.Getenv("ORACLE_HOME"); oraHome != "" {
		tier1 = append(tier1, filepath.Join(oraHome, "network", "admin", "tnsnames.ora"))
	}
	if found := collectExisting(tier1); len(found) > 0 {
		return found
	}

	// Tier 2: Directories on PATH (skipping UNC/network paths to prevent SMB stalls).
	if pathEnv := os.Getenv("PATH"); pathEnv != "" {
		tier2 := make([]string, 0, 24)
		for _, dir := range filepath.SplitList(pathEnv) {
			dir = strings.TrimSpace(dir)
			if dir == "" || isNetworkPath(dir) {
				continue
			}
			tier2 = append(tier2, filepath.Join(dir, "tnsnames.ora"))
			tier2 = append(tier2, filepath.Join(dir, "network", "admin", "tnsnames.ora"))
			if strings.EqualFold(filepath.Base(dir), "bin") {
				tier2 = append(tier2, filepath.Join(filepath.Dir(dir), "network", "admin", "tnsnames.ora"))
			}
		}
		if found := collectExisting(tier2); len(found) > 0 {
			return found
		}
	}

	// Tier 3: Bounded shallow globs for standard Windows Oracle / Instant Client locations.
	if runtime.GOOS == "windows" {
		patterns := []string{
			`C:\oracle\*\network\admin\tnsnames.ora`,
			`C:\oracle\*\*\network\admin\tnsnames.ora`,
			`D:\oracle\*\network\admin\tnsnames.ora`,
			`C:\app\*\product\*\*\network\admin\tnsnames.ora`,
			`C:\instantclient*\network\admin\tnsnames.ora`,
			`C:\instantclient*\tnsnames.ora`,
			`D:\instantclient*\network\admin\tnsnames.ora`,
			`D:\instantclient*\tnsnames.ora`,
			`D:\App\*\network\admin\tnsnames.ora`,
			`D:\App\*\tnsnames.ora`,
		}
		tier3 := make([]string, 0, 8)
		for _, pat := range patterns {
			if matches, err := filepath.Glob(pat); err == nil {
				tier3 = append(tier3, matches...)
			}
		}
		return collectExisting(tier3)
	}

	return []string{}
}
