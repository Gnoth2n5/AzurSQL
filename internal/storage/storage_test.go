package storage

import (
	"bytes"
	"path/filepath"
	"testing"

	"azursql/internal/config"
	"azursql/internal/crypto"
)

func newTestRepo(t *testing.T) (*ConnectionRepo, func()) {
	t.Helper()
	dir := t.TempDir()
	prot, err := crypto.NewProtector(dir)
	if err != nil {
		t.Fatalf("NewProtector: %v", err)
	}
	db, err := Open(filepath.Join(dir, "azursql.db"))
	if err != nil {
		t.Fatalf("Open DB: %v", err)
	}
	return NewConnectionRepo(db, prot), func() { _ = db.Close() }
}

func TestFolderAndConnectionCRUDAndEncryption(t *testing.T) {
	repo, cleanup := newTestRepo(t)
	defer cleanup()

	folder, err := repo.SaveFolder(Folder{Name: "QAS Env", SortOrder: 1})
	if err != nil {
		t.Fatalf("SaveFolder: %v", err)
	}
	if folder.ID == 0 {
		t.Fatalf("expected non-zero folder ID")
	}

	secretPass := "MySup3rSecret#99"
	saved, err := repo.SaveConnection(ConnectionProfile{
		FolderID:     &folder.ID,
		Name:         "QAS Main",
		EnvTag:       "qas",
		ConnType:     "tns",
		TNSAlias:     "WVN_QAS",
		Username:     "APPUSER",
		Password:     secretPass,
		SavePassword: true,
		ConnectAs:    "NORMAL",
	})
	if err != nil {
		t.Fatalf("SaveConnection: %v", err)
	}
	if saved.EnvTag != "QAS" || saved.Password != secretPass || !saved.HasPassword {
		t.Fatalf("unexpected saved profile: %+v", saved)
	}

	// Verify raw SQLite column does NOT store plaintext password.
	var rawBlob []byte
	if err := repo.db.QueryRow(`SELECT password_enc FROM connections WHERE id = ?`, saved.ID).Scan(&rawBlob); err != nil {
		t.Fatalf("query raw blob: %v", err)
	}
	if len(rawBlob) == 0 || bytes.Contains(rawBlob, []byte(secretPass)) {
		t.Fatalf("password_enc must be non-empty ciphertext and must not contain plaintext")
	}

	// Deleting folder sets folder_id NULL without deleting connection.
	if err := repo.DeleteFolder(folder.ID); err != nil {
		t.Fatalf("DeleteFolder: %v", err)
	}
	got, err := repo.GetConnection(saved.ID)
	if err != nil {
		t.Fatalf("GetConnection after folder delete: %v", err)
	}
	if got.FolderID != nil {
		t.Fatalf("expected nil FolderID after folder delete, got %v", *got.FolderID)
	}

	// Turning off SavePassword clears password_enc.
	got.SavePassword = false
	got.Password = ""
	updated, err := repo.SaveConnection(got)
	if err != nil {
		t.Fatalf("update SavePassword=false: %v", err)
	}
	if updated.HasPassword || updated.Password != "" {
		t.Fatalf("expected cleared password, got %+v", updated)
	}
}

