package pluginhost

// PluginManifest describes an external folder plugin loaded from <ExeDir>/plugins/<id>/manifest.json.
type PluginManifest struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	TabTitle    string   `json:"tabTitle"`
	Version     string   `json:"version"`
	Description string   `json:"description"`
	Entry       string   `json:"entry"`
	Icon        string   `json:"icon,omitempty"`
	Shortcut    string   `json:"shortcut,omitempty"`
	BossKey     string   `json:"bossKey,omitempty"`
	Permissions []string `json:"permissions,omitempty"`
	Dir         string   `json:"-"`
}

// ExtensionInfo describes an unpacked Chrome MV2/MV3 extension in plugins/<pluginId>/extensions/.
type ExtensionInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
	PopupPath   string `json:"popupPath,omitempty"`
	IconPath    string `json:"iconPath,omitempty"`
	Dir         string `json:"-"`
}
