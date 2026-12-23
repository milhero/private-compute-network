package main

import "os/exec"

// The browser runs on its own there.
func ownGroup(*exec.Cmd) {}
