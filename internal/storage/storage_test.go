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
	if def.SessionMode != "multi" || def.Theme != "classic" || def.KeepAliveSeconds != 60 {
		t.Fatalf("unexpected default settings: %+v", def)
	}

	_, err = repo.SaveSettings(config.AppSettings{
		SessionMode:      "dual",
		KeepAliveSeconds: 30,
		TNSAdminPath:     "/custom/tnsnames.ora",
		Theme:            "night",
	})
	if err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	loaded, err := repo.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings loaded: %v", err)
	}
	if loaded.SessionMode != "dual" || loaded.Theme != "night" || loaded.KeepAliveSeconds != 30 {
		t.Fatalf("settings mismatch: %+v", loaded)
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
