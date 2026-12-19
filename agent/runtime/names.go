package runtime

import "strings"

// JobRef names a job for the objects the engine creates for it.
type JobRef struct {
	ID      string
	Project string
	Name    string
}

const (
	// maxNamePart is the most characters of the project and of the job name a container name keeps.
	maxNamePart = 24
	// maxContainerName is the longest host name Linux accepts; Apple container uses the name as one.
	maxContainerName = 63
)

// ContainerName is how a job's container shows up in Docker Desktop, docker ps and container list:
// the project first, then the job, then its ID, e.g. "pcn-web-shop-test-without-db-j-hyeempm2ta".
// part tells the job's other containers apart ("svc-db", "gate") and is empty for the main one.
func ContainerName(j JobRef, part string) string {
	tail := "-" + j.ID
	if part != "" {
		tail += "-" + part
	}
	project, name := namePart(j.Project, maxNamePart), namePart(j.Name, maxNamePart)
	// The ID and the part tell containers apart and always stay whole.
	room := max(maxContainerName-len("pcn")-len(tail), 0)
	name = namePart(name, room-len(project)-2)
	project = namePart(project, room-1)
	out := "pcn"
	for _, p := range []string{project, name} {
		if p != "" {
			out += "-" + p
		}
	}
	return out + tail
}

// namePart keeps what container names may hold, lower case letters, digits and single dashes, and
// cuts it to limit characters.
func namePart(s string, limit int) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	out := b.String()
	if len(out) > limit {
		out = out[:max(limit, 0)]
	}
	return strings.Trim(out, "-")
}

// ofJob reports whether a container name belongs to the job: its ID ends the name or is followed by
// the part. Names from before the project was in them ("pcn-<id>-main") match too.
func ofJob(container, jobID string) bool {
	rest, ok := strings.CutPrefix(container, "pcn")
	if !ok {
		return false
	}
	return strings.HasSuffix(rest, "-"+jobID) || strings.Contains(rest, "-"+jobID+"-")
}
