package app

// AppVersion is the current semantic version reported by the CLI and /api/status.
const AppVersion = "0.1.0"

// Status is the JSON contract returned by GET /api/status and all mutating POST endpoints.
type Status struct {
	Platform   string       `json:"platform"`
	AppVersion string       `json:"appVersion"`
	Steam      SteamStatus  `json:"steam"`
	Engine     EngineStatus `json:"engine"`
	Freeze     FreezeStatus `json:"freeze"`
	Games      []GameStatus `json:"games"`
	Problems   []string     `json:"problems"`
}

// SteamStatus describes the local Steam installation and process state.
type SteamStatus struct {
	Found        bool   `json:"found"`
	Root         string `json:"root"`
	Build        string `json:"build"`
	Running      bool   `json:"running"`
	EngineLoaded bool   `json:"engineLoaded"`
}

// EngineStatus describes the active family-share engine state.
type EngineStatus struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	License         string `json:"license"`
	Installed       bool   `json:"installed"`
	Version         string `json:"version"`
	LatestVersion   string `json:"latestVersion"`
	UpdateAvailable bool   `json:"updateAvailable"`
	Compatible      *bool  `json:"compatible"`
	Detail          string `json:"detail"`
}

// FreezeStatus indicates whether Steam client self-updates are frozen via steam.cfg.
type FreezeStatus struct {
	Enabled bool `json:"enabled"`
}

// GameStatus represents an installed or manually-enabled Steam game.
type GameStatus struct {
	AppID     int    `json:"appid"`
	Name      string `json:"name"`
	Installed bool   `json:"installed"`
	Enabled   bool   `json:"enabled"`
}

// LogsResponse is returned by GET /api/logs.
type LogsResponse struct {
	Lines []string `json:"lines"`
}

// ErrorResponse is returned on HTTP 4xx/5xx errors.
type ErrorResponse struct {
	Error string `json:"error"`
}

// Config is persisted at <userConfigDir>/TripleAAABatteries/config.json.
type Config struct {
	EnabledAppIDs  []int             `json:"enabledAppIds"`
	EngineVersion  string            `json:"engineVersion"`
	InstalledFiles map[string]string `json:"installedFiles"`
}