func TestSettingsPersistence(t *testing.T) {
	repo, cleanup := newTestRepo(t)
	defer cleanup()

	def, err := repo.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings default: %v", err)
	}
	if def.SessionMode != "multi" || def.Theme != "classic" || def.KeepAliveSeconds != 60 || def.ForUpdateLockMode != "optimistic" || def.UnsafeDmlGuardMode != "all" {
		t.Fatalf("unexpected default settings: %+v", def)
	}
	if def.ExportFilenamePattern != "{{table}}_{{timestamp}}" {
		t.Fatalf("unexpected default ExportFilenamePattern: %q", def.ExportFilenamePattern)
	}

	_, err = repo.SaveSettings(config.AppSettings{
		SessionMode:           "dual",
		KeepAliveSeconds:      30,
		ForUpdateLockMode:     "eager",
		ConfirmCommitMode:     "qas_prd",
		UnsafeDmlGuardMode:    "qas_prd",
		TNSAdminPath:          "/custom/tnsnames.ora",
		Theme:                 "night",
		ExportFilenamePattern: "{{conn}}_{{table}}_{{timestamp}}",
	})
	if err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	loaded, err := repo.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings loaded: %v", err)
	}
	if loaded.SessionMode != "dual" || loaded.Theme != "night" || loaded.KeepAliveSeconds != 30 ||
		loaded.ForUpdateLockMode != "eager" || loaded.ConfirmCommitMode != "qas_prd" ||
		loaded.UnsafeDmlGuardMode != "qas_prd" || loaded.ExportFilenamePattern != "{{conn}}_{{table}}_{{timestamp}}" {
		t.Fatalf("settings mismatch: %+v", loaded)
	}

	// Invalid values must normalize safely back to defaults.
	norm, err := repo.SaveSettings(config.AppSettings{
		ForUpdateLockMode:     "invalid-mode",
		ConfirmCommitMode:     "bad",
		UnsafeDmlGuardMode:    "bad",
		SqlFormatKeywordCase:  "bad",
		CodeAssistInsertCase:  "bad",
		EnvColorDEV:           "not-hex",
		DefaultPageSize:       5,
		ExportFilenamePattern: "   ",
	})
	if err != nil {
		t.Fatalf("SaveSettings invalid mode: %v", err)
	}
	if norm.ForUpdateLockMode != "optimistic" || norm.ConfirmCommitMode != "prd" ||
		norm.UnsafeDmlGuardMode != "all" ||
		norm.SqlFormatKeywordCase != "upper" || norm.CodeAssistInsertCase != "preserve" ||
		norm.EnvColorDEV != "#11769C" || norm.DefaultPageSize != 100 || norm.KeyBindings["execute"] != "F8" ||
		norm.ExportFilenamePattern != "{{table}}_{{timestamp}}" {
		t.Fatalf("unexpected normalized settings: %+v", norm)
	}

	// Phase 1 theme presets must round-trip cleanly; unknown theme IDs fall back to classic.
	for _, th := range []string{"system", "pure-light", "warm-paper", "nord", "obsidian", "tokyo-night"} {
		saved, sErr := repo.SaveSettings(config.AppSettings{Theme: th})
		if sErr != nil {
			t.Fatalf("SaveSettings theme=%q: %v", th, sErr)
		}
		if saved.Theme != th {
			t.Fatalf("saved theme=%q, want %q", saved.Theme, th)
		}
	}
	fallback, fErr := repo.SaveSettings(config.AppSettings{Theme: "invalid-xyz"})
	if fErr != nil {
		t.Fatalf("SaveSettings invalid theme: %v", fErr)
	}
	if fallback.Theme != "classic" {
		t.Fatalf("invalid theme=%q, want classic fallback", fallback.Theme)
	}

	// Phase 2 custom theme namespace & accentColor override validation.
	customSaved, cErr := repo.SaveSettings(config.AppSettings{
		Theme:       "custom:catppuccin-mocha",
		AccentColor: "#58A6FF",
	})
	if cErr != nil {
		t.Fatalf("SaveSettings custom theme: %v", cErr)
	}
	if customSaved.Theme != "custom:catppuccin-mocha" || customSaved.AccentColor != "#58A6FF" {
		t.Fatalf("unexpected custom theme save: %+v", customSaved)
	}
	badCustom, bErr := repo.SaveSettings(config.AppSettings{
		Theme:       "custom:../bad",
		AccentColor: "not-hex",
	})
	if bErr != nil {
		t.Fatalf("SaveSettings bad custom theme: %v", bErr)
	}
	if badCustom.Theme != "classic" || badCustom.AccentColor != "" {
		t.Fatalf("expected bad custom theme fallback, got %+v", badCustom)
	}

	// Backward compatibility: an old v1.3.5 JSON blob lacking G10 keys preserves all true defaults.
	legacyJSON := `{"sessionMode":"multi","keepAliveSeconds":60,"forUpdateLockMode":"eager","theme":"classic"}`
	if _, err := repo.db.Exec(`INSERT INTO app_settings(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, settingsKey, legacyJSON); err != nil {
		t.Fatalf("seed legacy json: %v", err)
	}
	compat, err := repo.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings legacy: %v", err)
	}
	if !compat.AutoSelectDefault || compat.UnsafeDmlGuardMode != "all" ||
		!compat.AutoReplaceEnabled || !compat.StoreQueryHistory || compat.AutoReplaceRules["sf"] != "SELECT * FROM " ||
		compat.KeyBindings["execute"] != "F8" || compat.ForUpdateLockMode != "eager" {
		t.Fatalf("legacy settings upgrade lost G10 defaults: %+v", compat)
	}

	// Legacy migration: warnPrdUnsafeDml=false without unsafeDmlGuardMode maps to "never".
	legacyDisabled := `{"warnPrdUnsafeDml":false}`
	if _, err := repo.db.Exec(`INSERT INTO app_settings(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, settingsKey, legacyDisabled); err != nil {
		t.Fatalf("seed legacy disabled json: %v", err)
	}
	migDisabled, err := repo.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings legacy disabled: %v", err)
	}
	if migDisabled.UnsafeDmlGuardMode != "never" {
		t.Fatalf("expected legacy warnPrdUnsafeDml=false to migrate to never, got %+v", migDisabled)
	}
}

