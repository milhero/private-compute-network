package api

// LocalSettings are the settings of this device that the desktop app shows and changes through
// the local API.
type LocalSettings struct {
	// WhileActive is full, gentle or away; Modes lists the ones this device supports.
	WhileActive string        `json:"while_active"`
	Modes       []string      `json:"modes"`
	Limits      LocalLimits   `json:"limits"`
	CacheLimit  Bytes         `json:"cache_limit"`
	Hardware    LocalHardware `json:"hardware"`
}

// LocalLimits is what jobs on this device may use.
type LocalLimits struct {
	CPUs   float64 `json:"cpus"`
	Memory Bytes   `json:"memory"`
	GPU    bool    `json:"gpu"`
}

// LocalHardware is what the device has, the bounds of the settings.
type LocalHardware struct {
	CPUs int `json:"cpus"`
	// Memory is what the agent sees: inside WSL, the memory WSL was given.
	Memory Bytes `json:"memory"`
	// HostMemory is the memory of the whole PC when the agent sees only WSL's share; 0 when unknown.
	HostMemory Bytes `json:"host_memory,omitempty"`
	GPU        bool  `json:"gpu"`
	DiskFree   Bytes `json:"disk_free"`
	CacheUsed  Bytes `json:"cache_used"`
}

// LocalSettingsUpdate changes settings; a field left out stays as it is.
type LocalSettingsUpdate struct {
	WhileActive *string            `json:"while_active,omitempty"`
	Limits      *LocalLimitsUpdate `json:"limits,omitempty"`
	CacheLimit  *Bytes             `json:"cache_limit,omitempty"`
}

// LocalLimitsUpdate changes limits; a field left out stays as it is.
type LocalLimitsUpdate struct {
	CPUs   *float64 `json:"cpus,omitempty"`
	Memory *Bytes   `json:"memory,omitempty"`
	GPU    *bool    `json:"gpu,omitempty"`
}

// CacheCleared says how much clearing the cache freed.
type CacheCleared struct {
	Freed Bytes `json:"freed"`
}
