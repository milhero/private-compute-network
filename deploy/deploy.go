// Package deploy carries the files that set the agent up as a service, so that the program alone is
// enough to install it.
package deploy

import "embed"

//go:embed linux macos windows/agent.ps1 windows/distribution.sh
var Files embed.FS
