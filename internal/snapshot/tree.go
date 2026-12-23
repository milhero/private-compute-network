package snapshot

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"slices"

	"github.com/klauspost/compress/zstd"
)

// tree collects what makes up the files of an archive, without their times: a checkout or a second
// device gives the same files other times.
type tree struct {
	entries []string
	names   map[string]bool
}

// add takes a file, a link or a folder. what is the file's checksum or the link's target.
func (t *tree) add(name string, typ byte, mode int64, what string) error {
	if t.names == nil {
		t.names = map[string]bool{}
	}
	if t.names[name] {
		return fmt.Errorf("%q is in the archive twice", name)
	}
	t.names[name] = true
	kind := "file"
	switch {
	case typ == tar.TypeSymlink:
		kind = "link"
	case typ == tar.TypeDir:
		kind = "dir"
	case mode&0o111 != 0:
		kind = "exec"
	}
	t.entries = append(t.entries, fmt.Sprintf("%q %s %q\n", name, kind, what))
	return nil
}

func (t *tree) sum() string {
	slices.Sort(t.entries)
	h := sha256.New()
	for _, e := range t.entries {
		io.WriteString(h, e)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Tree works out Info.Tree from an archive. An archive that Extract would refuse or could unpack in
// more than one way has none.
func Tree(r io.Reader, maxBytes int64) (string, error) {
	zr, err := zstd.NewReader(r)
	if err != nil {
		return "", err
	}
	defer zr.Close()
	tr := tar.NewReader(zr)
	var t tree
	var total int64
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return t.sum(), nil
		}
		if err != nil {
			return "", err
		}
		name, err := cleanName(hdr.Name)
		if err != nil {
			return "", err
		}
		what := ""
		switch hdr.Typeflag {
		case tar.TypeReg:
			if total += hdr.Size; total > maxBytes {
				return "", ErrTooLarge
			}
			h := sha256.New()
			if _, err := io.Copy(h, tr); err != nil {
				return "", err
			}
			what = hex.EncodeToString(h.Sum(nil))
		case tar.TypeSymlink:
			what = hdr.Linkname
		case tar.TypeDir:
		default:
			return "", fmt.Errorf("%s: unsupported entry type %q", hdr.Name, hdr.Typeflag)
		}
		if err := t.add(name, hdr.Typeflag, hdr.Mode, what); err != nil {
			return "", err
		}
	}
}
