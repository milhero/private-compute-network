package server

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/store"
	"github.com/milhero/private-compute-network/internal/attest"
	"github.com/milhero/private-compute-network/internal/registry"
	"github.com/milhero/private-compute-network/internal/snapshot"
)

// treeOf works out what the files of a snapshot are. What the submitter says about them is not enough
// here: a wrong word would give others the result of other files. One snapshot is read at a time, as
// each takes some memory.
func (s *Server) treeOf(blob string) (string, error) {
	c := &s.trees
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.blob == blob {
		return c.tree, nil
	}
	f, err := s.Blobs.Open(blob)
	if err != nil {
		return "", err
	}
	defer f.Close()
	tree, err := snapshot.Tree(f, snapshot.DefaultMaxBytes)
	if err != nil {
		return "", err
	}
	c.blob, c.tree = blob, tree
	return tree, nil
}

// treeCache keeps the last answer: the parts of a split job share one snapshot.
type treeCache struct {
	mu         sync.Mutex
	blob, tree string
}

// reuse answers a submit with the result of an earlier run, if there is one that says exactly what a
// new run would. In doubt there is none and the job runs.
func (s *Server) reuse(ctx context.Context, req api.SubmitRequest, by Identity) (api.Job, bool) {
	rows, err := s.Store.Passed(req.Tree, req.Spec.Key(), 10)
	if err != nil || len(rows) == 0 {
		return api.Job{}, false
	}
	// The device the job would go to now decides which architecture counts.
	est, err := s.Sched.Estimate(api.EstimateRequest{Spec: req.Spec})
	if err != nil || est.Best == "" {
		return api.Job{}, false
	}
	dev, err := s.Store.Device(est.Best)
	if err != nil || dev.Arch == "" {
		return api.Job{}, false
	}
	for _, row := range rows {
		// A result with its files goes only to those who may see the job it comes from in full.
		if !by.owns(row.Job) {
			continue
		}
		st, ok := s.reusable(ctx, req, row, dev.Arch)
		if !ok {
			continue
		}
		id := store.NewJobID()
		st.Job, st.Reused, st.Commit, st.Dirty = id, row.ID, req.Commit, req.Dirty
		sg, err := s.currentSigner()
		if err != nil {
			return api.Job{}, false
		}
		ran := st.Signed
		st.Signed = attest.Now()
		a, err := sg.Sign(st)
		if err != nil {
			return api.Job{}, false
		}
		b, err := json.Marshal(a)
		if err != nil {
			return api.Job{}, false
		}
		j, err := s.Store.CreateReused(req, by.Name, store.Reuse{ID: id, From: row.ID, Result: st.Result, Attestation: b,
			Log: fmt.Sprintf("[pcn] nothing ran: this is the result of %s, which passed on %s (%s) at %s with the same files, job and images\n",
				row.ID, st.Device, st.Arch, ran.UTC().Format("2006-01-02 15:04 UTC"))})
		if err != nil {
			s.Log.Warn("reuse result", "job", row.ID, "err", err)
			return api.Job{}, false
		}
		return j, true
	}
	return api.Job{}, false
}

// reusable checks one earlier run. Everything it goes by stands in the statement the hub signed then.
func (s *Server) reusable(ctx context.Context, req api.SubmitRequest, row store.JobRow, arch string) (api.Statement, bool) {
	b, err := s.Store.Attestation(row.ID)
	if err != nil {
		return api.Statement{}, false
	}
	var a api.Attestation
	if json.Unmarshal(b, &a) != nil {
		return api.Statement{}, false
	}
	st, err := attest.Verify(a, s.CA.CertPEM)
	age := s.Store.Now().Sub(st.Signed)
	outputs := len(req.Spec.Outputs.Artifacts)+len(req.Spec.Outputs.Reports) > 0
	switch {
	case err != nil, st.Job != row.ID, st.Reused != "", st.State != api.JobSucceeded:
	case st.Tree == "" || st.Tree != req.Tree, st.Spec == "" || st.Spec != req.Spec.Key(), st.Arch != arch:
	case age < -time.Minute || age > req.Spec.Reuse.D():
	case outputs && (st.Result == "" || !s.Blobs.Has(st.Result)):
	case !s.sameImages(ctx, req.Spec, st):
	default:
		return st, true
	}
	return api.Statement{}, false
}

// sameImages reports whether a run now would get the images that the earlier one had.
func (s *Server) sameImages(ctx context.Context, spec api.JobSpec, st api.Statement) bool {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	own := spec.Image
	if own == "" {
		tb, err := s.Store.CurrentToolbox(spec.Toolbox, st.Arch)
		if err == nil {
			if tb.Blob == "" || st.Images[""] != tb.Blob {
				return false
			}
		} else {
			// The device had a released toolbox, or one of its own that nobody else can compare.
			var ok bool
			if own, ok = api.PublicToolbox(spec.Toolbox); !ok {
				return false
			}
		}
	}
	want := map[string]string{}
	if own != "" {
		want[""] = own
	}
	for name, svc := range spec.Services {
		want[name] = svc.Image
	}
	for name, ref := range want {
		had := st.Images[name]
		if !api.ValidImageDigest(had) || !api.RegistryAllowed(ref, api.DefaultRegistries) {
			return false
		}
		if now, err := s.imageDigest(ctx, ref); err != nil || now != had {
			return false
		}
	}
	return true
}

// digestCache keeps the answers of registries for a moment, so that the parts of a split job do not
// all ask the same.
type digestCache struct {
	mu      sync.Mutex
	answers map[string]digestAnswer
}

type digestAnswer struct {
	digest string
	at     time.Time
}

const digestKeep = 5 * time.Minute

func (s *Server) imageDigest(ctx context.Context, ref string) (string, error) {
	c := &s.digests
	c.mu.Lock()
	defer c.mu.Unlock()
	if a, ok := c.answers[ref]; ok && time.Since(a.at) < digestKeep {
		return a.digest, nil
	}
	ask := s.PublicDigest
	if ask == nil {
		ask = new(registry.Client).Digest
	}
	d, err := ask(ctx, ref)
	if err != nil {
		return "", err
	}
	if c.answers == nil || len(c.answers) > 1000 {
		c.answers = map[string]digestAnswer{}
	}
	c.answers[ref] = digestAnswer{d, time.Now()}
	return d, nil
}

// passed is an earlier run with the same files and the same job that the caller may know about.
func (s *Server) passed(id Identity, req api.SubmitRequest) *api.PassedRun {
	rows, err := s.Store.Passed(req.Tree, req.Spec.Key(), 1)
	if err != nil || len(rows) == 0 || !id.canSee(rows[0].Job) {
		return nil
	}
	return &api.PassedRun{Job: rows[0].ID, Device: rows[0].Device, Finished: rows[0].Finished}
}
