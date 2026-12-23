package join

import (
	"testing"

	"github.com/milhero/private-compute-network/api"
)

func TestCodeAsTyped(t *testing.T) {
	c := New()
	if len(c.String()) != 19 || c == New() {
		t.Fatal(c)
	}
	want := Code("ABCDOIB234567XYZ")
	for _, s := range []string{want.String(), "abcd-oib2-3456-7xyz", " ABCD 0182 3456 7XYZ\n"} {
		if got, err := Parse(s); err != nil || got != want {
			t.Errorf("%q: %v %v", s, got, err)
		}
	}
	for _, s := range []string{"", "ABCD", "ABCD-OIB2-3456-7XY9", "ABCD-OIB2-3456-7XYZA", "ABCD-OIB2-3456-7XYZ-ABCD-ABCD"} {
		if got, err := Parse(s); err == nil {
			t.Errorf("%q accepted as %v", s, got)
		}
	}
}

func TestProofCoversEverything(t *testing.T) {
	key := New().Key()
	r := api.JoinRequest{ID: "i", Name: "air", System: "macOS", CSRPEM: "csr"}
	seen := map[string]string{}
	add := func(what, p string) {
		if other, ok := seen[p]; ok {
			t.Errorf("%s and %s give the same proof", what, other)
		}
		seen[p] = what
	}
	add("device", DeviceProof(key, "ca", r))
	add("hub", HubProof(key, "ca", r))
	add("another ca", DeviceProof(key, "cb", r))
	add("another key", DeviceProof(New().Key(), "ca", r))
	for what, change := range map[string]func(*api.JoinRequest){
		"id": func(r *api.JoinRequest) { r.ID = "j" }, "name": func(r *api.JoinRequest) { r.Name = "airm"; r.System = "acOS" },
		"system": func(r *api.JoinRequest) { r.System = "Linux" }, "agent": func(r *api.JoinRequest) { r.Agent = true },
		"csr": func(r *api.JoinRequest) { r.CSRPEM = "other" },
	} {
		o := r
		change(&o)
		add(what, DeviceProof(key, "ca", o))
	}
	if n := Number(key, "ca", "csr"); len(n) != 6 || n == Number(key, "ca", "other") && n == Number(key, "cb", "csr") {
		t.Error(n)
	}
}

func TestDeviceName(t *testing.T) {
	for in, want := range map[string]string{
		"Annas-MacBook-Air.local": "annas-macbook-air", "DESKTOP-4F2": "desktop-4f2", "Büro PC!": "b-ro-pc", "--": "", "": "",
		"a-very-long-name-that-does-not-fit-anywhere": "a-very-long-name-that-does-not",
	} {
		if got := DeviceName(in); got != want || got != "" && !api.ValidDeviceName(got) {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
