package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	goruntime "runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/milhero/private-compute-network/agent/presence"
	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/config"
	"github.com/milhero/private-compute-network/internal/relay"
)

// Bounds of the settings the desktop app may change.
const (
	minMemory      = api.GiB
	memoryHeadroom = 2 * api.GiB // left to the system when jobs take the most memory
	minCacheLimit  = 2 * api.GiB
	// gpuRecheck is how long a device that found no GPU waits before it looks again: the driver
	// may come up after the agent.
	gpuRecheck = time.Minute
)

// validateSettings checks an update against the device's hardware and returns a message per
// field path that is out of bounds; empty when all fields are fine.
func validateSettings(u api.LocalSettingsUpdate, hw api.LocalHardware, modes []string) map[string]string {
	errs := map[string]string{}
	if u.WhileActive != nil && !slices.Contains(modes, *u.WhileActive) {
		errs["while_active"] = "must be one of " + strings.Join(modes, ", ")
	}
	if l := u.Limits; l != nil {
		if l.CPUs != nil && (*l.CPUs < 1 || *l.CPUs > float64(hw.CPUs)) {
			errs["limits.cpus"] = fmt.Sprintf("must be from 1 to %d", hw.CPUs)
		}
		if l.Memory != nil {
			top := hw.Memory - memoryHeadroom
			switch {
			case *l.Memory < minMemory:
				errs["limits.memory"] = "must be at least " + minMemory.Human()
			case hw.Memory > 0 && *l.Memory > top:
				errs["limits.memory"] = fmt.Sprintf("must be at most %s, %s less than the %s this device has", top.Human(), memoryHeadroom.Human(), hw.Memory.Human())
			}
		}
		if l.GPU != nil && *l.GPU && !hw.GPU {
			errs["limits.gpu"] = "no GPU found on this device"
		}
	}
	if u.CacheLimit != nil && *u.CacheLimit < minCacheLimit {
		errs["cache_limit"] = "must be at least " + minCacheLimit.Human()
	}
	return errs
}

// hardware is what the device has. A GPU once found stays found; without one the device looks
// again after gpuRecheck.
func (a *Agent) hardware() api.LocalHardware {
	load := a.Load()
	var host api.Bytes
	if a.Presence != nil {
		_, host, _ = a.Presence.HostMemory()
	}
	return api.LocalHardware{CPUs: goruntime.NumCPU(), Memory: load.MemTotal, HostMemory: host, GPU: a.hasGPU(), DiskFree: load.DiskFree, CacheUsed: api.Bytes(a.Cache.Usage())}
}

