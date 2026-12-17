package sysmem

// MemoryUsage summarizes live RAM usage across the AzurSQL Go process and all descendant WebView2 processes.
type MemoryUsage struct {
	TotalBytes       uint64 `json:"totalBytes"`
	AppBytes         uint64 `json:"appBytes"`
	WebViewBytes     uint64 `json:"webViewBytes"`
	ProcessCount     int    `json:"processCount"`
	WebViewProcesses int    `json:"webViewProcesses"`
}

// CollectProcessTree performs a cycle-safe BFS starting from rootPID over a pid -> ppid map
// and returns rootPID followed by all direct and indirect descendant PIDs.
func CollectProcessTree(rootPID uint32, parentOf map[uint32]uint32) []uint32 {
	if rootPID == 0 {
		return nil
	}

	childrenOf := make(map[uint32][]uint32)
	for pid, ppid := range parentOf {
		if pid == 0 || ppid == 0 || pid == ppid {
			continue
		}
		childrenOf[ppid] = append(childrenOf[ppid], pid)
	}

	tree := []uint32{rootPID}
	visited := map[uint32]bool{rootPID: true}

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
