package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/blobs"
	"github.com/milhero/private-compute-network/hub/store"
)

// usedHub is a hub with a device, a toolbox and a job that is still waiting.
func usedHub(t *testing.T) (path string, c Config, toolbox string) {
	t.Helper()
	path, _, c = newHub(t, setupOptions{Discovery: true})
	st, err := openStore(c)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Enroll("laptop", store.Grant{Roles: []api.Role{api.RoleAgent}}); err != nil {
		t.Fatal(err)
	}
	if err := st.PutSecret("demo", "TOKEN", []byte("hunter2")); err != nil {
		t.Fatal(err)
	}
	spec := api.JobSpec{Project: "demo", Name: "test", Run: "true"}
	spec.ApplyDefaults()
	if _, err := st.CreateJob(api.SubmitRequest{Spec: spec}, "laptop"); err != nil {
		t.Fatal(err)
	}
	bl, err := blobs.New(filepath.Join(c.DataDir, "blobs"), int64(c.BlobQuota))
	if err != nil {
		t.Fatal(err)
	}
	toolbox, _, err = bl.Put(strings.NewReader("image"), "", 5)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.PutToolbox(api.ToolboxRef{Name: "base", Version: "1", Arch: "arm64", Blob: toolbox}); err != nil {
		t.Fatal(err)
	}
	return path, c, toolbox
}

func TestRestoredHubIsTheSameHub(t *testing.T) {
	path, c, toolbox := usedHub(t)
	for _, with := range []bool{false, true} {
		var file bytes.Buffer
		if err := backupHub(c, path, &file, with); err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		to, data := filepath.Join(dir, "config", "hub.yml"), filepath.Join(dir, "data")
		r, err := restoreHub(to, data, bytes.NewReader(file.Bytes()))
		if err != nil {
			t.Fatal(err)
		}
		n, err := loadConfig(to)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range []string{"ca/ca.key", "ca/ca.crt", "master.key"} {
			a, _ := os.ReadFile(c.path(f))
			b, err := os.ReadFile(n.path(f))
			if err != nil || !bytes.Equal(a, b) {
				t.Errorf("%s differs: %v", f, err)
			}
		}
		if n.DataDir != data || !n.Discovery || n.BlobQuota != c.BlobQuota || r.Abandoned != 1 || !strings.Contains(r.URL, ".local:7443") {
			t.Errorf("%+v %+v", r, n)
		}
		st, err := openStore(n)
		if err != nil {
			t.Fatal(err)
		}
		if roles, err := st.DeviceRoles("laptop"); err != nil || !slices.Equal(roles, []api.Role{api.RoleAgent}) {
			t.Errorf("device: %v %v", roles, err)
		}
		if s, err := st.Secrets("demo", []string{"TOKEN"}); err != nil || s["TOKEN"] != "hunter2" {
			t.Errorf("secret: %v %v", s, err)
		}
		if jobs, err := st.ActiveJobs(); err != nil || len(jobs) != 0 {
			t.Errorf("jobs of the old hub would start again: %v %v", jobs, err)
		}
		st.Close()
		bl, _ := blobs.New(filepath.Join(data, "blobs"), int64(n.BlobQuota))
		if bl.Has(toolbox) != with || (len(r.Missing) == 0) != with {
			t.Errorf("toolboxes in the backup: %v, there after: %v, missing: %v", with, bl.Has(toolbox), r.Missing)
		}
		for _, d := range []string{filepath.Dir(to), data} {
			if left, _ := filepath.Glob(filepath.Join(d, ".restore-*")); len(left) > 0 {
				t.Errorf("left behind: %v", left)
			}
		}
		if _, err := restoreHub(to, data, bytes.NewReader(file.Bytes())); err == nil {
			t.Error("restored over an existing hub")
		}
	}
	if left, _ := filepath.Glob(filepath.Join(c.DataDir, ".backup-*")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
	st, err := openStore(c)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if jobs, _ := st.ActiveJobs(); len(jobs) != 1 {
		t.Error("the backup changed the running hub")
	}
}

func TestBrokenBackupLeavesNothing(t *testing.T) {
	path, c, _ := usedHub(t)
	var file bytes.Buffer
	if err := backupHub(c, path, &file, false); err != nil {
		t.Fatal(err)
	}
	for name, b := range map[string][]byte{
		"cut off":  file.Bytes()[:file.Len()/2],
		"no gzip":  []byte("something else"),
		"no files": nil,
	} {
		dir := t.TempDir()
		if _, err := restoreHub(filepath.Join(dir, "hub.yml"), filepath.Join(dir, "data"), bytes.NewReader(b)); err == nil {
			t.Errorf("%s: accepted", name)
		}
		if left, _ := filepath.Glob(filepath.Join(dir, "*")); !slices.Equal(left, []string{filepath.Join(dir, "data")}) {
			t.Errorf("%s: left %v", name, left)
		}
	}
}

func TestSetDataDirKeepsTheRest(t *testing.T) {
	got, err := setDataDir([]byte("# my hub\nlisten: :7443\ndata_dir: /var/lib/pcn # big disk\nhosts: [hub.home]\n"), "/new")
	if err != nil || string(got) != "# my hub\nlisten: :7443\ndata_dir: /new # big disk\nhosts: [hub.home]\n" {
		t.Fatalf("%v\n%s", err, got)
	}
	if got, err = setDataDir([]byte("listen: :7443\n"), "/new"); err != nil || string(got) != "listen: :7443\ndata_dir: /new\n" {
		t.Fatalf("%v\n%s", err, got)
	}
}
