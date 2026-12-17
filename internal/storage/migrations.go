package storage

import (
	"database/sql"
	"fmt"
)

type migration struct {
	version int
	sql     string
}

var schemaMigrations = []migration{
	{
		version: 1,
		sql: `
CREATE TABLE IF NOT EXISTS schema_migrations (
	version INTEGER PRIMARY KEY,
	applied_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS connection_folders (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL UNIQUE,
	sort_order INTEGER NOT NULL DEFAULT 0,
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS connections (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	folder_id INTEGER NULL REFERENCES connection_folders(id) ON DELETE SET NULL,
	name TEXT NOT NULL,
	env_tag TEXT NOT NULL DEFAULT 'DEV',
	conn_type TEXT NOT NULL DEFAULT 'tns',
	tns_alias TEXT NOT NULL DEFAULT '',
	tns_descriptor TEXT NOT NULL DEFAULT '',
	host TEXT NOT NULL DEFAULT '',
	port INTEGER NOT NULL DEFAULT 1521,
	service_name TEXT NOT NULL DEFAULT '',
	sid TEXT NOT NULL DEFAULT '',
	username TEXT NOT NULL,
	password_enc BLOB NULL,
	save_password INTEGER NOT NULL DEFAULT 0,
	connect_as TEXT NOT NULL DEFAULT 'NORMAL',
	last_used_at DATETIME NULL,
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
	updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_connections_folder ON connections(folder_id);
CREATE INDEX IF NOT EXISTS idx_connections_name ON connections(name);

CREATE TABLE IF NOT EXISTS app_settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
`,
	},
	{
		version: 2,
		sql: `
CREATE TABLE IF NOT EXISTS browser_favorites (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	profile_id INTEGER NOT NULL DEFAULT 0,
	owner TEXT NOT NULL,
	object_type TEXT NOT NULL,
	object_name TEXT NOT NULL,
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
	UNIQUE(profile_id, owner, object_type, object_name)
);

CREATE TABLE IF NOT EXISTS browser_filters (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL UNIQUE,
	owner_scope TEXT NOT NULL DEFAULT 'MY',
	name_pattern TEXT NOT NULL DEFAULT '',
	where_clause TEXT NOT NULL DEFAULT ''
);
`,
	},
	{
		version: 3,
		sql: `
CREATE TABLE IF NOT EXISTS schema_metadata_cache (
	cache_key  TEXT PRIMARY KEY,
	payload    TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
`,
	},
	{
		version: 4,
		sql: `
CREATE TABLE IF NOT EXISTS bind_history (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	script_key TEXT NOT NULL,
	var_name   TEXT NOT NULL,
	var_type   TEXT NOT NULL,
	direction  TEXT NOT NULL,
	var_value  TEXT NOT NULL,
	is_null    INTEGER NOT NULL DEFAULT 0,
	updated_at TEXT NOT NULL,
	UNIQUE(script_key, var_name)
);

CREATE INDEX IF NOT EXISTS idx_bind_history_key ON bind_history(script_key);

CREATE TABLE IF NOT EXISTS plan_snapshots (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	name       TEXT NOT NULL,
	sql_text   TEXT NOT NULL,
	total_cost REAL NOT NULL DEFAULT 0,
	plan_json  TEXT NOT NULL,
	raw_text   TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);
`,
	},
	{
		version: 5,
		sql: `
CREATE TABLE IF NOT EXISTS search_presets (
	id                INTEGER PRIMARY KEY AUTOINCREMENT,
	name              TEXT NOT NULL UNIQUE,
	skip_patterns_json TEXT NOT NULL,
	max_rows          INTEGER NOT NULL DEFAULT 2000000,
	worker_count      INTEGER NOT NULL DEFAULT 4,
	slow_threshold_ms INTEGER NOT NULL DEFAULT 2000,
	updated_at        TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS recovery_tabs (
	tab_id       TEXT PRIMARY KEY,
	kind         TEXT NOT NULL,
	title        TEXT NOT NULL,
	profile_id   INTEGER NOT NULL DEFAULT 0,
	file_path    TEXT NOT NULL DEFAULT '',
	content_json TEXT NOT NULL,
	is_dirty     INTEGER NOT NULL DEFAULT 0,
	sort_order   INTEGER NOT NULL DEFAULT 0,
	updated_at   TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS query_history (
	id            INTEGER PRIMARY KEY AUTOINCREMENT,
	executed_at   TEXT NOT NULL,
	profile_id    INTEGER NOT NULL DEFAULT 0,
	profile_name  TEXT NOT NULL DEFAULT '',
	username      TEXT NOT NULL DEFAULT '',
	database_name TEXT NOT NULL DEFAULT '',
	sql_text      TEXT NOT NULL,
	elapsed_ms    INTEGER NOT NULL DEFAULT 0,
	status        TEXT NOT NULL DEFAULT 'OK',
	error_msg     TEXT NOT NULL DEFAULT '',
	rows_info     TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_query_history_time ON query_history(executed_at DESC);

CREATE VIRTUAL TABLE IF NOT EXISTS query_history_fts USING fts5(
	sql_text,
	profile_name,
	database_name,
	content='query_history',
	content_rowid='id'
);

CREATE TRIGGER IF NOT EXISTS trg_query_history_ai AFTER INSERT ON query_history BEGIN
	INSERT INTO query_history_fts(rowid, sql_text, profile_name, database_name)
	VALUES (new.id, new.sql_text, new.profile_name, new.database_name);
END;

CREATE TRIGGER IF NOT EXISTS trg_query_history_ad AFTER DELETE ON query_history BEGIN
	INSERT INTO query_history_fts(query_history_fts, rowid, sql_text, profile_name, database_name)
	VALUES ('delete', old.id, old.sql_text, old.profile_name, old.database_name);
END;

CREATE TRIGGER IF NOT EXISTS trg_query_history_au AFTER UPDATE ON query_history BEGIN
	INSERT INTO query_history_fts(query_history_fts, rowid, sql_text, profile_name, database_name)
	VALUES ('delete', old.id, old.sql_text, old.profile_name, old.database_name);
	INSERT INTO query_history_fts(rowid, sql_text, profile_name, database_name)
	VALUES (new.id, new.sql_text, new.profile_name, new.database_name);
END;

CREATE TABLE IF NOT EXISTS sql_snippets (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	name       TEXT NOT NULL UNIQUE,
	category   TEXT NOT NULL DEFAULT 'General',
	shortcut   TEXT NOT NULL DEFAULT '',
	body       TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS workspaces (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	name        TEXT NOT NULL UNIQUE,
	layout_json TEXT NOT NULL,
	updated_at  TEXT NOT NULL
);
`,
	},
	{
		version: 6,
		sql: `
ALTER TABLE connections ADD COLUMN sort_order INTEGER NOT NULL DEFAULT 0;
UPDATE connections SET sort_order = (
	SELECT COUNT(*) FROM connections c2
	 WHERE COALESCE(c2.folder_id, -1) = COALESCE(connections.folder_id, -1)
	   AND (LOWER(c2.name) < LOWER(connections.name)
	        OR (LOWER(c2.name) = LOWER(connections.name) AND c2.id < connections.id))
);
`,
	},
}

// ApplyMigrations executes pending SQLite schema migrations atomically.
func ApplyMigrations(db *sql.DB) error {
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY, applied_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP);`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	var current int
	if err := db.QueryRow(`SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&current); err != nil {
		return fmt.Errorf("query migration version: %w", err)
	}

	for _, m := range schemaMigrations {
		if m.version <= current {
			continue
		}
		tx, err := db.Begin()
		if err != nil {
			return fmt.Errorf("begin migration %d: %w", m.version, err)
		}
		if _, err := tx.Exec(m.sql); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("exec migration %d: %w", m.version, err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations(version) VALUES(?)`, m.version); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration %d: %w", m.version, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %d: %w", m.version, err)
		}
	}
	return nil
}
