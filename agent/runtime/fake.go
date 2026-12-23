package runtime

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"strings"
	"sync"
	"time"

	"github.com/milhero/private-compute-network/api"
)

// Fake is an in-memory runtime for tests. RunFunc decides what the main container does.
type Fake struct {
	mu       sync.Mutex
	Images   map[string]bool
	Objects  map[string][]string // job ID -> object names still present
	Networks []Network
	Runs     []RunSpec
	Services []ServiceSpec
	// RunFunc simulates the main container. Default: print "ok" and exit 0.
	RunFunc func(ctx context.Context, s RunSpec, out io.Writer) (int, error)
	// ExecFunc simulates readiness checks. Default: success.
	ExecFunc func(id string, cmd []string) int
	// Throttled maps job IDs to their CPU limit while throttled.
	Throttled map[string]float64
	// Usages is what Usage reports.
	Usages map[string]api.JobUsage
	next   int
}

// Usage implements Meter.
func (f *Fake) Usage(ctx context.Context) (map[string]api.JobUsage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return maps.Clone(f.Usages), nil
}

// Throttle implements Throttler.
func (f *Fake) Throttle(ctx context.Context, jobID string, cpus float64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Throttled == nil {
		f.Throttled = map[string]float64{}
	}
	if cpus > 0 {
		f.Throttled[jobID] = cpus
	} else {
		delete(f.Throttled, jobID)
	}
	return nil
}

// ThrottledCPUs returns a job's CPU limit while throttled, 0 otherwise.
func (f *Fake) ThrottledCPUs(jobID string) float64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Throttled[jobID]
}

// NewFake creates an empty fake runtime.
func NewFake() *Fake {
	return &Fake{Images: map[string]bool{}, Objects: map[string][]string{}}
}

func (f *Fake) Name() string                    { return "fake" }
func (f *Fake) Ready(ctx context.Context) error { return nil }

func (f *Fake) HasImage(ctx context.Context, ref string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Images[ref]
}

func (f *Fake) PullImage(ctx context.Context, ref string) error {
	f.mu.Lock()
	f.Images[ref] = true
	f.mu.Unlock()
	return nil
}

// InspectImage makes the digest from the name, so an image has the same one on every fake device.
func (f *Fake) InspectImage(ctx context.Context, ref string) (Image, error) {
	return Image{ID: ref, Digests: []string{FakeDigest(ref)}}, nil
}

// FakeDigest is the digest a Fake gives an image.
func FakeDigest(ref string) string { return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(ref))) }

// PublicDigest is a registry that knows every image of a Fake.
func (f *Fake) PublicDigest(ctx context.Context, ref string) (string, error) {
	if _, digest, ok := strings.Cut(ref, "@"); ok {
		return digest, nil
	}
	return FakeDigest(ref), nil
}

// LoadImage adds every name in the archive's manifest.json, as docker load does.
func (f *Fake) LoadImage(ctx context.Context, r io.Reader) error {
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Name != "manifest.json" {
			continue
		}
		var m []struct{ RepoTags []string }
		if err := json.NewDecoder(tr).Decode(&m); err != nil {
			return err
		}
		f.mu.Lock()
		for _, e := range m {
			for _, n := range e.RepoTags {
				f.Images[n] = true
			}
		}
		f.mu.Unlock()
	}
}

// ImageArchive builds a minimal docker save archive that names the given images.
func ImageArchive(names ...string) []byte {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	m, _ := json.Marshal([]map[string]any{{"Config": "config.json", "RepoTags": names, "Layers": []string{}}})
	tw.WriteHeader(&tar.Header{Name: "manifest.json", Mode: 0o644, Size: int64(len(m))})
	tw.Write(m)
	tw.Close()
	return buf.Bytes()
}

func (f *Fake) CreateNetwork(ctx context.Context, job JobRef, internal bool) (Network, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.next++
	n := Network{Name: "pcn-" + job.ID, Subnet: fmt.Sprintf("10.213.%d.0/24", f.next)}
	f.Networks = append(f.Networks, n)
	f.Objects[job.ID] = append(f.Objects[job.ID], n.Name)
	return n, nil
}

func (f *Fake) StartService(ctx context.Context, s ServiceSpec) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Services = append(f.Services, s)
	id := s.container()
	f.Objects[s.JobID] = append(f.Objects[s.JobID], id)
	return id, nil
}

func (f *Fake) Exec(ctx context.Context, id string, cmd []string) (int, error) {
	if f.ExecFunc != nil {
		return f.ExecFunc(id, cmd), nil
	}
	return 0, nil
}

func (f *Fake) Run(ctx context.Context, s RunSpec, out io.Writer) (int, error) {
	f.mu.Lock()
	f.Runs = append(f.Runs, s)
	f.Objects[s.JobID] = append(f.Objects[s.JobID], s.container())
	fn := f.RunFunc
	f.mu.Unlock()
	if fn == nil {
		fmt.Fprintln(out, "ok")
		return 0, nil
	}
	return fn(ctx, s, out)
}

func (f *Fake) RemoveJob(ctx context.Context, jobID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.Objects, jobID)
	return nil
}

func (f *Fake) Sweep(ctx context.Context) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for id, objs := range f.Objects {
		n += len(objs)
		delete(f.Objects, id)
	}
	return n, nil
}

func (f *Fake) ToolboxImages(ctx context.Context) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for ref := range f.Images {
		out = append(out, ref)
	}
	return out, nil
}

func (f *Fake) RemoveImage(ctx context.Context, ref string) error {
	f.mu.Lock()
	delete(f.Images, ref)
	f.mu.Unlock()
	return nil
}

// Leftovers returns how many objects are still present.
func (f *Fake) Leftovers() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, objs := range f.Objects {
		n += len(objs)
	}
	return n
}

// SleepRun is a RunFunc that waits for d or until the context ends.
func SleepRun(d time.Duration, code int) func(ctx context.Context, s RunSpec, out io.Writer) (int, error) {
	return func(ctx context.Context, s RunSpec, out io.Writer) (int, error) {
		select {
		case <-time.After(d):
			return code, nil
		case <-ctx.Done():
			return -1, ctx.Err()
		}
	}
}
