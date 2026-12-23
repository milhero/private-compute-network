package join

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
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
	r := api.JoinRequest{ID: "i", Name: "air", System: "macOS", CSRPEM: "csr", Commitment: "c", Nonce: "n"}
	seen := map[string]string{}
	add := func(what, p string) {
		if other, ok := seen[p]; ok {
			t.Errorf("%s and %s give the same proof", what, other)
		}
		seen[p] = what
	}
	add("device", DeviceProof(key, "ca", r))
	add("hub", HubProof(key, "ca", r, "h"))
	add("another hub nonce", HubProof(key, "ca", r, "g"))
	add("another ca", DeviceProof(key, "cb", r))
	add("another key", DeviceProof(New().Key(), "ca", r))
	for what, change := range map[string]func(*api.JoinRequest){
		"id": func(r *api.JoinRequest) { r.ID = "j" }, "name": func(r *api.JoinRequest) { r.Name = "airm"; r.System = "acOS" },
		"system": func(r *api.JoinRequest) { r.System = "Linux" }, "agent": func(r *api.JoinRequest) { r.Agent = true },
		"csr": func(r *api.JoinRequest) { r.CSRPEM = "other" }, "commitment": func(r *api.JoinRequest) { r.Commitment = "d" },
		"nonce": func(r *api.JoinRequest) { r.Nonce = "m" },
	} {
		o := r
		change(&o)
		add(what, DeviceProof(key, "ca", o))
	}
}

// The Home Assistant integration has the same steps in Python; its tests read the same file.
func TestSameValuesAsInPython(t *testing.T) {
	b, err := os.ReadFile("testdata/join.json")
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]string
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	c, err := Parse(v["code"])
	if err != nil {
		t.Fatal(err)
	}
	r := api.JoinRequest{ID: c.ID(), Name: v["name"], System: v["system"], CSRPEM: v["csr_pem"], Commitment: Commitment(v["nonce"])}
	first := DeviceProof(c.Key(), v["ca"], r)
	r.Nonce = v["nonce"]
	for what, got := range map[string]string{
		"id": c.ID(), "key": hex.EncodeToString(c.Key()), "commitment": r.Commitment, "first_proof": first,
		"device_proof": DeviceProof(c.Key(), v["ca"], r), "hub_proof": HubProof(c.Key(), v["ca"], r, v["hub_nonce"]),
		"number": Number(c.Key(), v["ca"], r, v["hub_nonce"]),
	} {
		if got != v[what] {
			t.Errorf("%s is %s, the file has %s", what, got, v[what])
		}
	}
}

func TestNumberBelongsToBothSides(t *testing.T) {
	key := New().Key()
	r := api.JoinRequest{CSRPEM: "csr", Nonce: "n"}
	csr, nonce := r, r
	csr.CSRPEM, nonce.Nonce = "other", "m"
	n := Number(key, "ca", r, "h")
	if len(n) != 6 || n != Number(key, "ca", r, "h") {
		t.Fatal(n)
	}
	// One of these may be the same by chance, not two.
	same := 0
	for _, other := range []string{Number(key, "cb", r, "h"), Number(key, "ca", csr, "h"), Number(key, "ca", nonce, "h"), Number(key, "ca", r, "g")} {
		if other == n {
			same++
		}
	}
	if same > 1 {
		t.Errorf("%d of 4 changes leave the number as it is", same)
	}
	a := NewNonce()
	if a == NewNonce() || !ValidNonce(a) || Commitment(a) != Commitment(a) {
		t.Error("nonces")
	}
	// Every other nonce has another commitment, also one that is only padded.
	for _, b := range []string{NewNonce(), a + "\x00", a + "\x00\x00", strings.ToUpper(a), ""} {
		if Commitment(a) == Commitment(b) {
			t.Errorf("%q has the commitment of %q", b, a)
		}
	}
	for _, b := range []string{"", a + "\x00", a + "00", strings.ToUpper("a" + a[1:]), a[1:]} {
		if ValidNonce(b) {
			t.Errorf("%q accepted", b)
		}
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
