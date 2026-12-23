package runtime

import (
	"context"
	"io"
	"slices"
	"strings"
	"testing"
)

func TestDockerInspectImage(t *testing.T) {
	answer := "sha256:id\nother@sha256:aaa\nghcr.io/x/node@sha256:bbb\nnode@sha256:ccc\nnode@sha256:ddd\n"
	d := &Docker{CLI: func(ctx context.Context, stdin io.Reader, stdout io.Writer, args ...string) error {
		io.WriteString(stdout, answer)
		return nil
	}}
	for ref, want := range map[string][]string{
		"node:22":           {"sha256:ccc", "sha256:ddd"},
		"ghcr.io/x/node:22": {"sha256:bbb"},
		"0123456789ab":      nil, // the ID of an image, which is no name in a registry
	} {
		if got, err := d.InspectImage(context.Background(), ref); err != nil || got.ID != "sha256:id" || !slices.Equal(got.Digests, want) {
			t.Errorf("%s: %+v %v", ref, got, err)
		}
	}
}

func TestAppleImageDigests(t *testing.T) {
	for name, c := range map[string]struct {
		answer string
		want   []string
	}{
		"index":         {`[{"index":{"digest":"sha256:aaa","size":1},"name":"docker.io/library/node:22","variants":[{"digest":"sha256:bbb"},{"digest":"sha256:ccc"}]}]`, []string{"sha256:aaa"}},
		"configuration": {`[{"configuration":{"descriptor":{"digest":"sha256:aaa"},"name":"docker.io/library/node:22"},"id":"x"}]`, []string{"sha256:aaa"}},
		"one platform":  {`[{"configuration":{"descriptor":{"digest":"sha256:aaa"}},"variants":[{"digest":"sha256:bbb"}]}]`, []string{"sha256:aaa", "sha256:bbb"}},
	} {
		if got, err := appleDigests(c.answer); err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
	if _, err := appleDigests(`[{"name":"x"}]`); err == nil {
		t.Error("an answer without a digest passed")
	}
}

func TestEntrypointIsReplaced(t *testing.T) {
	s := RunSpec{JobID: "j-1", Image: "node:22", Entrypoint: "sh", Command: []string{"-c", "true"}, Network: "pcn-j-1"}
	for name, args := range map[string][]string{"docker": RunArgs(s), "apple": AppleRunArgs(s)} {
		i := slices.Index(args, "--entrypoint")
		if i < 0 || strings.Join(args[i:], " ") != "--entrypoint sh node:22 -c true" {
			t.Errorf("%s: %v", name, args)
		}
	}
	s.Entrypoint = ""
	if slices.Contains(RunArgs(s), "--entrypoint") {
		t.Error("a toolbox keeps its own entrypoint")
	}
}