func TestBrowserFavoritesAndFilters(t *testing.T) {
	repo, cleanup := newTestRepo(t)
	defer cleanup()
	brepo := NewBrowserRepo(repo.db)

	fav, err := brepo.AddFavorite(BrowserFavorite{
		ProfileID:  1,
		Owner:      "lms6v1",
		ObjectType: "table",
		ObjectName: "ppsfcdata",
	})
	if err != nil || fav.ID == 0 {
		t.Fatalf("AddFavorite failed: fav=%+v err=%v", fav, err)
	}
	// Duplicate insert should be idempotent.
	if _, err := brepo.AddFavorite(fav); err != nil {
		t.Fatalf("duplicate AddFavorite failed: %v", err)
	}
	favs, err := brepo.ListFavorites(1)
	if err != nil || len(favs) != 1 || favs[0].ObjectName != "PPSFCDATA" {
		t.Fatalf("unexpected favorites: %+v err=%v", favs, err)
	}
	if err := brepo.RemoveFavorite(1, "LMS6V1", "TABLE", "PPSFCDATA"); err != nil {
		t.Fatalf("RemoveFavorite: %v", err)
	}
	if favs, _ := brepo.ListFavorites(1); len(favs) != 0 {
		t.Fatalf("expected 0 favorites after remove, got %d", len(favs))
	}

	flt, err := brepo.SaveFilter(BrowserFilter{
		Name:        "SFC Tables",
		OwnerScope:  "LMS6V1",
		NamePattern: "PPSFC%",
	})
	if err != nil || flt.ID == 0 {
		t.Fatalf("SaveFilter failed: %v", err)
	}
	flts, err := brepo.ListFilters()
	if err != nil || len(flts) != 1 || flts[0].NamePattern != "PPSFC%" {
		t.Fatalf("ListFilters mismatch: %+v err=%v", flts, err)
	}
	if err := brepo.DeleteFilter(flt.ID); err != nil {
		t.Fatalf("DeleteFilter failed: %v", err)
	}
}

