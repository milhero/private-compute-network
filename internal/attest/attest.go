// Package attest signs and checks job results. The hub lists every file a result brought back
// with its checksum, adds where and from what it was built, and signs that with a key its CA
// issued for nothing else. Anyone who trusts the CA can check a result later without the hub.
package attest

import (
	"archive/tar"
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/pki"
	"github.com/milhero/private-compute-network/internal/snapshot"
)

// MaxFiles bounds the files one statement lists.
const MaxFiles = 100_000

// maxNames bounds the length of all their names together.
const maxNames = 32 << 20

// Signer signs statements with the hub's signing key.
type Signer struct {
	key     *ecdsa.PrivateKey
	certPEM []byte
}

// NewSigner loads a signing key and the certificate the CA issued for it.
func NewSigner(certPEM, keyPEM []byte) (*Signer, error) {
	key, err := pki.ParseKey(keyPEM)
	if err != nil {
		return nil, err
	}
	return &Signer{key: key, certPEM: certPEM}, nil
}

// Sign encodes and signs a statement.
func (s *Signer) Sign(st api.Statement) (api.Attestation, error) {
	st.Version = api.StatementVersion
	b, err := json.Marshal(st)
	if err != nil {
		return api.Attestation{}, err
	}
	sum := sha256.Sum256(b)
	sig, err := ecdsa.SignASN1(randReader, s.key, sum[:])
	if err != nil {
		return api.Attestation{}, err
	}
	return api.Attestation{Statement: b, Signature: sig, CertPEM: string(s.certPEM)}, nil
}

// Verify checks the signature and that the signing certificate comes from the CA in caPEM and
// was valid when the statement was signed. It returns the statement only if all of that holds.
func Verify(a api.Attestation, caPEM []byte) (api.Statement, error) {
	var st api.Statement
	if err := json.Unmarshal(a.Statement, &st); err != nil {
		return api.Statement{}, fmt.Errorf("statement: %w", err)
	}
	if st.Version != api.StatementVersion {
		return api.Statement{}, fmt.Errorf("statement version %d not supported", st.Version)
	}
	cert, err := pki.VerifySigner([]byte(a.CertPEM), caPEM, st.Signed)
	if err != nil {
		return api.Statement{}, fmt.Errorf("signing certificate: %w", err)
	}
	pub, ok := cert.PublicKey.(*ecdsa.PublicKey)
	if !ok {
		return api.Statement{}, errors.New("signing certificate has no ECDSA key")
	}
	sum := sha256.Sum256(a.Statement)
	if !ecdsa.VerifyASN1(pub, sum[:], a.Signature) {
		return api.Statement{}, errors.New("signature does not match")
	}
	return st, nil
}

// Files lists the regular files of a result archive (tar, zstd) with their checksums, sorted
// by path. Other entries are not part of a result and are skipped, as the CLI skips them.
func Files(r io.Reader, maxBytes int64) ([]api.AttestedFile, error) {
	tr, end, err := snapshot.Read(r, maxBytes)
	if err != nil {
		return nil, err
	}
	defer end()
	var out []api.AttestedFile
	var total int64
	var names int
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		name := path.Clean(strings.TrimPrefix(hdr.Name, "./"))
		if name == "." || strings.HasPrefix(name, "../") || path.IsAbs(name) {
			return nil, fmt.Errorf("bad path %q in result", hdr.Name)
		}
		if len(out) >= MaxFiles {
			return nil, fmt.Errorf("result has more than %d files", MaxFiles)
		}
		if names += len(name); names > maxNames {
			return nil, errors.New("the names in the result take too much memory")
		}
		total += hdr.Size
		if total > maxBytes {
			return nil, errors.New("result larger than allowed")
		}
		h := sha256.New()
		n, err := io.Copy(h, tr)
		if err != nil {
			return nil, err
		}
		out = append(out, api.AttestedFile{Path: name, SHA256: hex.EncodeToString(h.Sum(nil)), Size: n})
	}
	slices.SortFunc(out, func(a, b api.AttestedFile) int { return strings.Compare(a.Path, b.Path) })
	// A later entry with the same name overwrites an earlier one when unpacked; keep only that.
	out = slices.CompactFunc(out, func(a, b api.AttestedFile) bool { return a.Path == b.Path })
	return out, nil
}

// CheckTree compares the files below root with a statement. Every file the statement lists under
// its artifact paths must be there unchanged, and no other file may be there. Without artifact
// paths, every listed file must be there unchanged.
func CheckTree(st api.Statement, root string) error {
	var problems []string
	listed := map[string]api.AttestedFile{}
	for _, f := range st.Files {
		if len(st.Artifacts) > 0 && !under(f.Path, st.Artifacts) {
			continue
		}
		listed[f.Path] = f
		sum, err := fileSum(filepath.Join(root, filepath.FromSlash(f.Path)))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			problems = append(problems, f.Path+": missing")
		case err != nil:
			problems = append(problems, f.Path+": "+err.Error())
		case sum != f.SHA256:
			problems = append(problems, f.Path+": changed")
		}
	}
	for _, a := range st.Artifacts {
		base := filepath.Join(root, filepath.FromSlash(path.Clean(a)))
		_ = filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			rel, rerr := filepath.Rel(root, p)
			if rerr != nil {
				return nil
			}
			rel = filepath.ToSlash(rel)
			switch {
			case d.Type()&fs.ModeSymlink != 0:
				problems = append(problems, rel+": symlink not in the signed result")
			case d.Type().IsRegular():
				if _, ok := listed[rel]; !ok {
					problems = append(problems, rel+": not in the signed result")
				}
			}
			return nil
		})
	}
	if len(problems) > 0 {
		slices.Sort(problems)
		if len(problems) > 20 {
			problems = append(problems[:20], fmt.Sprintf("and %d more", len(problems)-20))
		}
		return errors.New(strings.Join(problems, "; "))
	}
	return nil
}

// TreeFiles lists the regular files below the given paths of root, as Files does for an archive.
// It records a result built on this device, which has no signature but can still be checked for
// later changes.
func TreeFiles(root string, paths []string) ([]api.AttestedFile, error) {
	var out []api.AttestedFile
	for _, a := range paths {
		base := filepath.Join(root, filepath.FromSlash(path.Clean(a)))
		err := filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil || !d.Type().IsRegular() {
				return err
			}
			if len(out) >= MaxFiles {
				return fmt.Errorf("more than %d files", MaxFiles)
			}
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return err
			}
			sum, err := fileSum(p)
			if err != nil {
				return err
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			out = append(out, api.AttestedFile{Path: filepath.ToSlash(rel), SHA256: sum, Size: info.Size()})
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	slices.SortFunc(out, func(a, b api.AttestedFile) int { return strings.Compare(a.Path, b.Path) })
	return slices.CompactFunc(out, func(a, b api.AttestedFile) bool { return a.Path == b.Path }), nil
}

func under(name string, paths []string) bool {
	for _, p := range paths {
		p = strings.TrimSuffix(path.Clean(p), "/")
		if name == p || strings.HasPrefix(name, p+"/") {
			return true
		}
	}
	return false
}

func fileSum(p string) (string, error) {
	info, err := os.Lstat(p)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("not a regular file")
	}
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Now is the clock statements are signed with; tests replace it.
var Now = func() time.Time { return time.Now().UTC().Truncate(time.Second) }
