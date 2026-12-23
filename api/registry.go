package api

import (
	"fmt"
	"net/netip"
	"regexp"
	"strings"
)

var imageDigest = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// ValidImageDigest reports whether s looks like sha256:<64 hex digits>.
func ValidImageDigest(s string) bool { return imageDigest.MatchString(s) }

// CheckImage refuses an image reference that is malformed, names a private registry or could be taken
// for a toolbox of the network.
func CheckImage(ref string) error {
	if !imagePattern.MatchString(ref) {
		return fmt.Errorf("invalid image %q", ref)
	}
	if err := CheckRegistryHost(ImageRegistry(ref)); err != nil {
		return err
	}
	if strings.HasPrefix(ImageRepository(ref), "docker.io/pcn-toolbox/") {
		return fmt.Errorf("image %s: names below pcn-toolbox/ are for toolboxes, use toolbox: instead", ref)
	}
	return nil
}

// ImageRepository is the full name of an image without tag and digest: docker.io/library/node for
// node:22.
func ImageRepository(ref string) string {
	ref, _, _ = strings.Cut(ref, "@")
	if i := strings.LastIndex(ref, ":"); i > strings.LastIndex(ref, "/") {
		ref = ref[:i]
	}
	host := ImageRegistry(ref)
	if first, rest, ok := strings.Cut(ref, "/"); ok && namesHost(first) {
		ref = rest
	}
	if host == "docker.io" && !strings.Contains(ref, "/") {
		ref = "library/" + ref
	}
	return host + "/" + ref
}

// namesHost is the engine's rule for the first part of a reference: it names a host if it contains a
// dot, a colon or a capital letter, or is localhost.
func namesHost(first string) bool {
	return strings.ContainsAny(first, ".:") || first == "localhost" || first != strings.ToLower(first)
}

// PublicToolbox is the released image of a toolbox from images/. Devices take it when neither they nor
// their hub have one of their own, so a new network needs no images to start with.
func PublicToolbox(name string) (ref string, ok bool) {
	switch name {
	case "base", "node", "python", "java", "browser", "video":
		return "ghcr.io/milhero/pcn-toolbox-" + name + ":latest", true
	}
	return "", false
}

// DefaultRegistries are the public registries that images of jobs and services may come from unless an agent's
// configuration names others. The engine pulls outside the job firewall, so an image name that
// points at a host on the home network would let a job probe it.
var DefaultRegistries = []string{"docker.io", "ghcr.io", "quay.io", "mcr.microsoft.com", "public.ecr.aws", "registry.gitlab.com"}

// ImageRegistry returns the registry host of an image reference.
func ImageRegistry(ref string) string {
	first, _, found := strings.Cut(ref, "/")
	if !found || !namesHost(first) {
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
	if !strings.Contains(host, ".") {
		return fmt.Errorf("registry %s is a local name", host)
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