func TestMetadataRepoCRUD(t *testing.T) {
	repo, cleanup := newTestRepo(t)
	defer cleanup()
	mrepo := NewMetadataRepo(repo.db)

	if _, _, ok, err := mrepo.Get("prof1:objects"); err != nil || ok {
		t.Fatalf("expected cache miss, got ok=%v err=%v", ok, err)
	}
	if err := mrepo.Put("prof1:objects", `[{"name":"ORDERS"}]`); err != nil {
		t.Fatalf("Put failed: %v", err)
	}
	if err := mrepo.Put("prof1:cols:ORDERS", `[{"name":"ID"}]`); err != nil {
		t.Fatalf("Put cols failed: %v", err)
	}
	payload, upd, ok, err := mrepo.Get("prof1:objects")
	if err != nil || !ok || payload != `[{"name":"ORDERS"}]` || upd == "" {
		t.Fatalf("Get mismatch: ok=%v payload=%q upd=%q err=%v", ok, payload, upd, err)
	}
	if err := mrepo.Put("prof1:objects", `[{"name":"ITEMS"}]`); err != nil {
		t.Fatalf("Put upsert failed: %v", err)
	}
	payload2, _, ok, err := mrepo.Get("prof1:objects")
	if err != nil || !ok || payload2 != `[{"name":"ITEMS"}]` {
		t.Fatalf("Get after upsert mismatch: ok=%v payload=%q err=%v", ok, payload2, err)
	}
	if err := mrepo.DeletePrefix("prof1:"); err != nil {
		t.Fatalf("DeletePrefix failed: %v", err)
	}
	if _, _, ok, _ := mrepo.Get("prof1:cols:ORDERS"); ok {
		t.Fatalf("expected deleted prefix entry to be gone")
	}
}

func TestTestRepoBindsAndPlanSnapshots(t *testing.T) {
	repo, cleanup := newTestRepo(t)
	defer cleanup()
	trepo := NewTestRepo(repo.db)

	err := trepo.SaveBindValues("APP.MY_PROC", []BindValueRecord{
		{VarName: "p_id", VarType: "Integer", Direction: "IN", VarValue: "42", IsNull: false},
		{VarName: "p_out", VarType: "String", Direction: "OUT", VarValue: "", IsNull: true},
	})
	if err != nil {
		t.Fatalf("SaveBindValues: %v", err)
	}
	err = trepo.SaveBindValues("APP.MY_PROC", []BindValueRecord{
		{VarName: "P_ID", VarType: "Integer", Direction: "IN", VarValue: "99", IsNull: false},
	})
	if err != nil {
		t.Fatalf("SaveBindValues upsert: %v", err)
	}
	binds, err := trepo.LoadBindValues("APP.MY_PROC")
	if err != nil || len(binds) != 2 {
		t.Fatalf("LoadBindValues mismatch: len=%d err=%v binds=%+v", len(binds), err, binds)
	}
	if binds[0].VarName != "P_ID" || binds[0].VarValue != "99" || !binds[1].IsNull {
		t.Fatalf("unexpected binds: %+v", binds)
	}

	snap, err := trepo.SavePlanSnapshot(PlanSnapshotRecord{
		Name:      "Before Index",
		SQLText:   "SELECT * FROM orders",
		TotalCost: 1234,
		PlanJSON:  `[{"id":0,"operation":"SELECT STATEMENT"}]`,
		RawText:   "Plan hash value: 1",
	})
	if err != nil || snap.ID == 0 {
		t.Fatalf("SavePlanSnapshot: %v", err)
	}
	list, err := trepo.ListPlanSnapshots(10)
	if err != nil || len(list) != 1 || list[0].TotalCost != 1234 {
		t.Fatalf("ListPlanSnapshots mismatch: %+v err=%v", list, err)
	}
	if err := trepo.DeletePlanSnapshot(snap.ID); err != nil {
		t.Fatalf("DeletePlanSnapshot: %v", err)
	}
	if list2, _ := trepo.ListPlanSnapshots(10); len(list2) != 0 {
		t.Fatalf("expected 0 snapshots after delete, got %d", len(list2))
	}
}

