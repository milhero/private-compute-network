package runner

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/agent/runtime"
	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/registry"
)

func imageLease(id, image string) api.Lease {
	l := lease(id)
	l.Job.Spec.Toolbox, l.Job.Spec.Image, l.Toolbox = "", image, api.ToolboxRef{}
	return l
}

func runImage(t *testing.T, r *Runner, l api.Lease) (Result, string) {
	t.Helper()
	var logs bytes.Buffer
	res := r.Run(context.Background(), Job{Lease: l, Snapshot: archive(t, nil), Logs: &logs})
	return res, logs.String()
}

func TestJobInAPublicImage(t *testing.T) {
	r, fake := newRunner(t)
	res, logs := runImage(t, r, imageLease("j-img", "node:22"))
	if res.State != api.JobSucceeded || !strings.Contains(logs, "pulling node:22") {
		t.Fatalf("%+v %s", res, logs)
	}
	if !api.ValidImageDigest(res.ImageDigest) {
		t.Errorf("digest %q", res.ImageDigest)
	}
	s := fake.Runs[0]
	if s.Image != "node:22" || s.Entrypoint != "sh" || s.Command[len(s.Command)-1] != "pnpm test" {
		t.Errorf("run %+v", s)
	}
	if _, logs := runImage(t, r, imageLease("j-img2", "node:22")); strings.Contains(logs, "pulling") {
		t.Error("pulled again")
	}

	r.Registries = []string{"ghcr.io"}
	if res, _ := runImage(t, r, imageLease("j-img3", "node:22")); res.State != api.JobFailed || !strings.Contains(res.Error, "docker.io is not allowed") {
		t.Errorf("%+v", res)
	}
}

// pullCounter is an engine whose tags move on, or that has lost its connection.
type pullCounter struct {
	*runtime.Fake
	pulls   int
	version string // digit the digest is made of
	next    string // what the next pull brings
	offline bool
	removed []string
	asked   []string
	private map[string]bool // repositories that want a login
	built   map[string]bool // no registry knows them
}

func (p *pullCounter) PullImage(ctx context.Context, ref string) error {
	p.pulls++
	if p.offline {
		return errors.New("no route to host")
	}
	if p.next != "" {
		p.version, p.next = p.next, ""
	}
	return p.Fake.PullImage(ctx, ref)
}

func versionDigest(v string) string { return "sha256:" + strings.Repeat(v, 64) }

func (p *pullCounter) InspectImage(ctx context.Context, ref string) (runtime.Image, error) {
	if !p.Images[ref] {
		return runtime.Image{}, errors.New("no such image")
	}
	img := runtime.Image{ID: versionDigest(p.version)}
	if !p.built[ref] {
		img.Digests = []string{img.ID}
	}
	return img, nil
}

// PublicDigest is the registry, which knows the version the tag has now and the one pulled last.
func (p *pullCounter) PublicDigest(ctx context.Context, ref string) (string, error) {
	p.asked = append(p.asked, ref)
	if p.offline {
		return "", errors.New("no route to host")
	}
	if p.private[api.ImageRepository(ref)] {
		return "", registry.ErrNotPublic
	}
	if _, digest, ok := strings.Cut(ref, "@"); ok {
		if digest == versionDigest("f") {
			return "", registry.ErrNotPublic
		}
		return digest, nil
	}
	return versionDigest(cmp.Or(p.next, p.version)), nil
}

func (p *pullCounter) RemoveImage(ctx context.Context, ref string) error {
	p.removed = append(p.removed, ref)
	return p.Fake.RemoveImage(ctx, ref)
}

func trackedRunner(t *testing.T) (*Runner, *pullCounter) {
	r, fake := newRunner(t)
	p := &pullCounter{Fake: fake, version: "a"}
	r.RT, r.PublicDigest, r.ImageLog = p, p.PublicDigest, filepath.Join(t.TempDir(), "images.json")
	return r, p
}

func age(r *Runner, ref string, d time.Duration) {
	r.noteImages(func(m map[string]imageNote) {
		n := m[ref]
		n.Own, n.Used, n.Pulled = true, time.Now().Add(-d), time.Now().Add(-d)
		m[ref] = n
	})
}

