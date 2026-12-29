package storage

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"azursql/internal/config"
	"azursql/internal/crypto"
)

type Folder struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	SortOrder int    `json:"sortOrder"`
}

// ConnectionProfile is the DTO returned to the UI; Password is decrypted in memory
// only when SavePassword is true (or empty otherwise).
type ConnectionProfile struct {
	ID            int64  `json:"id"`
	FolderID      *int64 `json:"folderId"`
	SortOrder     int    `json:"sortOrder"`
	Name          string `json:"name"`
	EnvTag        string `json:"envTag"`        // DEV | QAS | PRD
	ConnType      string `json:"connType"`      // tns | direct
	TNSAlias      string `json:"tnsAlias"`
	TNSDescriptor string `json:"tnsDescriptor"`
	Host          string `json:"host"`
	Port          int    `json:"port"`
	ServiceName   string `json:"serviceName"`
	SID           string `json:"sid"`
	Username      string `json:"username"`
	Password      string `json:"password,omitempty"`
	SavePassword  bool   `json:"savePassword"`
	HasPassword   bool   `json:"hasPassword"`
	ConnectAs     string `json:"connectAs"` // NORMAL | SYSDBA | SYSOPER
	LastUsedAt    string `json:"lastUsedAt"`
}

// ConnectionRepo manages folders, encrypted Oracle connection profiles, and app settings.
type ConnectionRepo struct {
	db        *sql.DB
	protector *crypto.Protector
}

func NewConnectionRepo(db *sql.DB, protector *crypto.Protector) *ConnectionRepo {
	return &ConnectionRepo{db: db, protector: protector}
}

func normalizeEnvTag(tag string) string {
	switch strings.ToUpper(strings.TrimSpace(tag)) {
	case "PRD", "PROD":
		return "PRD"
	case "QAS", "QA", "UAT", "TEST":
		return "QAS"
	default:
		return "DEV"
	}
}

func normalizeConnectAs(as string) string {
	switch strings.ToUpper(strings.TrimSpace(as)) {
	case "SYSDBA":
		return "SYSDBA"
	case "SYSOPER":
		return "SYSOPER"
	default:
		return "NORMAL"
	}
}

