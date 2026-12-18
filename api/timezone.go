package api

import "regexp"

var timeZonePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_+-]*(/[A-Za-z0-9_+-]+){0,2}$`)

// ValidTimeZone reports whether name looks like an IANA time zone name ("UTC", "Europe/Berlin").
// It does not check that the zone exists: the job's own time zone data decides that.
func ValidTimeZone(name string) bool {
	return len(name) <= 64 && timeZonePattern.MatchString(name)
}