func TestPulledImageIsRefreshed(t *testing.T) {
	r, p := trackedRunner(t)
	runImage(t, r, imageLease("j-1", "ghcr.io/x/node:22"))
	runImage(t, r, imageLease("j-2", "ghcr.io/x/node:22"))
	if p.pulls != 1 {
		t.Fatalf("%d pulls on the first day", p.pulls)
	}

	age(r, "ghcr.io/x/node:22", 25*time.Hour)
	runImage(t, r, imageLease("j-same", "ghcr.io/x/node:22"))
	if p.pulls != 1 {
		t.Fatalf("%d pulls of the same version", p.pulls)
	}

	age(r, "ghcr.io/x/node:22", 25*time.Hour)
	p.next = "b"
	res, _ := runImage(t, r, imageLease("j-3", "ghcr.io/x/node:22"))
	if p.pulls != 2 || res.ImageDigest != "sha256:"+strings.Repeat("b", 64) {
		t.Fatalf("%d pulls, %+v", p.pulls, res)
	}
	if want := "sha256:" + strings.Repeat("a", 64); !slices.Equal(p.removed, []string{want}) {
		t.Errorf("deleted %v, want the version before", p.removed)
	}

	// Without a connection the copy from yesterday does.
	age(r, "ghcr.io/x/node:22", 25*time.Hour)
	p.offline = true
	res, logs := runImage(t, r, imageLease("j-4", "ghcr.io/x/node:22"))
	if res.State != api.JobSucceeded || !strings.Contains(logs, "using the one from earlier") {
		t.Fatalf("%+v %s", res, logs)
	}
	n := len(p.asked)
	runImage(t, r, imageLease("j-5", "ghcr.io/x/node:22"))
	if len(p.asked) != n {
		t.Error("every job waits for the registry")
	}
}

func TestOnlyFetchedImagesAreTouched(t *testing.T) {
	r, p := trackedRunner(t)
	p.Images["mariadb:10.11"] = true // the user's own database runs from it
	l := imageLease("j-1", "node:22")
	l.Job.Spec.Services = map[string]api.Service{"db": {Image: "mariadb:10.11"}}
	if res, _ := runImage(t, r, l); res.State != api.JobSucceeded {
		t.Fatalf("%+v", res)
	}
	if m := r.imageNotes(); !m["node:22"].Own || m["mariadb:10.11"].Own {
		t.Fatalf("notes %+v", m)
	}
	if n := r.TrimImages(context.Background(), time.Hour); n != 0 {
		t.Fatalf("%d images deleted that were just used", n)
	}
	if n := r.TrimImages(context.Background(), 0); n != 1 || p.Images["node:22"] || !p.Images["mariadb:10.11"] {
		t.Fatalf("%d deleted, left %v", n, p.Images)
	}
}

func TestImageOfARunningJobStays(t *testing.T) {
	r, p := trackedRunner(t)
	p.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) {
		if n := r.TrimImages(ctx, 0); n != 0 {
			t.Errorf("%d images deleted under a running job", n)
		}
		return 0, nil
	}
	if res, _ := runImage(t, r, imageLease("j-1", "node:22")); res.State != api.JobSucceeded || !p.Images["node:22"] {
		t.Fatalf("%+v %v", res, p.Images)
	}
}

func TestPublishedToolboxAgesOut(t *testing.T) {
	r, p := trackedRunner(t)
	l := lease("j-1")
	r.Run(context.Background(), Job{Lease: l, Snapshot: archive(t, nil), Logs: io.Discard})
	if n := r.TrimImages(context.Background(), 0); n != 0 {
		t.Fatal("deleted a toolbox the hub does not have")
	}
	l.Toolbox.Blob = "abc"
	l.Job.ID = "j-2"
	r.Run(context.Background(), Job{Lease: l, Snapshot: archive(t, nil), Logs: io.Discard})
	if n := r.TrimImages(context.Background(), 0); n != 1 || p.Images["pcn-toolbox/base:1"] {
		t.Fatalf("%d deleted, left %v", n, p.Images)
	}
}

