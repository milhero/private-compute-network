package api

import (
	"fmt"
	"net/netip"
	"strings"
)

// DefaultRegistries are the public registries service images may come from unless an agent's
// configuration names others. The engine pulls outside the job firewall, so an image name that
// points at a host on the home network would let a job probe it.
var DefaultRegistries = []string{"docker.io", "ghcr.io", "quay.io", "mcr.microsoft.com", "public.ecr.aws", "registry.gitlab.com"}

// ImageRegistry returns the registry host of an image reference, following the engine's rule:
// the first path part names a host only if it contains a dot or a colon or is localhost.
func ImageRegistry(ref string) string {
	first, _, found := strings.Cut(ref, "/")
	if !found || (!strings.ContainsAny(first, ".:") && first != "localhost") {
		return "docker.io"
	}
	switch first {
	case "index.docker.io", "registry-1.docker.io":
		return "docker.io"
	}
	return strings.ToLower(first)
}

// CheckRegistryHost rejects registry hosts that can only be on a private network.
func CheckRegistryHost(host string) error {
	if strings.Contains(host, ":") {
		return fmt.Errorf("registry %s: ports and IP addresses are not allowed", host)
	}
	if _, err := netip.ParseAddr(host); err == nil || host == "localhost" {
		return fmt.Errorf("registry %s: ports and IP addresses are not allowed", host)
	}
	for _, suffix := range []string{".local", ".lan", ".home", ".internal", ".box", ".arpa", ".localhost", ".home.arpa"} {
		if strings.HasSuffix(host, suffix) {
			return fmt.Errorf("registry %s is a local name", host)
		}
	}
	return nil
}

// RegistryAllowed reports whether ref may be pulled from one of the allowed registries.
func RegistryAllowed(ref string, allowed []string) bool {
	host := ImageRegistry(ref)
	for _, a := range allowed {
		if strings.EqualFold(a, host) {
			return true
		}
	}
	return false
}
