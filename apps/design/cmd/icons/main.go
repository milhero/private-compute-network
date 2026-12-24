// Command icons draws every icon of the project: for the desktop apps, pcn ui, Home Assistant and MCP clients.
// Run from the repository root: go run ./apps/design/cmd/icons
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/milhero/private-compute-network/apps/design/icons"
	"github.com/milhero/private-compute-network/apps/design/tokens"
)

func main() {
	root := flag.String("root", ".", "repository root")
	flag.Parse()
	if err := run(*root); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(root string) error {
	set, err := tokens.Load(filepath.Join(root, "apps/design/tokens.json"))
	if err != nil {
		return err
	}
	files, err := icons.Files(set)
	if err != nil {
		return err
	}
	for name, data := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			return err
		}
	}
	return nil
}