func TestReleasedToolboxWhenTheNetworkHasNone(t *testing.T) {
	r, p := trackedRunner(t)
	l := lease("j-1")
	l.Job.Spec.Toolbox, l.Toolbox = "node", api.ToolboxRef{Name: "node", Arch: "amd64"}
	res, logs := runImage(t, r, l)
	if res.State != api.JobSucceeded || !strings.Contains(logs, "pulling ghcr.io/milhero/pcn-toolbox-node:latest") || p.Runs[0].Entrypoint != "" || res.ImageDigest == "" {
		t.Fatalf("%+v %+v %s", res, p.Runs, logs)
	}
	// One built on the device wins.
	p.Images["pcn-toolbox/node:local"] = true
	l.Job.ID = "j-2"
	if runImage(t, r, l); p.Runs[1].Image != "pcn-toolbox/node:local" {
		t.Errorf("ran in %s", p.Runs[1].Image)
	}
	l.Job.ID, l.Job.Spec.Toolbox, l.Toolbox.Name = "j-3", "mine", "mine"
	if res, _ := runImage(t, r, l); !strings.Contains(res.Error, "toolbox mine is not published for amd64") || !res.NoToolbox {
		t.Errorf("%+v", res)
	}
	p.offline = true
	l.Job.ID, l.Job.Spec.Toolbox, l.Toolbox.Name = "j-4", "java", "java"
	if res, _ := runImage(t, r, l); !strings.Contains(res.Error, "no java toolbox") || !strings.Contains(res.Error, "no route to host") || !res.NoToolbox {
		t.Errorf("%+v", res)
	}
}

// A job could otherwise name the private image of another project on this machine and read what is in it.
func TestImagesOfTheMachineNeedTheirRegistry(t *testing.T) {
	r, p := trackedRunner(t)
	p.Images["shop-app:latest"], p.Images["ghcr.io/me/private:1"], p.Images["mariadb:11"] = true, true, true
	p.built = map[string]bool{"shop-app:latest": true}
	p.private = map[string]bool{"ghcr.io/me/private": true}
	for ref, want := range map[string]string{
		"shop-app:latest":              "was built on this device",
		"ghcr.io/me/private:1":         "not a public image",
		"ghcr.io/me/private:2":         "not a public image", // not here yet; the engine has a login for it
		"pcn-toolbox/node:2026.12.18":  "are for toolboxes",
		"nas.local/tools:1":            "local name",
		"docker.io/pcn-toolbox/node:1": "are for toolboxes",
	} {
		if res, _ := runImage(t, r, imageLease("j-1", ref)); res.State != api.JobFailed || !strings.Contains(res.Error, want) {
			t.Errorf("%s: %+v", ref, res)
		}
	}
	if len(p.Runs) != 0 || p.pulls != 0 {
		t.Fatalf("%d pulls, ran %+v", p.pulls, p.Runs)
	}

	p.asked = nil
	for _, id := range []string{"j-2", "j-3"} {
		if res, _ := runImage(t, r, imageLease(id, "mariadb:11")); res.State != api.JobSucceeded {
			t.Fatalf("%+v", res)
		}
	}
	if len(p.asked) != 1 || p.pulls != 0 {
		t.Errorf("asked %v, %d pulls; want one question and the tag left alone", p.asked, p.pulls)
	}
	if p.Runs[0].Image != "sha256:"+strings.Repeat("a", 64) {
		t.Errorf("ran %s, which a moving tag can change", p.Runs[0].Image)
	}
}

// Somebody on the machine can build or pull something else under a name pcn once fetched.
func TestReplacedImageIsNoLongerTrusted(t *testing.T) {
	r, p := trackedRunner(t)
	runImage(t, r, imageLease("j-1", "node:22"))
	for name, replace := range map[string]func(){
		"built":                 func() { p.built = map[string]bool{"node:22": true} },
		"pulled from elsewhere": func() { p.built, p.version = nil, "f" },
	} {
		replace()
		if res, _ := runImage(t, r, imageLease("j-2", "node:22")); res.State != api.JobFailed || len(p.Runs) != 1 {
			t.Errorf("%s: %+v", name, res)
		}
		if r.TrimImages(context.Background(), 0); !p.Images["node:22"] {
			t.Errorf("%s: deleted an image that is not pcn's", name)
		}
	}
}

// The heartbeat deletes images when the disk is almost full; a slow pull must not hold it up.
func TestTrimDoesNotWaitForAPull(t *testing.T) {
	r, _ := trackedRunner(t)
	age(r, "node:22", time.Hour)
	mu := r.imageMutex("node:22")
	mu.Lock()
	defer mu.Unlock()
	done := make(chan int)
	go func() { done <- r.TrimImages(context.Background(), 0) }()
	select {
	case n := <-done:
		if n != 0 {
			t.Errorf("deleted %d images under a pull", n)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("waits for the pull")
	}
}
