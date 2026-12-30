package sysmem

import "strings"

// MemoryUsage summarizes live RAM usage across the AzurSQL Go process and all descendant WebView2 processes.
type MemoryUsage struct {
	TotalBytes       uint64 `json:"totalBytes"`
	AppBytes         uint64 `json:"appBytes"`
	WebViewBytes     uint64 `json:"webViewBytes"`
	WebViewProcesses int    `json:"webViewProcesses"`
}

// CollectProcessTree performs a cycle-safe BFS starting from rootPID over a pid -> ppid map
// and returns rootPID followed by all direct and indirect descendant PIDs.
func CollectProcessTree(rootPID uint32, parentOf map[uint32]uint32) []uint32 {
	return CollectProcessForest(rootPID, nil, parentOf)
}

// CollectProcessForest performs a cycle-safe BFS starting from rootPID (kept at index 0)
// and any extraRootPIDs (such as detached WebView2 browser processes), returning each unique PID once.
func CollectProcessForest(rootPID uint32, extraRootPIDs []uint32, parentOf map[uint32]uint32) []uint32 {
	if rootPID == 0 && len(extraRootPIDs) == 0 {
		return nil
	}

	childrenOf := make(map[uint32][]uint32)
	for pid, ppid := range parentOf {
		if pid == 0 || ppid == 0 || pid == ppid {
			continue
		}
		childrenOf[ppid] = append(childrenOf[ppid], pid)
	}

	tree := make([]uint32, 0, 1+len(extraRootPIDs))
	visited := make(map[uint32]bool, 1+len(extraRootPIDs))

	if rootPID != 0 {
		visited[rootPID] = true
		tree = append(tree, rootPID)
	}
	for _, extra := range extraRootPIDs {
		if extra == 0 || visited[extra] {
			continue
		}
		visited[extra] = true
		tree = append(tree, extra)
	}

	for head := 0; head < len(tree); head++ {
		cur := tree[head]
		for _, child := range childrenOf[cur] {
			if visited[child] {
				continue
			}
			visited[child] = true
			tree = append(tree, child)
		}
	}
	return tree
}

// MatchesWebViewCommandLine returns true when a msedgewebview2.exe command line belongs
// to the current executable (--webview-exe-name) or stores its profile under one of matchDirs (--user-data-dir).
func MatchesWebViewCommandLine(cmdLine, exeBaseName string, matchDirs []string) bool {
	if cmdLine == "" {
		return false
	}
	normCmd := strings.ReplaceAll(strings.ToLower(cmdLine), "/", `\`)

	if exe := strings.TrimSpace(strings.ToLower(exeBaseName)); exe != "" {
		if val, ok := extractFlagValue(normCmd, "--webview-exe-name="); ok && val == exe {
			return true
		}
	}

	if val, ok := extractFlagValue(normCmd, "--user-data-dir="); ok && val != "" {
		normVal := strings.TrimRight(val, `\`)
		for _, dir := range matchDirs {
			normDir := strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(strings.ToLower(dir)), "/", `\`), `\`)
			if normDir == "" {
				continue
			}
			if normVal == normDir || strings.HasPrefix(normVal, normDir+`\`) {
				return true
			}
		}
	}
	return false
}

func extractFlagValue(normCmd, flag string) (string, bool) {
	idx := strings.Index(normCmd, flag)
	if idx < 0 {
		return "", false
	}
	rest := normCmd[idx+len(flag):]
	if rest == "" {
		return "", false
	}
	if rest[0] == '"' {
		rest = rest[1:]
		end := strings.IndexByte(rest, '"')
		if end < 0 {
			return rest, true
		}
		return rest[:end], true
	}
	end := strings.IndexAny(rest, " \t\r\n")
	if end < 0 {
		return rest, true
	}
	return rest[:end], true
}
