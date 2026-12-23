package attest

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/pki"
)

func archive(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw, _ := zstd.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for name, body := range files {
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg})
		tw.Write([]byte(body))
	}
	tw.WriteHeader(&tar.Header{Name: "dist/link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"})
	tw.Close()
	zw.Close()
	return buf.Bytes()
}

func TestFilesBoundsItsMemory(t *testing.T) {
	long := map[string]string{}
	for i := range 40 {
		long[strings.Repeat("/abcdefg", 1<<17-10)[1:]+strconv.Itoa(i)] = ""
	}
	if _, err := Files(bytes.NewReader(archive(t, long)), 1<<20); err == nil || !strings.Contains(err.Error(), "memory") {
		t.Fatalf("40 names of a megabyte each: %v", err)
	}
}

func signer(t *testing.T, ca *pki.CA) *Signer {
	t.Helper()
	certPEM, keyPEM, err := ca.IssueSigner(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewSigner(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSignVerifyAndCheckTree(t *testing.T) {
	ca, _ := pki.NewCA("test", time.Hour)
	files, err := Files(bytes.NewReader(archive(t, map[string]string{"dist/app.js": "code", "dist/sub/a.css": "css", "reports/r.txt": "r"})), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 3 || files[0].Path != "dist/app.js" || files[0].Size != 4 {
		t.Fatalf("files %+v", files)
	}
	att, err := signer(t, ca).Sign(api.Statement{Job: "j-1", Project: "demo", State: api.JobSucceeded, Artifacts: []string{"dist"}, Files: files, Signed: Now()})
	if err != nil {
		t.Fatal(err)
	}
	st, err := Verify(att, ca.CertPEM)
	if err != nil || st.Job != "j-1" || st.Version != api.StatementVersion {
		t.Fatalf("verify: %v %+v", err, st)
	}

	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "dist", "sub"), 0o755)
	os.WriteFile(filepath.Join(root, "dist", "app.js"), []byte("code"), 0o644)
	os.WriteFile(filepath.Join(root, "dist", "sub", "a.css"), []byte("css"), 0o644)
	if err := CheckTree(st, root); err != nil {
		t.Fatalf("unchanged tree: %v", err)
	}
	os.WriteFile(filepath.Join(root, "dist", "extra.js"), []byte("evil"), 0o644)
	if err := CheckTree(st, root); err == nil || !strings.Contains(err.Error(), "dist/extra.js: not in the signed result") {
		t.Fatalf("added file: %v", err)
	}
	os.Remove(filepath.Join(root, "dist", "extra.js"))
	os.WriteFile(filepath.Join(root, "dist", "app.js"), []byte("cod3"), 0o644)
	os.Remove(filepath.Join(root, "dist", "sub", "a.css"))
	err = CheckTree(st, root)
	if err == nil || !strings.Contains(err.Error(), "dist/app.js: changed") || !strings.Contains(err.Error(), "dist/sub/a.css: missing") {
		t.Fatalf("changed and missing: %v", err)
	}
}

func TestVerifyRejectsForgeries(t *testing.T) {
	ca, _ := pki.NewCA("test", time.Hour)
	other, _ := pki.NewCA("other", time.Hour)
	att, _ := signer(t, ca).Sign(api.Statement{Job: "j-1", State: api.JobSucceeded, Signed: Now()})

	// A changed statement.
	var st api.Statement
	json.Unmarshal(att.Statement, &st)
	st.Job = "j-2"
	forged := att
	forged.Statement, _ = json.Marshal(st)
	if _, err := Verify(forged, ca.CertPEM); err == nil {
		t.Fatal("changed statement accepted")
	}
	// Signed under another CA.
	if _, err := Verify(att, other.CertPEM); err == nil {
		t.Fatal("foreign CA accepted")
	}
	// Signed with a device key: the device certificate is not a signing certificate.
	keyPEM, csrPEM, _ := pki.NewKeyAndCSR("pc")
	certPEM, _, _, err := ca.Issue(csrPEM, "pc", []api.Role{api.RoleAgent}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	dev, err := NewSigner(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	devAtt, _ := dev.Sign(api.Statement{Job: "j-1", State: api.JobSucceeded, Signed: Now()})
	if _, err := Verify(devAtt, ca.CertPEM); err == nil {
		t.Fatal("device certificate accepted as signer")
	}
	// A statement claiming a time after the signing certificate ended.
	late, _ := signer(t, ca).Sign(api.Statement{Job: "j-1", Signed: Now().Add(48 * time.Hour)})
	if _, err := Verify(late, ca.CertPEM); err == nil {
		t.Fatal("statement outside the certificate's validity accepted")
	}
}

func TestFilesRejectsEscapingPaths(t *testing.T) {
	if _, err := Files(bytes.NewReader(archive(t, map[string]string{"../x": "x"})), 1<<20); err == nil {
		t.Fatal("path outside the project accepted")
	}
	if _, err := Files(bytes.NewReader(archive(t, map[string]string{"a": strings.Repeat("x", 100)})), 10); err == nil {
		t.Fatal("size limit ignored")
	}
}
