package daemon

import (
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
)

func near(a, b float64) bool { return a-b < 0.01 && b-a < 0.01 }

func TestRatesNeedTwoReadings(t *testing.T) {
	var c counters
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if r := c.rates(at, map[string]float64{"a": 100}); len(r) != 0 {
		t.Fatalf("first reading: %v", r)
	}
	r := c.rates(at.Add(10*time.Second), map[string]float64{"a": 600, "new": 5})
	if len(r) != 1 || !near(r["a"], 50) {
		t.Fatalf("second reading: %v", r)
	}
	if r := c.rates(at.Add(20*time.Second), map[string]float64{"a": 10}); len(r) != 0 {
		t.Fatalf("after a reset: %v", r)
	}
}

func TestCPUShares(t *testing.T) {
	before := "cpu  100 0 100 800 0 0 0 0 0 0\ncpu0 50 0 50 400 0 0 0 0 0 0\ncpu1 50 0 50 400 0 0 0 0 0 0\nprocs_running 3\n"
	after := "cpu  200 0 100 850 30 0 0 20 0 0\ncpu0 140 0 50 405 5 0 0 0 0 0\ncpu1 60 0 50 445 25 0 0 20 0 0\nprocs_running 7\n"
	a0, c0, _ := parseStat(before)
	a1, c1, runnable := parseStat(after)
	s := cpuShares(a1, a0, c1, c0)
	if runnable != 7 || !near(s[api.SensorIOWait], 15) || !near(s[api.SensorSteal], 10) || !near(s[api.SensorBusiestCore], 90) {
		t.Fatalf("%v %v", runnable, s)
	}
}

func TestParsePressure(t *testing.T) {
	some, full, ok := parsePressure("some avg10=12.50 avg60=0.14 avg300=0.04 total=1\nfull avg10=3.00 avg60=0.00 avg300=0.00 total=0\n")
	if !ok || some != 12.5 || full != 3 {
		t.Fatal(some, full, ok)
	}
	if _, _, ok := parsePressure(""); ok {
		t.Fatal("a kernel without pressure files must say nothing")
	}
}

func TestDisksAndNetworkCountOnce(t *testing.T) {
	r, w, busy := parseDiskstats(" 8 0 sda 10 0 100 0 5 0 50 0 0 1234 0\n 8 1 sda1 10 0 100 0 5 0 50 0 0 1234 0\n 7 0 loop0 1 0 9 0 0 0 0 0 0 1 0\n", map[string]bool{"sda": true})
	if r != 51200 || w != 25600 || len(busy) != 1 || busy["disk sda"] != 1234 {
		t.Fatal(r, w, busy)
	}
	in, out := parseNetDev("Inter-| Receive\n face |bytes\n    lo: 9 0 0 0 0 0 0 0 9 0\n  eth0: 100 0 0 0 0 0 0 0 200 0\ndocker0: 7 0 0 0 0 0 0 0 7 0\n")
	if in != 100 || out != 200 {
		t.Fatal(in, out)
	}
	in, out = parseNetstat("Name Mtu Network Address Ipkts Ierrs Ibytes Opkts Oerrs Obytes Coll\nlo0 16384 <Link#1> 8 0 99 8 0 99 0\nen0 1500 <Link#4> aa:bb 8 0 300 8 0 400 0\nen0 1500 192.168.1 192.168.1.2 8 - 300 8 - 400 -\n")
	if in != 300 || out != 400 {
		t.Fatal(in, out)
	}
}

func TestParseNvidia(t *testing.T) {
	v := parseNvidia("12, 1843, 51, 32.16, 240\n80, 100, 60, [N/A], 1900\n")
	if v[api.SensorGPU] != 80 || v[api.SensorGPUTemp] != 60 || v[api.SensorGPUMemUsed] != 1943*float64(api.MiB) || v[api.SensorGPUWatts] != 32.16 {
		t.Fatal(v)
	}
}

func TestMacTools(t *testing.T) {
	if v := parseSpeedLimit("Note: No thermal warning level has been recorded\n"); v != 100 {
		t.Fatal(v)
	}
	if v := parseSpeedLimit("CPU Power notify\n\tCPU_Scheduler_Limit \t= 100\n\tCPU_Speed_Limit \t= 62\n"); v != 62 {
		t.Fatal(v)
	}
	if v, ok := parseSwapUsage("total = 6144.00M  used = 5000.75M  free = 1143.25M  (encrypted)"); !ok || v != 5000.75*float64(api.MiB) {
		t.Fatal(v, ok)
	}
	if v, ok := parseDeviceUtilization(`"PerformanceStatistics" = {"Device Utilization %"=26,"x"=1}`); !ok || v != 26 {
		t.Fatal(v, ok)
	}
}
