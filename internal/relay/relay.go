// Package relay passes requests of a program on this machine on to the hub, with the certificate this
// device has. The agent does so for the desktop apps, pcn ui for its pages.
package relay

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
)

// routes are the requests that are passed on: what a window shows and what its buttons do. The hub
// decides on each whether this device may.
var routes = []string{
	"GET /v1/devices",
	"GET /v1/devices/{name}/measurements",
	"GET /v1/jobs",
	"GET /v1/jobs/{id}",
	"GET /v1/jobs/{id}/logs",
	"GET /v1/events",
	"GET /v1/stats",
	"GET /v1/load",
	"POST /v1/devices/{name}/pause",
	"PUT /v1/devices/{name}/extension",
	"DELETE /v1/devices/{name}/extension",
	"POST /v1/devices/{name}/wake",
	"PUT /v1/devices/{name}/wake",
	"PUT /v1/devices/{name}/appearance",
	"POST /v1/jobs/{id}/cancel",
	"PUT /v1/jobs/{id}/placement",
	"POST /v1/invitations",
	"GET /v1/invitations",
	"GET /v1/invitations/{id}",
	"POST /v1/invitations/{id}/confirm",
	"DELETE /v1/invitations/{id}",
	"DELETE /v1/devices/{name}",
}

// Add makes mux pass the requests on to hub.
func Add(mux *http.ServeMux, hub *client.Client) {
	for _, route := range routes {
		mux.HandleFunc(route, func(w http.ResponseWriter, r *http.Request) { forward(hub, w, r) })
	}
}

// Error answers the way the hub does.
func Error(w http.ResponseWriter, status int, code, msg string) {
	answer(w, status, api.APIError{Code: code, Message: msg})
}

func answer(w http.ResponseWriter, status int, e api.APIError) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(e)
}

// FromHere reports whether a request names this machine as its host. A web page that points its own
// name at 127.0.0.1 does not, and gets nothing.
func FromHere(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
	}
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

// maxBody bounds what is passed on; the routes take small JSON.
const maxBody = 64 << 10

// forward passes a request on and streams the answer back.
func forward(hub *client.Client, w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	// The route patterns matched the decoded path; an encoded slash, dot segment or question mark
	// could make the hub see a different route than the one that was allowed.
	if r.URL.RawPath != "" || strings.Contains(path, "..") || strings.ContainsAny(path, "?#%") {
		Error(w, http.StatusBadRequest, api.ErrCodeBadRequest, "invalid path")
		return
	}
	if r.URL.RawQuery != "" {
		path += "?" + r.URL.RawQuery
	}
	var body io.Reader
	if r.Method == http.MethodPost || r.Method == http.MethodPut {
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
		if err != nil {
			Error(w, http.StatusRequestEntityTooLarge, api.ErrCodeBadRequest, "request body larger than 64 KiB")
			return
		}
		body = bytes.NewReader(b)
	}
	resp, err := hub.Do(r.Context(), r.Method, path, body)
	if err != nil {
		var he *client.Error
		if errors.As(err, &he) {
			answer(w, he.Status, he.APIError)
			return
		}
		Error(w, http.StatusBadGateway, api.ErrCodeHubUnreachable, "hub unreachable")
		return
	}
	defer resp.Body.Close()
	for _, h := range []string{"Content-Type", "Cache-Control"} {
		if v := resp.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	rc := http.NewResponseController(w)
	buf := make([]byte, 32<<10)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return
			}
			_ = rc.Flush()
		}
		if err != nil {
			return
		}
	}
}