func TestToolsRepoHistoryFTSRecoveryPresetsSnippetsWorkspaces(t *testing.T) {
	repo, cleanup := newTestRepo(t)
	defer cleanup()
	tr := NewToolsRepo(repo.db)

	// 1. Search Presets
	preset, err := tr.SaveSearchPreset(SearchPreset{
		Name:            "LMS Default",
		SkipPatterns:    []string{"*_LOG", "*TEMP*", "*_HIS"},
		MaxRows:         1500000,
		WorkerCount:     6,
		SlowThresholdMs: 2500,
	})
	if err != nil || preset.ID == 0 {
		t.Fatalf("SaveSearchPreset: %v", err)
	}
	presets, err := tr.ListSearchPresets()
	if err != nil || len(presets) != 1 || len(presets[0].SkipPatterns) != 3 || presets[0].WorkerCount != 6 {
		t.Fatalf("ListSearchPresets mismatch: %+v err=%v", presets, err)
	}

	// 2. Auto-Recovery Snapshot
	err = tr.SaveRecoverySnapshot([]RecoveryTab{
		{TabID: "sql-1", Kind: "sql", Title: "CheckOrders.sql", ProfileID: 1, ContentJSON: `{"sqlText":"SELECT 1 FROM DUAL;"}`, IsDirty: true},
		{TabID: "prog-2", Kind: "program", Title: "PKG_TEST", ProfileID: 1, ContentJSON: `{"specSource":"CREATE ..."}`, IsDirty: false},
	})
	if err != nil {
		t.Fatalf("SaveRecoverySnapshot: %v", err)
	}
	recTabs, err := tr.LoadRecoverySnapshot()
	if err != nil || len(recTabs) != 2 || !recTabs[0].IsDirty || recTabs[1].TabID != "prog-2" {
		t.Fatalf("LoadRecoverySnapshot mismatch: %+v err=%v", recTabs, err)
	}

	// 3. Query History + FTS5 Search (including punctuation like ORA-00942 & t.col)
	if _, err := tr.AddHistoryEntry(QueryHistoryEntry{
		ProfileName:  "QAS_MAIN",
		Username:     "LMS6G1",
		DatabaseName: "WVN_LMS_QAS",
		SQLText:      "SELECT t.order_no FROM ppsfcdata t WHERE t.lot_code = 'P136F'",
		ElapsedMs:    42,
		Status:       "OK",
		RowsInfo:     "12 rows",
	}); err != nil {
		t.Fatalf("AddHistoryEntry 1: %v", err)
	}
	if _, err := tr.AddHistoryEntry(QueryHistoryEntry{
		ProfileName: "DEV_LOCAL",
		Username:    "APP",
		SQLText:     "SELECT * FROM missing_tbl",
		ElapsedMs:   15,
		Status:      "ERROR",
		ErrorMsg:    "ORA-00942: table or view does not exist",
	}); err != nil {
		t.Fatalf("AddHistoryEntry 2: %v", err)
	}
	hits, err := tr.SearchHistory("ppsfcdata", 20)
	if err != nil || len(hits) != 1 || hits[0].ElapsedMs != 42 {
		t.Fatalf("SearchHistory 'ppsfcdata' mismatch: hits=%+v err=%v", hits, err)
	}
	// Special-char punctuation query must never crash FTS5
	hitsSpecial, err := tr.SearchHistory("t.lot_code ORA-00942", 20)
	if err != nil {
		t.Fatalf("SearchHistory special chars failed: %v", err)
	}
	_ = hitsSpecial
	allHist, err := tr.SearchHistory("", 20)
	if err != nil || len(allHist) != 2 {
		t.Fatalf("SearchHistory all mismatch: len=%d err=%v", len(allHist), err)
	}

	// 4. Snippets (seeded defaults + custom save/delete)
	snips, err := tr.ListSnippets()
	if err != nil || len(snips) < 5 {
		t.Fatalf("expected >= 5 seeded snippets, got len=%d err=%v", len(snips), err)
	}
	customSnip, err := tr.SaveSnippet(SqlSnippet{Name: "My Custom Check", Category: "Custom", Shortcut: "mcc", Body: "SELECT 99 FROM DUAL;"})
	if err != nil || customSnip.ID == 0 {
		t.Fatalf("SaveSnippet: %v", err)
	}
	if err := tr.DeleteSnippet(customSnip.ID); err != nil {
		t.Fatalf("DeleteSnippet: %v", err)
	}

	// 5. Workspaces
	ws, err := tr.SaveWorkspace(WorkspaceRecord{Name: "Night Shift", LayoutJSON: `{"tabs":["sql-1"]}`})
	if err != nil || ws.ID == 0 {
		t.Fatalf("SaveWorkspace: %v", err)
	}
	wss, err := tr.ListWorkspaces()
	if err != nil || len(wss) != 1 || wss[0].Name != "Night Shift" {
		t.Fatalf("ListWorkspaces mismatch: %+v err=%v", wss, err)
	}
	if err := tr.DeleteWorkspace(ws.ID); err != nil {
		t.Fatalf("DeleteWorkspace: %v", err)
	}
}

