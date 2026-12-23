package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v3"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/blobs"
	"github.com/milhero/private-compute-network/hub/store"
	"github.com/milhero/private-compute-network/internal/pki"
)

const (
	backupDB    = "hub.db"
	backupBlobs = "blobs/"
)

// backupFiles are the files next to hub.yml a hub cannot do without. The server certificate is not
// among them: the hub makes a new one when it is missing.
var backupFiles = []string{"hub.yml", "master.key", "ca/ca.key", "ca/ca.crt"}

func backupCmd(configPath *string) *cobra.Command {
	var toolboxes bool
	cmd := &cobra.Command{
		Use:   "backup <file>",
		Short: "Save the CA, keys, settings and database to a file (- for stdout); the hub may keep running",
		Long: `Save the CA, keys, settings and database to a file (- for stdout); the hub may keep running.

Whoever has the file can act as your hub and read the stored secrets: keep it like a password, or
encrypt it on the way, for example with  pcn-hub backup - | age -p > hub.age`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := loadConfig(*configPath)
			if err != nil {
				return err
			}
			if args[0] == "-" {
				return backupHub(c, *configPath, os.Stdout, toolboxes)
			}
			f, err := os.OpenFile(args[0], os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
			if err != nil {
				return err
			}
			if err := errors.Join(backupHub(c, *configPath, f, toolboxes), f.Close()); err != nil {
				os.Remove(args[0])
				return err
			}
			fmt.Println("saved", args[0]+"; whoever has it can act as your hub, so keep it like a password")
			return nil
		},
	}
	cmd.Flags().BoolVar(&toolboxes, "toolboxes", false, "include the toolbox images (large); without them they are uploaded again after a restore")
	return cmd
}

func restoreCmd(configPath *string, dataDir string) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "restore <file>",
		Short: "Set up this machine as the hub from a backup (- for stdin)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			in := io.Reader(os.Stdin)
			if args[0] != "-" {
				f, err := os.Open(args[0])
				if err != nil {
					return err
				}
				defer f.Close()
				in = f
			}
			r, err := restoreHub(*configPath, dataDir, in)
			if err != nil {
				return err
			}
			fmt.Printf("restored %s\ndevices reach this hub at %s\n", *configPath, r.URL)
			if r.Abandoned > 0 {
				fmt.Printf("%d jobs that had not finished at the time of the backup are cancelled\n", r.Abandoned)
			}
			for _, t := range r.Missing {
				fmt.Printf("toolbox %s (%s) is not in the backup: upload it again with pcn toolbox\n", t.Name, t.Arch)
			}
			fmt.Println("Stop the old hub before you start this one, and revoke again what you revoked since the backup.")
			return nil
		},
	}
	cmd.Flags().StringVar(&dataDir, "data-dir", dataDir, "data directory")
	return cmd
}

func backupHub(c Config, configPath string, w io.Writer, toolboxes bool) error {
	st, err := openStore(c)
	if err != nil {
		return err
	}
	defer st.Close()
	tmp, err := os.MkdirTemp(c.DataDir, ".backup-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	db := filepath.Join(tmp, backupDB)
	if err := st.Backup(db); err != nil {
		return err
	}

	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	add := func(name, path string) error {
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			return err
		}
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: info.Size(), ModTime: time.Now()}); err != nil {
			return err
		}
		_, err = io.CopyN(tw, f, info.Size())
		return err
	}
	for _, name := range backupFiles {
		path := c.path(filepath.FromSlash(name))
		if name == "hub.yml" {
			path = configPath
		}
		if err := add(name, path); err != nil {
			return err
		}
	}
	if err := add(backupDB, db); err != nil {
		return err
	}
	if toolboxes {
		tbs, err := st.Toolboxes()
		if err != nil {
			return err
		}
		bl, err := blobs.New(filepath.Join(c.DataDir, "blobs"), int64(c.BlobQuota))
		if err != nil {
			return err
		}
		done := map[string]bool{}
		for _, t := range tbs {
			if done[t.Blob] || !bl.Has(t.Blob) {
				continue
			}
			done[t.Blob] = true
			f, err := bl.Open(t.Blob)
			if err != nil {
				return err
			}
			f.Close()
			if err := add(backupBlobs+t.Blob, f.Name()); err != nil {
				return err
			}
		}
	}
	return errors.Join(tw.Close(), gz.Close())
}

type restored struct {
	URL       string
	Abandoned int64
	Missing   []api.ToolboxRef
}

