//go:build !windows

package main

func needsAdministrator() bool { return false }

func asAdministrator(...string) error { return nil }

func closedNetworks() []string { return nil }
