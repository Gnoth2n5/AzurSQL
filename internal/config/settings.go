package config

// AppSettings stores user-configurable IDE preferences persisted in SQLite.
type AppSettings struct {
	// Oracle & Session
	SessionMode         string `json:"sessionMode"`         // multi | dual | single
	KeepAliveSeconds    int    `json:"keepAliveSeconds"`    // heartbeat interval in seconds (0 = disabled)
	ForUpdateLockMode   string `json:"forUpdateLockMode"`   // optimistic | eager
	TNSAdminPath        string `json:"tnsAdminPath"`        // optional custom tnsnames.ora file or directory
	SessionInitSQL      string `json:"sessionInitSql"`      // SQL executed on each new physical Oracle session
	UseDBAViews         bool   `json:"useDbaViews"`         // prefer DBA_* over ALL_* with ORA-00942 fallback
	QueryTimeoutSeconds int    `json:"queryTimeoutSeconds"` // query timeout in seconds (0 = unlimited)
	AutoReconnect       bool   `json:"autoReconnect"`       // auto-reconnect non-dirty sessions on disconnect
	EnvColorDEV         string `json:"envColorDev"`         // #RRGGBB
	EnvColorQAS         string `json:"envColorQas"`         // #RRGGBB
	EnvColorPRD         string `json:"envColorPrd"`         // #RRGGBB

	// SQL Window & Grid
	AutoSelectDefault    bool   `json:"autoSelectDefault"`
	CommitOnPost         bool   `json:"commitOnPost"`
	ConfirmCommitMode    string `json:"confirmCommitMode"`  // prd | qas_prd | always | never
	UnsafeDmlGuardMode   string `json:"unsafeDmlGuardMode"` // all | qas_prd | prd | never
	DefaultPageSize      int    `json:"defaultPageSize"`
	GridShowNullLabel    bool   `json:"gridShowNullLabel"`
	GridZebraRows        bool   `json:"gridZebraRows"`
	GridCopyWithHeader   bool   `json:"gridCopyWithHeader"`
	DbmsOutputDefault    bool   `json:"dbmsOutputDefault"`
	DbmsOutputBufferSize int    `json:"dbmsOutputBufferSize"` // 0 = unlimited
	NumberFormat         string `json:"numberFormat"`         // plain | grouped
	GridFontSize         int    `json:"gridFontSize"`

	// Editor, AutoReplace & Formatter
	Theme                     string            `json:"theme"`       // system | classic | pure-light | warm-paper | night | obsidian | nord | tokyo-night | custom:<slug>
	AccentColor               string            `json:"accentColor"` // optional #RRGGBB override ("" = theme default)
	EditorFontFamily          string            `json:"editorFontFamily"`
	EditorFontSize            int               `json:"editorFontSize"`
	EditorTabSize             int               `json:"editorTabSize"`
	EditorInsertSpaces        bool              `json:"editorInsertSpaces"`
	EditorWordWrap            bool              `json:"editorWordWrap"`
	EditorHighlightActiveLine bool              `json:"editorHighlightActiveLine"`
	EditorShowWhitespace      bool              `json:"editorShowWhitespace"`
	EditorFolding             bool              `json:"editorFolding"`
	AutoReplaceEnabled        bool              `json:"autoReplaceEnabled"`
	AutoReplaceRules          map[string]string `json:"autoReplaceRules"`
	SqlFormatKeywordCase      string            `json:"sqlFormatKeywordCase"` // upper | lower | preserve
	SqlFormatBeforeSave       bool              `json:"sqlFormatBeforeSave"`

	// Code Assistant
	CodeAssistAutoPopup  bool   `json:"codeAssistAutoPopup"`
	CodeAssistDelayMs    int    `json:"codeAssistDelayMs"`
	CodeAssistInsertCase string `json:"codeAssistInsertCase"` // preserve | upper | lower
	CodeAssistAliasAware bool   `json:"codeAssistAliasAware"`

	// Files, History & Auto-Recovery
	DefaultSqlDir         string   `json:"defaultSqlDir"`
	DefaultExportDir      string   `json:"defaultExportDir"`
	ExportFilenamePattern string   `json:"exportFilenamePattern"`
	StoreQueryHistory     bool     `json:"storeQueryHistory"`
	HistoryMaxEntries   int      `json:"historyMaxEntries"`
	HistoryStoreErrors  bool     `json:"historyStoreErrors"`
	AutoRecoverySeconds int      `json:"autoRecoverySeconds"`
	RecentFiles         []string `json:"recentFiles"`

	// Local Update Channel
	UpdateChannelURL    string `json:"updateChannelUrl"`
	AutoCheckUpdates    bool   `json:"autoCheckUpdates"`
	SyncPluginsOnUpdate bool   `json:"syncPluginsOnUpdate"`

	// Key Configuration
	KeyBindings map[string]string `json:"keyBindings"`
}