func TestConnectionAndFolderReordering(t *testing.T) {
	dir := t.TempDir()
	db, err := Open(filepath.Join(dir, "reorder.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()

	prot, _ := crypto.NewProtector(dir)
	repo := NewConnectionRepo(db, prot)

	f1, err := repo.SaveFolder(Folder{Name: "QAS", SortOrder: 0})
	if err != nil {
		t.Fatalf("SaveFolder f1: %v", err)
	}
	f2, err := repo.SaveFolder(Folder{Name: "PRD", SortOrder: 1})
	if err != nil {
		t.Fatalf("SaveFolder f2: %v", err)
	}

	c1, err := repo.SaveConnection(ConnectionProfile{FolderID: &f1.ID, Name: "LMS_A", Username: "u1", EnvTag: "QAS", ConnType: "direct", Host: "localhost"})
	if err != nil {
		t.Fatalf("SaveConnection c1: %v", err)
	}
	c2, err := repo.SaveConnection(ConnectionProfile{FolderID: &f1.ID, Name: "LMS_B", Username: "u2", EnvTag: "QAS", ConnType: "direct", Host: "localhost"})
	if err != nil {
		t.Fatalf("SaveConnection c2: %v", err)
	}
	cRoot, err := repo.SaveConnection(ConnectionProfile{Name: "ROOT_C", Username: "u3", EnvTag: "DEV", ConnType: "direct", Host: "localhost"})
	if err != nil {
		t.Fatalf("SaveConnection cRoot: %v", err)
	}
	if c1.SortOrder != 0 || c2.SortOrder != 1 || cRoot.SortOrder != 0 {
		t.Fatalf("unexpected initial sort orders: c1=%d c2=%d cRoot=%d", c1.SortOrder, c2.SortOrder, cRoot.SortOrder)
	}

	// Reorder within f1: c2 before c1
	if err := repo.ReorderConnections(&f1.ID, []int64{c2.ID, c1.ID}); err != nil {
		t.Fatalf("ReorderConnections within folder: %v", err)
	}
	all, err := repo.ListConnections()
	if err != nil {
		t.Fatalf("ListConnections: %v", err)
	}
	var inF1 []int64
	for _, c := range all {
		if c.FolderID != nil && *c.FolderID == f1.ID {
			inF1 = append(inF1, c.ID)
		}
	}
	if len(inF1) != 2 || inF1[0] != c2.ID || inF1[1] != c1.ID {
		t.Fatalf("expected [%d %d], got %v", c2.ID, c1.ID, inF1)
	}

	// Move cRoot into f1 at index 0
	if err := repo.ReorderConnections(&f1.ID, []int64{cRoot.ID, c2.ID, c1.ID}); err != nil {
		t.Fatalf("ReorderConnections cross-folder: %v", err)
	}
	all2, err := repo.ListConnections()
	if err != nil || len(all2) != 3 {
		t.Fatalf("ListConnections after cross-folder: len=%d err=%v", len(all2), err)
	}
	if all2[0].ID != cRoot.ID || all2[1].ID != c2.ID || all2[2].ID != c1.ID {
		t.Fatalf("unexpected order after cross-folder move: %+v", []int64{all2[0].ID, all2[1].ID, all2[2].ID})
	}
	if all2[0].FolderID == nil || *all2[0].FolderID != f1.ID {
		t.Fatalf("expected cRoot moved to folder %d, got %v", f1.ID, all2[0].FolderID)
	}

	// Reorder folders: f2 before f1
	if err := repo.ReorderFolders([]int64{f2.ID, f1.ID}); err != nil {
		t.Fatalf("ReorderFolders: %v", err)
	}
	flds, err := repo.ListFolders()
	if err != nil || len(flds) != 2 || flds[0].ID != f2.ID || flds[1].ID != f1.ID {
		t.Fatalf("unexpected folder order: %+v err=%v", flds, err)
	}
}
