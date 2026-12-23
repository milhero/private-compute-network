//go:build !windows

package main

import (
	"os"
	"strconv"
)

func accountName() (string, error) { return strconv.Itoa(os.Getuid()), nil }

func needsAdministrator() bool { return false }

func asAdministrator(...string) error { return nil }

func closedNetworks() []string { return nil }
