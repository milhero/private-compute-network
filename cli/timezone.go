package main

import (
	"os"
	"strings"

	"github.com/milhero/private-compute-network/api"
)

// localTimeZone names this machine's time zone, so a job sees the same local time as a run here.
// It is empty when the name cannot be found (on Windows, for example); the job then runs in UTC.
func localTimeZone() string { return zoneName(os.Getenv("TZ"), os.Readlink) }

// zoneName takes the zone from TZ, or else from the target of /etc/localtime, which points into a
// zoneinfo folder on Linux and macOS.
func zoneName(tz string, readlink func(string) (string, error)) string {
	tz = strings.TrimPrefix(tz, ":")
	path := "/etc/localtime"
	switch {
	case tz == "":
	case strings.HasPrefix(tz, "/"):
		path = tz
	case api.ValidTimeZone(tz):
		return tz
	default:
		return ""
	}
	target, err := readlink(path)
	if err != nil {
		return ""
	}
	_, name, ok := strings.Cut(target, "zoneinfo/")
	if !ok || !api.ValidTimeZone(name) {
		return ""
	}
	return name
}
