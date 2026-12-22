package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/shellcmd"
	"github.com/milhero/private-compute-network/internal/snapshot"
)

var unsafeName = regexp.MustCompile(`[^a-z0-9._-]+`)

// project is a repository with a .pcn.yml.
type project struct {
	Root string
	Name string
	File *api.ProjectFile
}

// loadProject finds the repository around dir and reads its .pcn.yml.
func loadProject(dir string) (*project, error) {
	root, err := snapshot.Root(dir)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(filepath.Join(root, api.ProjectFileName))
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("no %s in %s; see docs/project-file.md", api.ProjectFileName, root)
	}
	if err != nil {
		return nil, err
	}
	pf, err := api.ParseProjectFile(b)
	if err != nil {
		return nil, err
	}
	for _, job := range pf.JobNames() {
		for _, line := range pf.Jobs[job].Replaces {
			if _, err := shellcmd.One(line, root); err != nil {
				return nil, fmt.Errorf("%s: job %q: replaces %q: %w", api.ProjectFileName, job, line, err)
			}
		}
	}
	name := pf.Project
	if name == "" {
		name = projectNameFromDir(root)
		pf.Project = name
	}
	return &project{Root: root, Name: name, File: pf}, nil
}

// projectNameFromDir turns a folder name into a valid project name.
func projectNameFromDir(root string) string {
	n := strings.Trim(unsafeName.ReplaceAllString(strings.ToLower(filepath.Base(root)), "-"), "-._")
	if n == "" {
		n = "project"
	}
	if len(n) > 63 {
		n = n[:63]
	}
	return n
}