// restoreHub unpacks a backup next to its final place, checks that it is complete and only then
// moves it there. The CA comes last: a folder with a CA counts as a hub.
func restoreHub(configPath, dataDir string, in io.Reader) (r restored, err error) {
	dir := filepath.Dir(configPath)
	for _, p := range []string{configPath, filepath.Join(dir, "ca"), filepath.Join(dir, "master.key"), filepath.Join(dataDir, backupDB)} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			return r, fmt.Errorf("%s exists: this machine already has a hub", p)
		}
	}
	conf, err := staging(dir, 0o700)
	if err != nil {
		return r, err
	}
	defer os.RemoveAll(conf)
	data, err := staging(dataDir, 0o750)
	if err != nil {
		return r, err
	}
	defer os.RemoveAll(data)
	shas, err := unpack(in, conf, data)
	if err != nil {
		return r, fmt.Errorf("read backup: %w", err)
	}

	yml := filepath.Join(conf, "hub.yml")
	b, err := os.ReadFile(yml)
	if err != nil {
		return r, err
	}
	if b, err = setDataDir(b, dataDir); err != nil {
		return r, fmt.Errorf("hub.yml in the backup: %w", err)
	}
	if err := os.WriteFile(yml, b, 0o640); err != nil {
		return r, err
	}
	c, err := loadConfig(yml)
	if err != nil {
		return r, err
	}
	ca, err := pki.LoadCA(filepath.Join(conf, "ca"))
	if err != nil {
		return r, fmt.Errorf("CA in the backup: %w", err)
	}
	fp, err := pki.Fingerprint(ca.CertPEM)
	if err != nil {
		return r, err
	}
	r.URL = c.url(fp)
	key, err := store.LoadOrCreateMasterKey(filepath.Join(conf, "master.key"))
	if err != nil {
		return r, err
	}
	st, err := store.Open(filepath.Join(data, backupDB), key)
	if err != nil {
		return r, fmt.Errorf("database in the backup: %w", err)
	}
	r.Abandoned, err = st.AbandonJobs()
	tbs, terr := st.Toolboxes()
	if err := errors.Join(err, terr, st.Close()); err != nil {
		return r, err
	}
	for _, t := range tbs {
		if !slices.Contains(shas, t.Blob) {
			r.Missing = append(r.Missing, t)
		}
	}

	if err := putBlobs(filepath.Join(dataDir, "blobs"), data, shas, int64(c.BlobQuota)); err != nil {
		return r, err
	}
	for _, m := range [][2]string{
		{filepath.Join(data, backupDB), filepath.Join(dataDir, backupDB)},
		{filepath.Join(conf, "master.key"), filepath.Join(dir, "master.key")},
		{yml, configPath},
		{filepath.Join(conf, "ca"), filepath.Join(dir, "ca")},
	} {
		if err := os.Rename(m[0], m[1]); err != nil {
			return r, err
		}
	}
	return r, nil
}

func staging(dir string, mode os.FileMode) (string, error) {
	if err := os.MkdirAll(dir, mode); err != nil {
		return "", err
	}
	return os.MkdirTemp(dir, ".restore-")
}

// unpack writes the known files of a backup into the two folders and returns the blobs it held.
func unpack(in io.Reader, conf, data string) (shas []string, err error) {
	gz, err := gzip.NewReader(in)
	if err != nil {
		return nil, err
	}
	missing := append([]string{backupDB}, backupFiles...)
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		dest := ""
		sha, isBlob := strings.CutPrefix(h.Name, backupBlobs)
		switch {
		case isBlob && blobs.Valid(sha):
			dest = filepath.Join(data, sha)
			shas = append(shas, sha)
		case h.Name == backupDB:
			dest = filepath.Join(data, backupDB)
		case slices.Contains(backupFiles, h.Name):
			dest = filepath.Join(conf, filepath.FromSlash(h.Name))
		default:
			return nil, fmt.Errorf("unexpected file %q", h.Name)
		}
		missing = slices.DeleteFunc(missing, func(n string) bool { return n == h.Name })
		if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
			return nil, err
		}
		f, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return nil, err
		}
		_, err = io.Copy(f, tr)
		if err := errors.Join(err, f.Close()); err != nil {
			return nil, err
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("not a hub backup, %s missing", strings.Join(missing, ", "))
	}
	return shas, nil
}

func putBlobs(dir, from string, shas []string, quota int64) error {
	if len(shas) == 0 {
		return nil
	}
	bl, err := blobs.New(dir, quota)
	if err != nil {
		return err
	}
	for _, sha := range shas {
		f, err := os.Open(filepath.Join(from, sha))
		if err != nil {
			return err
		}
		info, err := f.Stat()
		if err == nil {
			_, _, err = bl.Put(f, sha, info.Size())
		}
		if err := errors.Join(err, f.Close()); err != nil {
			return err
		}
	}
	return nil
}

// setDataDir changes data_dir in hub.yml and leaves the rest, comments included, as it is.
func setDataDir(b []byte, dir string) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("not a list of settings")
	}
	m := doc.Content[0]
	value := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: dir}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == "data_dir" {
			value.LineComment = m.Content[i+1].LineComment
			m.Content[i+1] = value
			value = nil
			break
		}
	}
	if value != nil {
		m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "data_dir"}, value)
	}
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	err := errors.Join(enc.Encode(&doc), enc.Close())
	return out.Bytes(), err
}
