package app

import (
	"context"

	"azursql/internal/services"
	"azursql/internal/storage"
)

// BrowserAPI exposes Object Browser metadata, DDL, Recompile/Drop, and Favorites/Filters to Wails.
type BrowserAPI struct {
	ctx     context.Context
	browser *services.BrowserService
	repo    *storage.BrowserRepo
}

func NewBrowserAPI(browser *services.BrowserService, repo *storage.BrowserRepo) *BrowserAPI {
	return &BrowserAPI{browser: browser, repo: repo}
}

func (a *BrowserAPI) SetContext(ctx context.Context) {
	a.ctx = ctx
}

func (a *BrowserAPI) bgCtx() context.Context {
	if a.ctx != nil {
		return a.ctx
	}
	return context.Background()
}

func (a *BrowserAPI) ListOwners(tabID string) ([]string, error) {
	return a.browser.ListOwners(a.bgCtx(), tabID)
}

func (a *BrowserAPI) ListObjects(tabID, ownerScope, objectType, nameFilter string) ([]services.ObjectItem, error) {
	return a.browser.ListObjects(a.bgCtx(), tabID, ownerScope, objectType, nameFilter)
}

func (a *BrowserAPI) ListTableColumns(tabID, owner, tableName string) ([]services.ColumnDetail, error) {
	return a.browser.ListTableColumns(a.bgCtx(), tabID, owner, tableName)
}

func (a *BrowserAPI) ListTableIndexes(tabID, owner, tableName string) ([]services.IndexDetail, error) {
	return a.browser.ListTableIndexes(a.bgCtx(), tabID, owner, tableName)
}

func (a *BrowserAPI) ListTableConstraints(tabID, owner, tableName string) ([]services.ConstraintDetail, error) {
	return a.browser.ListTableConstraints(a.bgCtx(), tabID, owner, tableName)
}

func (a *BrowserAPI) ListTableTriggers(tabID, owner, tableName string) ([]services.ObjectItem, error) {
	return a.browser.ListTableTriggers(a.bgCtx(), tabID, owner, tableName)
}

func (a *BrowserAPI) ListReferences(tabID, owner, objectName string) ([]services.ObjectItem, error) {
	return a.browser.ListReferences(a.bgCtx(), tabID, owner, objectName)
}

func (a *BrowserAPI) GetObjectDDL(tabID, owner, objectType, objectName string) (string, error) {
	return a.browser.GetObjectDDL(a.bgCtx(), tabID, owner, objectType, objectName)
}

func (a *BrowserAPI) RecompileObject(tabID, owner, objectType, objectName string) (string, error) {
	return a.browser.RecompileObject(a.bgCtx(), tabID, owner, objectType, objectName)
}

func (a *BrowserAPI) DropObject(tabID, owner, objectType, objectName string) error {
	return a.browser.DropObject(a.bgCtx(), tabID, owner, objectType, objectName)
}

func (a *BrowserAPI) ResolveObject(tabID, owner, name string) (services.ObjectItem, error) {
	return a.browser.ResolveObject(a.bgCtx(), tabID, owner, name)
}

func (a *BrowserAPI) GetTableComment(tabID, owner, tableName string) (string, error) {
	return a.browser.GetTableComment(a.bgCtx(), tabID, owner, tableName)
}

func (a *BrowserAPI) ExecuteDDLStatements(tabID string, statements []string) ([]string, error) {
	return a.browser.ExecuteDDLStatements(a.bgCtx(), tabID, statements)
}

func (a *BrowserAPI) ListFavorites(profileID int64) ([]storage.BrowserFavorite, error) {
	return a.repo.ListFavorites(profileID)
}

func (a *BrowserAPI) AddFavorite(fav storage.BrowserFavorite) (storage.BrowserFavorite, error) {
	return a.repo.AddFavorite(fav)
}

func (a *BrowserAPI) RemoveFavorite(profileID int64, owner, objectType, objectName string) error {
	return a.repo.RemoveFavorite(profileID, owner, objectType, objectName)
}

func (a *BrowserAPI) ListFilters() ([]storage.BrowserFilter, error) {
	return a.repo.ListFilters()
}

func (a *BrowserAPI) SaveFilter(f storage.BrowserFilter) (storage.BrowserFilter, error) {
	return a.repo.SaveFilter(f)
}

func (a *BrowserAPI) DeleteFilter(id int64) error {
	return a.repo.DeleteFilter(id)
}
