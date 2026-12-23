package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/store"
	"github.com/milhero/private-compute-network/internal/attest"
	"github.com/milhero/private-compute-network/internal/pki"
	"github.com/milhero/private-compute-network/internal/snapshot"
)

// signerValidity is how long one signing key is used. The key lives only in memory; after a
// restart or when it nears its end the CA issues a new one, and older signatures stay valid
// because they are checked at the time they were made.
const signerValidity = 365 * 24 * time.Hour

type signerCache struct {
	mu       sync.Mutex
	signer   *attest.Signer
	notAfter time.Time
}

func (s *Server) currentSigner() (*attest.Signer, error) {
	s.signers.mu.Lock()
	defer s.signers.mu.Unlock()
	if s.signers.signer != nil && time.Until(s.signers.notAfter) > pki.RenewBefore {
		return s.signers.signer, nil
	}
	certPEM, keyPEM, err := s.CA.IssueSigner(signerValidity)
	if err != nil {
		return nil, err
	}
	sg, err := attest.NewSigner(certPEM, keyPEM)
	if err != nil {
		return nil, err
	}
	cert, err := pki.ParseCert(certPEM)
	if err != nil {
		return nil, err
	}
	s.signers.signer, s.signers.notAfter = sg, cert.NotAfter
	return sg, nil
}

// signResult lists the files of a result and signs them with what the hub knows about the job.
// Nothing in it comes from the agent except the archive itself, the outcome it reports and the digest
// of a public image.
func (s *Server) signResult(j store.JobRow, device string, rep api.FinishReport) ([]byte, error) {
	files := []api.AttestedFile{}
	if rep.ResultBlob != "" {
		f, err := s.Blobs.Open(rep.ResultBlob)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		if files, err = attest.Files(f, snapshot.DefaultMaxBytes); err != nil {
			return nil, fmt.Errorf("read result: %w", err)
		}
	}
	version, toolbox, err := s.Store.LeaseToolbox(j.ID)
	if err != nil {
		return nil, err
	}
	// The hub handed out no version: a public image or a released toolbox.
	if version == api.LocalVersion && api.ValidImageDigest(rep.ImageDigest) {
		version = rep.ImageDigest
	}
	sg, err := s.currentSigner()
	if err != nil {
		return nil, err
	}
	st := api.Statement{
		Job: j.ID, Project: j.Spec.Project, Name: j.Spec.Name, Shard: j.Spec.Shard, Shards: j.Spec.Shards,
		Commit: j.Commit, Dirty: j.Dirty, Device: device,
		Toolbox: j.Spec.Toolbox, Image: j.Spec.Image, ToolboxVersion: version,
		State: rep.State, ExitCode: rep.ExitCode,
		Result: rep.ResultBlob, Artifacts: j.Spec.Outputs.Artifacts, Files: files,
		Signed: attest.Now(),
	}
	if j.Spec.Reuse > 0 {
		dev, err := s.Store.Device(device)
		if err != nil {
			return nil, err
		}
		st.Tree, st.Spec, st.Arch, st.Images = j.Tree, j.Spec.Key(), dev.Arch, map[string]string{}
		switch {
		case toolbox != "":
			st.Images[""] = toolbox
		case api.ValidImageDigest(rep.ImageDigest):
			st.Images[""] = rep.ImageDigest
		}
		for name := range j.Spec.Services {
			if d := rep.ServiceDigests[name]; api.ValidImageDigest(d) {
				st.Images[name] = d
			}
		}
	}
	a, err := sg.Sign(st)
	if err != nil {
		return nil, err
	}
	return json.Marshal(a)
}

func (s *Server) getAttestation(w http.ResponseWriter, r *http.Request) {
	j, ok := s.ownJob(w, r)
	if !ok {
		return
	}
	b, err := s.Store.Attestation(j.ID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, api.ErrCodeNotFound, "no signed result for this job")
		return
	}
	if err != nil {
		s.storeError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(b)
}
