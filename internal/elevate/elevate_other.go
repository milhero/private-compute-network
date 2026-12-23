//go:build !windows

package elevate

// Needed is false: the other systems have sudo.
func Needed() bool { return false }

func Run(...string) error { return nil }
