package config

// AppSettings stores user-configurable IDE preferences persisted in SQLite.
type AppSettings struct {
	SessionMode       string   `json:"sessionMode"`       // multi | dual | single
	KeepAliveSeconds  int      `json:"keepAliveSeconds"`  // heartbeat interval in seconds (0 = disabled)
	ForUpdateLockMode string   `json:"forUpdateLockMode"` // optimistic | eager
	TNSAdminPath      string   `json:"tnsAdminPath"`      // optional custom tnsnames.ora file or directory
	Theme             string   `json:"theme"`             // classic | night
	EditorFontFamily  string   `json:"editorFontFamily"`
	EditorFontSize    int      `json:"editorFontSize"`
	GridFontSize      int      `json:"gridFontSize"`
	DateFormat        string   `json:"dateFormat"`   // YYYY-MM-DD HH24:MI:SS | DD/MM/YYYY HH24:MI:SS | YYYY-MM-DD
	NumberFormat      string   `json:"numberFormat"` // plain | grouped
	RecentFiles       []string `json:"recentFiles"`
}

// DefaultSettings returns safe baseline settings matching PL/SQL Developer defaults.
func DefaultSettings() AppSettings {
	return AppSettings{
		SessionMode:       "multi",
		KeepAliveSeconds:  60,
		ForUpdateLockMode: "optimistic",
		TNSAdminPath:      "",
		Theme:             "classic",
		EditorFontFamily:  `Consolas, "Cascadia Mono", "Courier New", monospace`,
		EditorFontSize:    12,
		GridFontSize:      12,
		DateFormat:        "YYYY-MM-DD HH24:MI:SS",
		NumberFormat:      "plain",
		RecentFiles:       []string{},
	}
}
