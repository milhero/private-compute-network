// Command tokens writes the C# and Swift design values from apps/design/tokens.json.
// Run from the repository root: go run ./apps/design/cmd/tokens
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/milhero/private-compute-network/apps/design/tokens"
)

func main() {
	in := flag.String("in", "apps/design/tokens.json", "tokens file")
	cs := flag.String("cs", "apps/windows/PCN.Core/Design/Tokens.g.cs", "C# output")
	swift := flag.String("swift", "apps/macos/Sources/PCNKit/Tokens.swift", "Swift output")
	flag.Parse()
	set, err := tokens.Load(*in)
	if err == nil {
		err = os.WriteFile(*cs, tokens.CSharp(set), 0o644)
	}
	if err == nil {
		err = os.WriteFile(*swift, tokens.Swift(set), 0o644)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