func (a *Agent) hasGPU() bool {
	a.gpuMu.Lock()
	defer a.gpuMu.Unlock()
	now := time.Now()
	if a.now != nil {
		now = a.now()
	}
	if a.gpu || (!a.gpuChecked.IsZero() && now.Sub(a.gpuChecked) < gpuRecheck) {
		return a.gpu
	}
	probe := a.GPUProbe
	if probe == nil {
		probe = presence.HasNvidiaGPU
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	a.gpu, a.gpuChecked = probe(ctx), now
	return a.gpu
}

func (a *Agent) settings() api.LocalSettings {
	hw := a.hardware()
	a.mu.Lock()
	defer a.mu.Unlock()
	mode := a.Cfg.Presence.WhileActive
	if mode == "" {
		mode = config.WhileActiveFull
	}
	l := a.Cfg.Limits
	return api.LocalSettings{
		WhileActive: mode,
		Modes:       a.Modes(),
		Limits:      api.LocalLimits{CPUs: l.CPUs, Memory: l.Memory, GPU: l.GPU},
		CacheLimit:  api.Bytes(a.Cache.Limit()),
		Hardware:    hw,
	}
}

func (a *Agent) getSettings(w http.ResponseWriter, r *http.Request) {
	writeLocal(w, http.StatusOK, a.settings())
}

// putSettings applies an update all or nothing: any field out of bounds leaves everything as it
// was and answers with every field's message.
func (a *Agent) putSettings(w http.ResponseWriter, r *http.Request) {
	if a.ConfigDir == "" {
		relay.Error(w, http.StatusServiceUnavailable, api.ErrCodeInternal, "this agent has no config folder")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<10))
	if err != nil {
		relay.Error(w, http.StatusBadRequest, api.ErrCodeBadRequest, "request too large")
		return
	}
	var u api.LocalSettingsUpdate
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&u); err != nil {
		writeLocal(w, http.StatusBadRequest, api.APIError{Code: api.ErrCodeBadRequest, Message: "invalid settings", Fields: map[string]string{"": err.Error()}})
		return
	}
	if errs := validateSettings(u, a.hardware(), a.Modes()); len(errs) > 0 {
		writeLocal(w, http.StatusBadRequest, api.APIError{Code: api.ErrCodeBadRequest, Message: "settings out of bounds", Fields: errs})
		return
	}
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	l, err := config.LoadLocal(a.ConfigDir)
	if err != nil {
		relay.Error(w, http.StatusInternalServerError, api.ErrCodeInternal, err.Error())
		return
	}
	changed := merge(&l, u)
	if len(changed) == 0 {
		writeLocal(w, http.StatusOK, a.settings())
		return
	}
	if err := config.SaveLocal(a.ConfigDir, l); err != nil {
		relay.Error(w, http.StatusInternalServerError, api.ErrCodeInternal, err.Error())
		return
	}
	a.mu.Lock()
	l.Apply(&a.Cfg)
	cacheLimit, gpu := a.Cfg.CacheLimit, a.Cfg.Limits.GPU
	a.mu.Unlock()
	a.Runner.SetGPU(gpu)
	if u.CacheLimit != nil {
		a.Cache.SetLimit(int64(cacheLimit))
		go a.Cache.Enforce()
	}
	a.Log.Info("local settings changed", "set", strings.Join(changed, " "))
	a.signal()
	writeLocal(w, http.StatusOK, a.settings())
}

// merge copies the fields an update sets into the local file and names each with its new value.
func merge(l *config.Local, u api.LocalSettingsUpdate) []string {
	var changed []string
	if u.WhileActive != nil {
		l.WhileActive = u.WhileActive
		changed = append(changed, "while_active="+*u.WhileActive)
	}
	if u.CacheLimit != nil {
		l.CacheLimit = u.CacheLimit
		changed = append(changed, "cache_limit="+u.CacheLimit.Human())
	}
	if ul := u.Limits; ul != nil {
		if l.Limits == nil {
			l.Limits = &config.LocalLimits{}
		}
		if ul.CPUs != nil {
			l.Limits.CPUs = ul.CPUs
			changed = append(changed, "limits.cpus="+strconv.FormatFloat(*ul.CPUs, 'f', -1, 64))
		}
		if ul.Memory != nil {
			l.Limits.Memory = ul.Memory
			changed = append(changed, "limits.memory="+ul.Memory.Human())
		}
		if ul.GPU != nil {
			l.Limits.GPU = ul.GPU
			changed = append(changed, "limits.gpu="+strconv.FormatBool(*ul.GPU))
		}
	}
	return changed
}

// clearCache empties the cache and deletes the images pcn fetched while no job runs.
func (a *Agent) clearCache(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	busy := len(a.running) > 0
	a.mu.Unlock()
	if busy {
		relay.Error(w, http.StatusConflict, api.ErrCodeBusy, "a job is running; clear the cache when it is done")
		return
	}
	before, _ := diskFree(a.Runner.JobsDir)
	freed, err := a.Cache.TrimTo(0)
	if err != nil {
		relay.Error(w, http.StatusInternalServerError, api.ErrCodeInternal, err.Error())
		return
	}
	// Images share layers, so what the disk gained says more than their sizes.
	if a.Runner.TrimImages(r.Context(), 0) > 0 {
		if after, ok := diskFree(a.Runner.JobsDir); ok && after > before {
			freed = max(freed, int64(after-before))
		}
	}
	a.Log.Info("cache cleared from the desktop app", "freed", api.Bytes(freed).Human())
	writeLocal(w, http.StatusOK, api.CacheCleared{Freed: api.Bytes(freed)})
}

func writeLocal(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
