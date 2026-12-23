package ui

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/milhero/private-compute-network/internal/client"
)

// Somebody else who reads the key gets nothing for it, and does not use it up either.
func TestAnotherUserCannotUseTheKey(t *testing.T) {
	s := New(&client.Client{}, Info{}, nil)
	other := true
	s.other = func(client, server netip.AddrPort) bool {
		if !client.Addr().IsLoopback() || !server.Addr().IsLoopback() || client == server {
			t.Errorf("%s to %s", client, server)
		}
		return other
	}
	ts := httptest.NewServer(s)
	defer ts.Close()
	_, key, _ := strings.Cut(s.Address(strings.TrimPrefix(ts.URL, "http://")), "#")
	ask := func() int {
		resp, err := http.Post(ts.URL+"/session", "application/json", strings.NewReader(`{"key":"`+key+`"}`))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := ask(); code != http.StatusForbidden {
		t.Fatal(code)
	}
	other = false
	if code := ask(); code != http.StatusOK {
		t.Fatal(code)
	}
}
