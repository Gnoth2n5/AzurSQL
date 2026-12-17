package config

// AppSettings stores user-configurable IDE preferences persisted in SQLite.
type AppSettings struct {
	SessionMode      string `json:"sessionMode"`      // multi | dual | single
	KeepAliveSeconds int    `json:"keepAliveSeconds"` // heartbeat interval in seconds (0 = disabled)
	TNSAdminPath     string `json:"tnsAdminPath"`     // optional custom tnsnames.ora file or directory
	Theme            string `json:"theme"`            // classic | night
}

// DefaultSettings returns safe baseline settings matching PL/SQL Developer defaults.
func DefaultSettings() AppSettings {
	return AppSettings{
		SessionMode:      "multi",
		KeepAliveSeconds: 60,
		TNSAdminPath:     "",
		Theme:            "classic",
	}
}
