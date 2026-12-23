package api

import "testing"

func TestImageRegistry(t *testing.T) {
	for ref, want := range map[string]string{
		"mariadb:11.8":                         "docker.io",
		"library/mariadb":                      "docker.io",
		"ghcr.io/owner/img:1":                  "ghcr.io",
		"192.168.178.1:80/a":                   "192.168.178.1:80",
		"localhost/x":                          "localhost",
		"index.docker.io/library/redis":        "docker.io",
		"busybox:1.37@sha256:5b0da975d434fb44": "docker.io",
		"NAS/x":                                "nas",
	} {
		if got := ImageRegistry(ref); got != want {
			t.Errorf("%s: %s, want %s", ref, got, want)
		}
	}
	for _, bad := range []string{"192.168.178.1:80", "10.0.0.1", "localhost", "nas.local", "fritz.box", "evil.com:5000", "[::1]:5000", "nas"} {
		if CheckRegistryHost(bad) == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	if CheckRegistryHost("ghcr.io") != nil {
		t.Error("rejected ghcr.io")
	}
	if !RegistryAllowed("mariadb:11.8", DefaultRegistries) || RegistryAllowed("evil.example/x", DefaultRegistries) {
		t.Error("allow list")
	}
}

func TestImageRepository(t *testing.T) {
	for ref, want := range map[string]string{
		"node":                         "docker.io/library/node",
		"node:22@sha256:5b0da975d434":  "docker.io/library/node",
		"docker.io/node:22":            "docker.io/library/node",
		"index.docker.io/library/node": "docker.io/library/node",
		"owner/img:1":                  "docker.io/owner/img",
		"ghcr.io/owner/img:1":          "ghcr.io/owner/img",
		"sha256:0123":                  "docker.io/library/sha256",
	} {
		if got := ImageRepository(ref); got != want {
			t.Errorf("%s: %s, want %s", ref, got, want)
		}
	}
}

// A pulled image with a toolbox's name would serve the jobs of other projects from then on.
func TestImageMayNotPassForAToolbox(t *testing.T) {
	for _, ref := range []string{"pcn-toolbox/node:2026.12.18", "docker.io/pcn-toolbox/node:1", "index.docker.io/pcn-toolbox/node"} {
		if CheckImage(ref) == nil {
			t.Errorf("accepted %s", ref)
		}
	}
	if err := CheckImage("ghcr.io/milhero/pcn-toolbox-node:latest"); err != nil {
		t.Error(err)
	}
}

func TestServiceImageFromHomeNetworkRejected(t *testing.T) {
	_, err := ParseProjectFile([]byte("project: p\njobs:\n  t:\n    run: \"true\"\n    services:\n      db:\n        image: 192.168.178.1:80/x\n"))
	if err == nil {
		t.Fatal("accepted a service image on a private address")
	}
}
