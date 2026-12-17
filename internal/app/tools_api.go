package app

import (
	"context"

	"azursql/internal/services"
	"azursql/internal/storage"
)

// ToolsAPI exposes Goal 5 power tools: multi-threaded Quick Data Search, Session Monitor & Locks,
// crash Auto-Recovery snapshots, FTS5 Query History & Snippets, and Workspaces.
type ToolsAPI struct {
	ctx     context.Context
	search  *services.SearchService
	monitor *services.MonitorService
	repo    *storage.ToolsRepo
}

func NewToolsAPI(search *services.SearchService, monitor *services.MonitorService, repo *storage.ToolsRepo) *ToolsAPI {
	return &ToolsAPI{search: search, monitor: monitor, repo: repo}
}

func (a *ToolsAPI) SetContext(ctx context.Context) {
	a.ctx = ctx
}

func (a *ToolsAPI) bgCtx() context.Context {
	if a.ctx != nil {
		return a.ctx
	}
	return context.Background()
}

// --- Quick Data Search ---

func (a *ToolsAPI) StartQuickSearch(req services.QuickSearchRequest) (services.QuickSearchSummary, error) {
	return a.search.StartQuickSearch(a.bgCtx(), req)
}

func (a *ToolsAPI) CancelQuickSearch(searchID string) {
	a.search.CancelSearch(searchID)
}

func (a *ToolsAPI) ListSearchPresets() ([]storage.SearchPreset, error) {
	return a.repo.ListSearchPresets()
}

func (a *ToolsAPI) SaveSearchPreset(p storage.SearchPreset) (storage.SearchPreset, error) {
	return a.repo.SaveSearchPreset(p)
}

func (a *ToolsAPI) DeleteSearchPreset(id int64) error {
	return a.repo.DeleteSearchPreset(id)
}

// --- Session Monitor & Locks ---

func (a *ToolsAPI) ListOracleSessions(tabID, userFilter, machineFilter, statusFilter string) (services.MonitorSessionsResponse, error) {
	return a.monitor.ListSessions(a.bgCtx(), tabID, userFilter, machineFilter, statusFilter)
}

func (a *ToolsAPI) ListOracleLocks(tabID string) (services.MonitorLocksResponse, error) {
	return a.monitor.ListLocks(a.bgCtx(), tabID)
}

func (a *ToolsAPI) KillOracleSession(tabID string, sid, serial int64, immediate bool) error {
	return a.monitor.KillSession(a.bgCtx(), tabID, sid, serial, immediate)
}

// --- Auto-Recovery ---

func (a *ToolsAPI) SaveRecoverySnapshot(tabs []storage.RecoveryTab) error {
	return a.repo.SaveRecoverySnapshot(tabs)
}

func (a *ToolsAPI) LoadRecoverySnapshot() ([]storage.RecoveryTab, error) {
	return a.repo.LoadRecoverySnapshot()
}

func (a *ToolsAPI) ClearRecoverySnapshot() error {
	return a.repo.ClearRecoverySnapshot()
}

// --- Query History (FTS5) & Snippets ---

func (a *ToolsAPI) SearchQueryHistory(query string, limit int) ([]storage.QueryHistoryEntry, error) {
	return a.repo.SearchHistory(query, limit)
}

func (a *ToolsAPI) DeleteHistoryEntry(id int64) error {
	return a.repo.DeleteHistoryEntry(id)
}

func (a *ToolsAPI) ClearQueryHistory() error {
	return a.repo.ClearHistory()
}

func (a *ToolsAPI) ListSnippets() ([]storage.SqlSnippet, error) {
	return a.repo.ListSnippets()
}

func (a *ToolsAPI) SaveSnippet(s storage.SqlSnippet) (storage.SqlSnippet, error) {
	return a.repo.SaveSnippet(s)
}

func (a *ToolsAPI) DeleteSnippet(id int64) error {
	return a.repo.DeleteSnippet(id)
}

// --- Workspaces ---

func (a *ToolsAPI) ListWorkspaces() ([]storage.WorkspaceRecord, error) {
	return a.repo.ListWorkspaces()
}

func (a *ToolsAPI) SaveWorkspace(w storage.WorkspaceRecord) (storage.WorkspaceRecord, error) {
	return a.repo.SaveWorkspace(w)
}

func (a *ToolsAPI) DeleteWorkspace(id int64) error {
	return a.repo.DeleteWorkspace(id)
}
