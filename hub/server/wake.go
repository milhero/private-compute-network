package server

import (
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/wol"
)

// wakeDevice sends Wake-on-LAN to a device that is off. A device that is already online is left
// alone, so pressing the button twice does not mark a machine someone uses as woken by the hub.
func (s *Server) wakeDevice(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	d, err := s.Store.Device(name)
	if err != nil {
		s.storeError(w, err)
		return
	}
	if d.Wake == nil {
		writeError(w, http.StatusConflict, api.ErrCodeNotWakeable, wol.ErrNotWakeable.Error())
		return
	}
	if !d.Online {
		if err := s.Waker.Wake(name); err != nil {
			s.Log.Error("wake", "device", name, "err", err)
			writeError(w, http.StatusBadGateway, api.ErrCodeInternal, err.Error())
			return
		}
		_ = s.Store.Audit(identity(r).Name, "wake", name, "")
		s.deviceChanged(name)
	}
	if d, err = s.Store.Device(name); err != nil {
		s.storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

// autoWake is called by the scheduler when queued work finishes clearly sooner on a sleeping device.
func (s *Server) autoWake(name, reason string) {
	if err := s.Waker.Wake(name); err != nil {
		s.Log.Error("automatic wake", "device", name, "err", err)
		return
	}
	s.Log.Info("woke device", "device", name, "reason", reason)
	_ = s.Store.Audit("hub", "wake", name, reason)
	s.deviceChanged(name)
}

// setWake changes how a device is woken. Observers (Home Assistant) may only switch and pause
// automatic waking; the MAC address and broadcast stay with the admin.
func (s *Server) setWake(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var req api.WakeSettings
	if !readJSON(w, r, &req) {
		return
	}
	id := identity(r)
	if !id.Has(api.RoleClient) && (req.MAC != nil || req.Broadcast != nil || req.IdleOff != nil) {
		writeError(w, http.StatusForbidden, api.ErrCodeForbidden, "this device may only switch and pause automatic waking")
		return
	}
	if err := checkWake(req); err != nil {
		writeError(w, http.StatusBadRequest, api.ErrCodeBadRequest, err.Error())
		return
	}
	d, err := s.Store.Device(name)
	if err != nil {
		s.storeError(w, err)
		return
	}
	if !slices.Contains(d.Roles, api.RoleAgent) {
		writeError(w, http.StatusBadRequest, api.ErrCodeBadRequest, "only devices that run jobs can be woken")
		return
	}
	if d.Wake == nil && (req.MAC == nil || *req.MAC == "") && req.Auto != nil && *req.Auto {
		writeError(w, http.StatusConflict, api.ErrCodeNotWakeable, wol.ErrNotWakeable.Error())
		return
	}
	if err := s.Store.SetWake(name, req); err != nil {
		s.storeError(w, err)
		return
	}
	_ = s.Store.Audit(id.Name, "wake-settings", name, describeWake(req))
	s.deviceChanged(name)
	s.Sched.Kick()
	if d, err = s.Store.Device(name); err != nil {
		s.storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

// Limits for the idle time before a woken device is shut down again, and for a pause of
// automatic waking.
const (
	maxWakePause = 31 * 24 * time.Hour
	minIdleOff   = 2 * time.Minute
	maxIdleOff   = 24 * time.Hour
)

func checkWake(req api.WakeSettings) error {
	if req.MAC != nil && *req.MAC != "" {
		if _, err := wol.ParseMAC(*req.MAC); err != nil {
			return err
		}
	}
	if req.Broadcast != nil && *req.Broadcast != "" {
		if err := wol.CheckBroadcast(*req.Broadcast); err != nil {
			return err
		}
	}
	if req.PauseFor != nil {
		if d := req.PauseFor.D(); d < 0 || d > maxWakePause {
			return fmt.Errorf("pause_for must be between 0 and %s", maxWakePause)
		}
	}
	if req.IdleOff != nil {
		if d := req.IdleOff.D(); d < minIdleOff || d > maxIdleOff {
			return fmt.Errorf("idle_off must be between %s and %s", minIdleOff, maxIdleOff)
		}
	}
	return nil
}

func describeWake(req api.WakeSettings) string {
	out := ""
	add := func(s string) {
		if out != "" {
			out += " "
		}
		out += s
	}
	if req.MAC != nil {
		if *req.MAC == "" {
			add("off")
		} else {
			add("mac=" + *req.MAC)
		}
	}
	if req.Broadcast != nil {
		add("broadcast=" + *req.Broadcast)
	}
	if req.Auto != nil {
		add(fmt.Sprintf("auto=%t", *req.Auto))
	}
	if req.PauseFor != nil {
		add("pause_for=" + req.PauseFor.D().String())
	}
	if req.IdleOff != nil {
		add("idle_off=" + req.IdleOff.D().String())
	}
	return out
}
