package runner

import (
	"archive/tar"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
)

// checkImageArchive makes sure loading an image archive can only create the name want.
// docker load and container image load apply every name an archive carries, so a toolbox
// could otherwise replace any local image, the isolation probe and service images included.
func checkImageArchive(r io.Reader, want string) error {
	names, err := archiveNames(r)
	if err != nil {
		return err
	}
	tag := want[strings.LastIndex(want, ":")+1:]
	for _, n := range names {
		if normalizeImage(n) == want || n == tag {
			continue
		}
		return fmt.Errorf("toolbox archive also names %q; only %s is allowed", n, want)
	}
	return nil
}

// archiveNames reads the names from a Docker (manifest.json, repositories) or OCI (index.json) archive.
func archiveNames(r io.Reader) ([]string, error) {
	tr := tar.NewReader(r)
	var names []string
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return names, nil
		}
		if err != nil {
			return nil, fmt.Errorf("read toolbox archive: %w", err)
		}
		meta := io.LimitReader(tr, 4<<20)
		switch path.Clean(strings.TrimPrefix(h.Name, "./")) {
		case "manifest.json":
			var m []struct{ RepoTags []string }
			if err := json.NewDecoder(meta).Decode(&m); err != nil {
				return nil, fmt.Errorf("toolbox archive manifest.json: %w", err)
			}
			for _, e := range m {
				names = append(names, e.RepoTags...)
			}
		case "repositories":
			var repos map[string]map[string]string
			if err := json.NewDecoder(meta).Decode(&repos); err != nil {
				return nil, fmt.Errorf("toolbox archive repositories: %w", err)
			}
			for repo, tags := range repos {
				for t := range tags {
					names = append(names, repo+":"+t)
				}
			}
		case "index.json":
			var idx struct {
				Manifests []struct{ Annotations map[string]string }
			}
			if err := json.NewDecoder(meta).Decode(&idx); err != nil {
				return nil, fmt.Errorf("toolbox archive index.json: %w", err)
			}
			for _, m := range idx.Manifests {
				for k, v := range m.Annotations {
					if strings.HasSuffix(k, "image.name") || strings.HasSuffix(k, "image.ref.name") {
						names = append(names, v)
					}
				}
			}
		}
	}
}

func normalizeImage(n string) string {
	n = strings.TrimPrefix(n, "docker.io/")
	if !strings.Contains(n[strings.LastIndex(n, "/")+1:], ":") {
		n += ":latest"
	}
	return n
}
