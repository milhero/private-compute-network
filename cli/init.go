package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/pki"
	"github.com/milhero/private-compute-network/internal/snapshot"
	"github.com/milhero/private-compute-network/internal/starter"
)

// writeNew creates a file, or replaces it if told to. It never writes through a link a project brings
// along.
func writeNew(path, text string, replace bool) error {
	if replace {
		return pki.WriteFileAtomic(path, []byte(text), 0o644)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	return errors.Join(err, f.Close())
}

func (a *App) initCmd() *cobra.Command {
	var show, force bool
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Write a .pcn.yml for this project",
		Long: `Looks at the project, writes a .pcn.yml with a job for its tests and one for its build, and says how to
start them. Node.js, Python, Go, Rust, Java and .NET are recognized; for anything else the file holds
an example to change.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := snapshot.Root(a.Dir)
			if err != nil {
				return fmt.Errorf("%w; pcn sends what git knows about, so run git init first", err)
			}
			found := starter.Detect(root)
			text := starter.File(projectNameFromDir(root), found)
			file, err := api.ParseProjectFile([]byte(text))
			if err != nil {
				return fmt.Errorf("could not describe this project (%w); see docs/project-file.md", err)
			}
			if show {
				fmt.Fprint(a.Out, text)
				return nil
			}
			path := filepath.Join(root, api.ProjectFileName)
			if err := writeNew(path, text, force); errors.Is(err, os.ErrExist) {
				return fmt.Errorf("%s is there already; --print shows what pcn init would write, --force replaces it", path)
			} else if err != nil {
				return err
			}
			var what []string
			for _, f := range found {
				if f.Dir != "" {
					f.What += " in " + f.Dir
				}
				what = append(what, f.What)
			}
			jobs := file.JobNames()
			if len(what) > 0 {
				fmt.Fprintf(a.Out, "found:  %s\n", strings.Join(what, ", "))
			}
			word := "job"
			if len(jobs) > 1 {
				word = "jobs"
			}
			fmt.Fprintf(a.Out, "wrote:  %s with the %s %s\n", path, word, strings.Join(jobs, ", "))
			if jobs[0] == "hello" {
				fmt.Fprintln(a.Out, "\nNo test or build command found, so the job is an example. Put your own commands under run.")
			}
			first := jobs[0]
			if _, ok := file.Jobs["test"]; ok {
				first = "test"
			}
			fmt.Fprintf(a.Out, "\nStart one with:  pcn run %s\n", first)
			return nil
		},
	}
	cmd.Flags().BoolVar(&show, "print", false, "print the file instead of writing it")
	cmd.Flags().BoolVar(&force, "force", false, "replace a .pcn.yml that is there")
	return cmd
}
