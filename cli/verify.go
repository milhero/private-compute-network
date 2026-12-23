package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/attest"
	"github.com/milhero/private-compute-network/internal/snapshot"
)

// ExitVerifyFailed is the exit code of pcn verify when a check fails.
const ExitVerifyFailed = 1

func (a *App) verifyCmd() *cobra.Command {
	var commit, file string
	var allowDirty, allowLocal, asJSON bool
	cmd := &cobra.Command{
		Use:   "verify [job...]",
		Short: "Check that build outputs in this project are exactly what the hub signed",
		Long: `Checks the signed results pcn run fetched for this project: the hub's signature, that the job
succeeded, that it was built from the given commit without local changes, and that the files
under the job's artifact paths are unchanged and complete, with nothing added.

Without job names every job with a fetched result is checked. A result this device built itself
(pcn run fell back to running locally) has no signature; --allow-local accepts it and still
checks that its files did not change since. A deploy script runs it right before it ships the
artifacts:

  pcn verify build --commit HEAD --allow-local`,
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := loadProject(a.Dir)
			if err != nil {
				return err
			}
			caPEM, err := a.caPEM()
			if err != nil {
				return err
			}
			files, err := a.attestationFiles(p.Name, file, args)
			if err != nil {
				return err
			}
			want := ""
			if commit != "" {
				if want, err = snapshot.ResolveCommit(p.Root, commit); err != nil {
					return fmt.Errorf("commit %s: %w", commit, err)
				}
			}
			var statements []api.Statement
			failed := 0
			for _, f := range files {
				st, err := checkRecord(f, caPEM, p, want, allowDirty, allowLocal)
				label := strings.TrimSuffix(strings.TrimSuffix(filepath.Base(f), ".json"), ".local")
				if err != nil {
					failed++
					fmt.Fprintf(a.Err, "FAIL %s: %v\n", label, err)
					continue
				}
				statements = append(statements, st)
				if !asJSON {
					how := "signed by the hub"
					if st.Reused != "" {
						how += ", result of " + st.Reused
					}
					if strings.HasSuffix(f, ".local") {
						how = "built here, not signed"
					}
					in := "toolbox " + st.Toolbox
					if st.Image != "" {
						in = "image " + st.Image
					}
					fmt.Fprintf(a.Out, "ok   %s: commit %s on %s, %s %s, %d files, %s\n",
						label, short7(st.Commit), st.Device, in, st.ToolboxVersion, len(st.Files), how)
				}
			}
			if asJSON {
				if err := printJSON(a.Out, statements); err != nil {
					return err
				}
			}
			if failed > 0 {
				return &exitError{code: ExitVerifyFailed, err: fmt.Errorf("%d of %d results failed the check", failed, len(files))}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&commit, "commit", "", "require this commit (e.g. HEAD); without it any commit is accepted")
	cmd.Flags().BoolVar(&allowDirty, "allow-dirty", false, "accept results built from a working tree with uncommitted changes")
	cmd.Flags().BoolVar(&allowLocal, "allow-local", false, "accept results this device built itself, without a signature")
	cmd.Flags().StringVar(&file, "file", "", "check this signed statement instead of the stored ones")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the checked statements as JSON")
	return cmd
}

// attestationFiles finds the stored statements of a project, all of them or those of the named
// jobs (with their parts).
func (a *App) attestationFiles(project, file string, jobs []string) ([]string, error) {
	if file != "" {
		return []string{file}, nil
	}
	dir := filepath.Join(a.Paths.Data, "attest", project)
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok {
			name, ok = strings.CutSuffix(e.Name(), ".local")
		}
		if !ok || e.IsDir() {
			continue
		}
		if len(jobs) > 0 && !slices.ContainsFunc(jobs, func(j string) bool { return name == j || strings.HasPrefix(name, j+"-") && isDigits(name[len(j)+1:]) }) {
			continue
		}
		out = append(out, filepath.Join(dir, e.Name()))
	}
	if len(out) == 0 {
		if len(jobs) > 0 {
			return nil, fmt.Errorf("no signed result of %s for project %s; pcn run fetches one", strings.Join(jobs, ", "), project)
		}
		return nil, fmt.Errorf("no signed results for project %s; pcn run fetches them", project)
	}
	return out, nil
}

func checkRecord(file string, caPEM []byte, p *project, commit string, allowDirty, allowLocal bool) (api.Statement, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return api.Statement{}, err
	}
	var st api.Statement
	if strings.HasSuffix(file, ".local") {
		if !allowLocal {
			return st, errors.New("built on this device without a signature; --allow-local accepts that")
		}
		if err := json.Unmarshal(b, &st); err != nil {
			return st, err
		}
	} else {
		var att api.Attestation
		if err := json.Unmarshal(b, &att); err != nil {
			return st, err
		}
		if st, err = attest.Verify(att, caPEM); err != nil {
			return st, err
		}
	}
	switch {
	case st.Project != p.Name:
		return st, fmt.Errorf("signed for project %s, not %s", st.Project, p.Name)
	case st.State != api.JobSucceeded:
		return st, fmt.Errorf("job %s ended %s", st.Job, st.State)
	case st.Dirty && !allowDirty:
		return st, errors.New("built from uncommitted changes")
	case commit != "" && st.Commit != commit:
		return st, fmt.Errorf("built from commit %s, not %s", short7(st.Commit), short7(commit))
	}
	return st, attest.CheckTree(st, p.Root)
}

func isDigits(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

func short7(c string) string {
	if c == "" {
		return "(none)"
	}
	return c[:min(7, len(c))]
}
