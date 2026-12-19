package runtime

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/milhero/private-compute-network/api"
)

// Meter is implemented by engines that can say what each job's containers use right now.
type Meter interface {
	// Usage maps job IDs to the CPU and memory their containers use, summed over the main
	// container and its services. Jobs without a running container are left out.
	Usage(ctx context.Context) (map[string]api.JobUsage, error)
}

func (d *Docker) Usage(ctx context.Context) (map[string]api.JobUsage, error) {
	ps, err := d.out(ctx, "ps", "--filter", "label="+LabelManaged+"=true", "--format", "{{.ID}}\t{{.Label \""+LabelJob+"\"}}")
	if err != nil || ps == "" {
		return nil, err
	}
	args := []string{"stats", "--no-stream", "--format", "{{.ID}}\t{{.CPUPerc}}\t{{.MemUsage}}\t{{.PIDs}}\t{{.NetIO}}\t{{.BlockIO}}"}
	for _, line := range strings.Split(ps, "\n") {
		if id, _, ok := strings.Cut(line, "\t"); ok {
			args = append(args, id)
		}
	}
	stats, err := d.out(ctx, args...)
	if err != nil {
		return nil, err
	}
	return dockerUsage(ps, stats), nil
}

// dockerUsage joins `docker ps` lines (ID, job) with `docker stats` lines (ID, CPU %, memory, processes,
// network, disk).
func dockerUsage(ps, stats string) map[string]api.JobUsage {
	jobOf := map[string]string{}
	for _, line := range strings.Split(ps, "\n") {
		if id, job, ok := strings.Cut(strings.TrimSpace(line), "\t"); ok && job != "" {
			jobOf[id] = job
		}
	}
	usage := map[string]api.JobUsage{}
	for _, line := range strings.Split(stats, "\n") {
		f := strings.Split(strings.TrimSpace(line), "\t")
		if len(f) < 3 {
			continue
		}
		job, ok := jobOf[f[0]]
		if !ok {
			continue
		}
		cpu, _ := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(f[1]), "%"), 64)
		mem, _, _ := strings.Cut(f[2], "/")
		u := usage[job]
		u.CPUs += cpu / 100
		u.Memory += dockerSize(strings.TrimSpace(mem))
		if len(f) >= 6 {
			n, _ := strconv.Atoi(strings.TrimSpace(f[3]))
			u.Processes += n
			in, out := dockerPair(f[4])
			read, write := dockerPair(f[5])
			u.NetIn, u.NetOut, u.DiskRead, u.DiskWrite = u.NetIn+in, u.NetOut+out, u.DiskRead+read, u.DiskWrite+write
		}
		usage[job] = u
	}
	return usage
}

// dockerPair reads two sizes as Docker prints them, e.g. "1.2MB / 3kB".
func dockerPair(s string) (a, b api.Bytes) {
	x, y, _ := strings.Cut(s, "/")
	return dockerSize(strings.TrimSpace(x)), dockerSize(strings.TrimSpace(y))
}

// dockerSize reads sizes as Docker prints them, e.g. "1.5GiB" or "900kB". Unknown text is 0.
func dockerSize(s string) api.Bytes {
	units := []struct {
		suffix string
		size   float64
	}{{"KiB", 1 << 10}, {"MiB", 1 << 20}, {"GiB", 1 << 30}, {"TiB", 1 << 40},
		{"kB", 1e3}, {"KB", 1e3}, {"MB", 1e6}, {"GB", 1e9}, {"TB", 1e12}, {"B", 1}}
	for _, u := range units {
		if n, ok := strings.CutSuffix(s, u.suffix); ok {
			v, err := strconv.ParseFloat(n, 64)
			if err != nil {
				return 0
			}
			return api.Bytes(v * u.size)
		}
	}
	return 0
}

func (a *Apple) Usage(ctx context.Context) (map[string]api.JobUsage, error) {
	ls, err := a.out(ctx, "list", "--format", "json")
	if err != nil {
		return nil, err
	}
	if ls == "" || ls == "[]" {
		return nil, nil
	}
	stats, err := a.out(ctx, "stats", "--no-stream", "--format", "json")
	if err != nil || stats == "" {
		return nil, err
	}
	return appleUsage([]byte(ls), []byte(stats))
}

// appleUsage joins `container list` (each container's job label) with `container stats`.
func appleUsage(ls, stats []byte) (map[string]api.JobUsage, error) {
	var containers []struct {
		Configuration struct {
			ID     string            `json:"id"`
			Labels map[string]string `json:"labels"`
		} `json:"configuration"`
	}
	if err := json.Unmarshal(ls, &containers); err != nil {
		return nil, err
	}
	jobOf := map[string]string{}
	for _, c := range containers {
		if c.Configuration.Labels[LabelManaged] == "true" && c.Configuration.Labels[LabelJob] != "" {
			jobOf[c.Configuration.ID] = c.Configuration.Labels[LabelJob]
		}
	}
	var rows []struct {
		ID     string  `json:"id"`
		CPU    float64 `json:"cpuUtilization"`
		Memory int64   `json:"memoryUsageBytes"`
	}
	if err := json.Unmarshal(stats, &rows); err != nil {
		return nil, err
	}
	usage := map[string]api.JobUsage{}
	for _, r := range rows {
		job, ok := jobOf[r.ID]
		if !ok {
			continue
		}
		u := usage[job]
		u.CPUs += r.CPU
		u.Memory += api.Bytes(r.Memory)
		usage[job] = u
	}
	return usage, nil
}
