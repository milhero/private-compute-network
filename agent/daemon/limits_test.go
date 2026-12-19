package daemon

import (
	"testing"

	"github.com/milhero/private-compute-network/api"
)

func TestAutomaticJobCount(t *testing.T) {
	if l := effectiveLimits(api.Limits{CPUs: 11}); l.MaxJobs != 11 || !l.AutoJobs {
		t.Fatalf("%+v", l)
	}
	if l := effectiveLimits(api.Limits{CPUs: 0.5}); l.MaxJobs != 1 || !l.AutoJobs {
		t.Fatalf("%+v", l)
	}
	if l := effectiveLimits(api.Limits{MaxJobs: 2, CPUs: 11}); l.MaxJobs != 2 || l.AutoJobs {
		t.Fatalf("a fixed number changed: %+v", l)
	}
}