func (r *ConnectionRepo) ListFolders() ([]Folder, error) {
	rows, err := r.db.Query(`SELECT id, name, sort_order FROM connection_folders ORDER BY sort_order ASC, name COLLATE NOCASE ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]Folder, 0)
	for rows.Next() {
		var f Folder
		if err := rows.Scan(&f.ID, &f.Name, &f.SortOrder); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (r *ConnectionRepo) SaveFolder(f Folder) (Folder, error) {
	f.Name = strings.TrimSpace(f.Name)
	if f.Name == "" {
		return Folder{}, errors.New("folder name is required")
	}
	if f.ID == 0 {
		res, err := r.db.Exec(`INSERT INTO connection_folders(name, sort_order) VALUES(?, ?)`, f.Name, f.SortOrder)
		if err != nil {
			return Folder{}, fmt.Errorf("create folder: %w", err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return Folder{}, err
		}
		f.ID = id
		return f, nil
	}
	if _, err := r.db.Exec(`UPDATE connection_folders SET name = ?, sort_order = ? WHERE id = ?`, f.Name, f.SortOrder, f.ID); err != nil {
		return Folder{}, fmt.Errorf("update folder: %w", err)
	}
	return f, nil
}

func (r *ConnectionRepo) DeleteFolder(id int64) error {
	_, err := r.db.Exec(`DELETE FROM connection_folders WHERE id = ?`, id)
	return err
}

func (r *ConnectionRepo) ListConnections() ([]ConnectionProfile, error) {
	rows, err := r.db.Query(`
		SELECT id, folder_id, sort_order, name, env_tag, conn_type, tns_alias, tns_descriptor,
		       host, port, service_name, sid, username, password_enc, save_password,
		       connect_as, COALESCE(last_used_at, '')
		  FROM connections
		 ORDER BY sort_order ASC, name COLLATE NOCASE ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]ConnectionProfile, 0)
	for rows.Next() {
		p, err := r.scanConnection(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *ConnectionRepo) GetConnection(id int64) (ConnectionProfile, error) {
	row := r.db.QueryRow(`
		SELECT id, folder_id, sort_order, name, env_tag, conn_type, tns_alias, tns_descriptor,
		       host, port, service_name, sid, username, password_enc, save_password,
		       connect_as, COALESCE(last_used_at, '')
		  FROM connections WHERE id = ?`, id)
	return r.scanConnection(row)
}

type rowScanner interface {
	Scan(dest ...any) error
}

func (r *ConnectionRepo) scanConnection(sc rowScanner) (ConnectionProfile, error) {
	var p ConnectionProfile
	var folderID sql.NullInt64
	var enc []byte
	var saveInt int
	if err := sc.Scan(
		&p.ID, &folderID, &p.SortOrder, &p.Name, &p.EnvTag, &p.ConnType, &p.TNSAlias, &p.TNSDescriptor,
		&p.Host, &p.Port, &p.ServiceName, &p.SID, &p.Username, &enc, &saveInt,
		&p.ConnectAs, &p.LastUsedAt,
	); err != nil {
		return ConnectionProfile{}, err
	}
	if folderID.Valid {
		v := folderID.Int64
		p.FolderID = &v
	}
	p.SavePassword = saveInt != 0
	if p.SavePassword && len(enc) > 0 && r.protector != nil {
		dec, err := r.protector.Decrypt(enc)
		if err != nil {
			return ConnectionProfile{}, fmt.Errorf("decrypt password for %q: %w", p.Name, err)
		}
		p.Password = string(dec)
		p.HasPassword = len(p.Password) > 0
	}
	return p, nil
}

func (r *ConnectionRepo) SaveConnection(p ConnectionProfile) (ConnectionProfile, error) {
	p.Name = strings.TrimSpace(p.Name)
	p.Username = strings.TrimSpace(p.Username)
	if p.Name == "" {
		return ConnectionProfile{}, errors.New("connection name is required")
	}
	if p.Username == "" {
		return ConnectionProfile{}, errors.New("username is required")
	}
	p.EnvTag = normalizeEnvTag(p.EnvTag)
	p.ConnectAs = normalizeConnectAs(p.ConnectAs)
	if strings.ToLower(strings.TrimSpace(p.ConnType)) == "direct" {
		p.ConnType = "direct"
	} else {
		p.ConnType = "tns"
	}
	if p.Port <= 0 {
		p.Port = 1521
	}

	var folderArg any
	if p.FolderID != nil && *p.FolderID > 0 {
		folderArg = *p.FolderID
	}

	var encArg []byte
	saveInt := 0
	if p.SavePassword {
		saveInt = 1
		if p.Password != "" {
			if r.protector == nil {
				return ConnectionProfile{}, errors.New("password protector is not configured")
			}
			enc, err := r.protector.Encrypt([]byte(p.Password))
			if err != nil {
				return ConnectionProfile{}, fmt.Errorf("encrypt password: %w", err)
			}
			encArg = enc
		} else if p.ID > 0 {
			// Preserve previously saved encrypted password if caller left password blank while SavePassword stays true.
			var prev []byte
			if err := r.db.QueryRow(`SELECT password_enc FROM connections WHERE id = ?`, p.ID).Scan(&prev); err == nil && len(prev) > 0 {
				encArg = prev
			}
		}
	}

	if p.ID == 0 {
		var nextOrder int
		_ = r.db.QueryRow(`
			SELECT COALESCE(MAX(sort_order), -1) + 1
			  FROM connections
			 WHERE (? IS NULL AND folder_id IS NULL) OR folder_id = ?`,
			folderArg, folderArg,
		).Scan(&nextOrder)
		res, err := r.db.Exec(`
			INSERT INTO connections(
				folder_id, sort_order, name, env_tag, conn_type, tns_alias, tns_descriptor,
				host, port, service_name, sid, username, password_enc, save_password, connect_as
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			folderArg, nextOrder, p.Name, p.EnvTag, p.ConnType, p.TNSAlias, p.TNSDescriptor,
			p.Host, p.Port, p.ServiceName, p.SID, p.Username, encArg, saveInt, p.ConnectAs,
		)
		if err != nil {
			return ConnectionProfile{}, fmt.Errorf("insert connection: %w", err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return ConnectionProfile{}, err
		}
		return r.GetConnection(id)
	}

	var prevFolder sql.NullInt64
	var nextOrder int
	if err := r.db.QueryRow(`SELECT folder_id, sort_order FROM connections WHERE id = ?`, p.ID).Scan(&prevFolder, &nextOrder); err == nil {
		prevValid := prevFolder.Valid && prevFolder.Int64 > 0
		newValid := p.FolderID != nil && *p.FolderID > 0
		if prevValid != newValid || (prevValid && newValid && prevFolder.Int64 != *p.FolderID) {
			_ = r.db.QueryRow(`
				SELECT COALESCE(MAX(sort_order), -1) + 1
				  FROM connections
				 WHERE (? IS NULL AND folder_id IS NULL) OR folder_id = ?`,
				folderArg, folderArg,
			).Scan(&nextOrder)
		}
	}

	if _, err := r.db.Exec(`
		UPDATE connections SET
			folder_id = ?, sort_order = ?, name = ?, env_tag = ?, conn_type = ?, tns_alias = ?, tns_descriptor = ?,
			host = ?, port = ?, service_name = ?, sid = ?, username = ?, password_enc = ?, save_password = ?,
			connect_as = ?, updated_at = CURRENT_TIMESTAMP
		 WHERE id = ?`,
		folderArg, nextOrder, p.Name, p.EnvTag, p.ConnType, p.TNSAlias, p.TNSDescriptor,
		p.Host, p.Port, p.ServiceName, p.SID, p.Username, encArg, saveInt, p.ConnectAs, p.ID,
	); err != nil {
		return ConnectionProfile{}, fmt.Errorf("update connection: %w", err)
	}
	return r.GetConnection(p.ID)
}

func (r *ConnectionRepo) ReorderConnections(folderID *int64, orderedIDs []int64) error {
	if len(orderedIDs) == 0 {
		return nil
	}
	var folderArg any
	if folderID != nil && *folderID > 0 {
		folderArg = *folderID
	}
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	for idx, id := range orderedIDs {
		if _, err := tx.Exec(
			`UPDATE connections SET folder_id = ?, sort_order = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`,
			folderArg, idx, id,
		); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("reorder connection %d: %w", id, err)
		}
	}
	return tx.Commit()
}

func (r *ConnectionRepo) ReorderFolders(orderedIDs []int64) error {
	if len(orderedIDs) == 0 {
		return nil
	}
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	for idx, id := range orderedIDs {
		if _, err := tx.Exec(`UPDATE connection_folders SET sort_order = ? WHERE id = ?`, idx, id); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("reorder folder %d: %w", id, err)
		}
	}
	return tx.Commit()
}

func (r *ConnectionRepo) TouchLastUsed(id int64) error {
	_, err := r.db.Exec(`UPDATE connections SET last_used_at = ? WHERE id = ?`, time.Now().UTC().Format(time.RFC3339), id)
	return err
}

func (r *ConnectionRepo) DeleteConnection(id int64) error {
	_, err := r.db.Exec(`DELETE FROM connections WHERE id = ?`, id)
	return err
}

const settingsKey = "app_settings"

func (r *ConnectionRepo) GetSettings() (config.AppSettings, error) {
	def := config.DefaultSettings()
	var raw string
	err := r.db.QueryRow(`SELECT value FROM app_settings WHERE key = ?`, settingsKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return def, nil
	}
	if err != nil {
		return def, err
	}
	if err := json.Unmarshal([]byte(raw), &def); err != nil {
		return config.DefaultSettings(), nil
	}
	var probe struct {
		UnsafeDmlGuardMode *string `json:"unsafeDmlGuardMode"`
		WarnPrdUnsafeDml   *bool   `json:"warnPrdUnsafeDml"`
	}
	if err := json.Unmarshal([]byte(raw), &probe); err == nil && probe.UnsafeDmlGuardMode == nil {
		if probe.WarnPrdUnsafeDml != nil && !*probe.WarnPrdUnsafeDml {
			def.UnsafeDmlGuardMode = "never"
		} else {
			def.UnsafeDmlGuardMode = ""
		}
	}
	return normalizeAppSettings(def), nil
}

func isValidHexColor(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for i := 1; i < 7; i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func isValidCustomThemeID(id string) bool {
	if !strings.HasPrefix(id, "custom:") {
		return false
	}
	slug := id[len("custom:"):]
	if len(slug) == 0 || len(slug) > 64 {
		return false
	}
	for i := 0; i < len(slug); i++ {
		c := slug[i]
		isLower := c >= 'a' && c <= 'z'
		isDigit := c >= '0' && c <= '9'
		if !isLower && !isDigit && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

func normalizeAppSettings(s config.AppSettings) config.AppSettings {
	def := config.DefaultSettings()
	switch s.SessionMode {
	case "multi", "dual", "single":
	default:
		s.SessionMode = def.SessionMode
	}
	switch s.Theme {
	case "system", "classic", "pure-light", "warm-paper", "night", "obsidian", "nord", "tokyo-night":
	default:
		if !isValidCustomThemeID(s.Theme) {
			s.Theme = def.Theme
		}
	}
	s.AccentColor = strings.TrimSpace(s.AccentColor)
	if s.AccentColor != "" && !isValidHexColor(s.AccentColor) {
		s.AccentColor = ""
	}
	switch s.ForUpdateLockMode {
	case "optimistic", "eager":
	default:
		s.ForUpdateLockMode = def.ForUpdateLockMode
	}
	if s.KeepAliveSeconds < 0 {
		s.KeepAliveSeconds = 0
	} else if s.KeepAliveSeconds > 600 {
		s.KeepAliveSeconds = 600
	}
	if s.QueryTimeoutSeconds < 0 {
		s.QueryTimeoutSeconds = 0
	} else if s.QueryTimeoutSeconds > 3600 {
		s.QueryTimeoutSeconds = 3600
	}
	if !isValidHexColor(s.EnvColorDEV) {
		s.EnvColorDEV = def.EnvColorDEV
	}
	if !isValidHexColor(s.EnvColorQAS) {
		s.EnvColorQAS = def.EnvColorQAS
	}
	if !isValidHexColor(s.EnvColorPRD) {
		s.EnvColorPRD = def.EnvColorPRD
	}
	switch s.ConfirmCommitMode {
	case "prd", "qas_prd", "always", "never":
	default:
		s.ConfirmCommitMode = def.ConfirmCommitMode
	}
	switch s.UnsafeDmlGuardMode {
	case "all", "qas_prd", "prd", "never":
	default:
		s.UnsafeDmlGuardMode = def.UnsafeDmlGuardMode
	}
	if s.DefaultPageSize < 25 || s.DefaultPageSize > 2000 {
		s.DefaultPageSize = def.DefaultPageSize
	}
	if s.DbmsOutputBufferSize < 0 {
		s.DbmsOutputBufferSize = 0
	}
	if strings.TrimSpace(s.EditorFontFamily) == "" {
		s.EditorFontFamily = def.EditorFontFamily
	}
	if s.EditorFontSize < 9 || s.EditorFontSize > 24 {
		s.EditorFontSize = def.EditorFontSize
	}
	if s.EditorTabSize < 2 || s.EditorTabSize > 8 {
		s.EditorTabSize = def.EditorTabSize
	}
	if s.GridFontSize < 9 || s.GridFontSize > 22 {
		s.GridFontSize = def.GridFontSize
	}
	if s.NumberFormat != "grouped" {
		s.NumberFormat = "plain"
	}
	if s.AutoReplaceRules == nil {
		s.AutoReplaceRules = def.AutoReplaceRules
	}
	switch s.SqlFormatKeywordCase {
	case "upper", "lower", "preserve":
	default:
		s.SqlFormatKeywordCase = def.SqlFormatKeywordCase
	}
	if s.CodeAssistDelayMs < 0 {
		s.CodeAssistDelayMs = 0
	} else if s.CodeAssistDelayMs > 2000 {
		s.CodeAssistDelayMs = 2000
	}
	switch s.CodeAssistInsertCase {
	case "preserve", "upper", "lower":
	default:
		s.CodeAssistInsertCase = def.CodeAssistInsertCase
	}
	if s.HistoryMaxEntries < 0 {
		s.HistoryMaxEntries = 0
	}
	if s.AutoRecoverySeconds < 0 {
		s.AutoRecoverySeconds = 0
	} else if s.AutoRecoverySeconds > 600 {
		s.AutoRecoverySeconds = 600
	}
	s.ExportFilenamePattern = strings.TrimSpace(s.ExportFilenamePattern)
	if s.ExportFilenamePattern == "" {
		s.ExportFilenamePattern = def.ExportFilenamePattern
	} else if len(s.ExportFilenamePattern) > 200 {
		s.ExportFilenamePattern = s.ExportFilenamePattern[:200]
	}
	if s.RecentFiles == nil {
		s.RecentFiles = []string{}
	} else if len(s.RecentFiles) > 15 {
		s.RecentFiles = s.RecentFiles[:15]
	}
	mergedKeys := config.DefaultKeyBindings()
	for k, v := range s.KeyBindings {
		if strings.TrimSpace(v) != "" {
			mergedKeys[k] = strings.TrimSpace(v)
		}
	}
	s.KeyBindings = mergedKeys
	return s
}

func (r *ConnectionRepo) SaveSettings(s config.AppSettings) (config.AppSettings, error) {
	s = normalizeAppSettings(s)
	b, err := json.Marshal(s)
	if err != nil {
		return s, err
	}
	_, err = r.db.Exec(`
		INSERT INTO app_settings(key, value) VALUES(?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, settingsKey, string(b))
	return s, err
}