// DefaultAutoReplaceRules returns PL/SQL Developer style SQL shorthand expansions.
func DefaultAutoReplaceRules() map[string]string {
	return map[string]string{
		"sf":  "SELECT * FROM ",
		"sfa": "SELECT a.*, a.ROWID FROM ",
		"scf": "SELECT COUNT(*) FROM ",
		"df":  "DELETE FROM ",
		"uf":  "UPDATE ",
		"wh":  "WHERE ",
		"ob":  "ORDER BY ",
		"gb":  "GROUP BY ",
		"fu":  "FOR UPDATE",
		"ii":  "INSERT INTO ",
	}
}

// DefaultKeyBindings returns default shortcut bindings matching PL/SQL Developer.
func DefaultKeyBindings() map[string]string {
	return map[string]string{
		"execute":       "F8",
		"explainPlan":   "F5",
		"commit":        "F10",
		"rollback":      "Shift+F10",
		"breakExec":     "Shift+Escape",
		"recallHistory": "Ctrl+E",
		"newSql":        "Ctrl+N",
		"toggleSidebar": "Ctrl+B",
		"formatSql":     "Ctrl+Shift+F",
		"toggleComment": "Ctrl+/",
		"reloadCols":    "Ctrl+Shift+R",
		"reloadAllCols": "Ctrl+Alt+Shift+R",
		"pasteAsIn":     "Ctrl+Shift+I",
	}
}

// DefaultSettings returns safe baseline settings matching PL/SQL Developer defaults.
func DefaultSettings() AppSettings {
	return AppSettings{
		SessionMode:               "multi",
		KeepAliveSeconds:          60,
		ForUpdateLockMode:         "optimistic",
		TNSAdminPath:              "",
		SessionInitSQL:            "",
		UseDBAViews:               false,
		QueryTimeoutSeconds:       0,
		AutoReconnect:             false,
		EnvColorDEV:               "#11769C",
		EnvColorQAS:               "#D9822B",
		EnvColorPRD:               "#C93B3B",
		AutoSelectDefault:         true,
		CommitOnPost:              false,
		ConfirmCommitMode:         "prd",
		UnsafeDmlGuardMode:        "all",
		DefaultPageSize:           100,
		GridShowNullLabel:         true,
		GridZebraRows:             true,
		GridCopyWithHeader:        false,
		DbmsOutputDefault:         false,
		DbmsOutputBufferSize:      0,
		NumberFormat:              "plain",
		GridFontSize:              12,
		Theme:                     "classic",
		EditorFontFamily:          `Consolas, "Cascadia Mono", "Courier New", monospace`,
		EditorFontSize:            12,
		EditorTabSize:             2,
		EditorInsertSpaces:        true,
		EditorWordWrap:            false,
		EditorHighlightActiveLine: true,
		EditorShowWhitespace:      false,
		EditorFolding:             true,
		AutoReplaceEnabled:        true,
		AutoReplaceRules:          DefaultAutoReplaceRules(),
		SqlFormatKeywordCase:      "upper",
		SqlFormatBeforeSave:       false,
		CodeAssistAutoPopup:       true,
		CodeAssistDelayMs:         150,
		CodeAssistInsertCase:      "preserve",
		CodeAssistAliasAware:      true,
		DefaultSqlDir:             "",
		DefaultExportDir:          "",
		ExportFilenamePattern:     "{{table}}_{{timestamp}}",
		StoreQueryHistory:         true,
		HistoryMaxEntries:         2000,
		HistoryStoreErrors:        true,
		AutoRecoverySeconds:       20,
		RecentFiles:               []string{},
		UpdateChannelURL:          "http://127.0.0.1:17890",
		AutoCheckUpdates:          false,
		SyncPluginsOnUpdate:       true,
		KeyBindings:               DefaultKeyBindings(),
	}
}
