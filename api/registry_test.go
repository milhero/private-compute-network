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
	} {
		if got := ImageRegistry(ref); got != want {
			t.Errorf("%s: %s, want %s", ref, got, want)
		}
	}
	for _, bad := range []string{"192.168.178.1:80", "10.0.0.1", "localhost", "nas.local", "fritz.box", "evil.com:5000", "[::1]:5000"} {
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

func TestServiceImageFromHomeNetworkRejected(t *testing.T) {
	_, err := ParseProjectFile([]byte("project: p\njobs:\n  t:\n    run: \"true\"\n    services:\n      db:\n        image: 192.168.178.1:80/x\n"))
	if err == nil {
		t.Fatal("accepted a service image on a private address")
	}
}
