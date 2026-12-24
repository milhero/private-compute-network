package daemon

import "testing"

func TestParseIostatCPU(t *testing.T) {
	const head = "      cpu    load average\n us sy id   1m   5m   15m\n  6  4 90  3.73 3.55 3.79\n"
	if got, ok := parseIostatCPU([]byte(head + " 20  4 76  3.73 3.55 3.79\n")); !ok || got != 24 {
		t.Fatalf("got %v %v", got, ok)
	}
	// Some languages write the load average with a comma; full columns run up to 100.
	if got, ok := parseIostatCPU([]byte(head + " 91  9  0  12,73 3,55 3,79\n")); !ok || got != 100 {
		t.Fatalf("full: %v %v", got, ok)
	}
	for _, bad := range []string{"", head, "iostat: error\n", head + "x y z\n"} {
		if got, ok := parseIostatCPU([]byte(bad)); ok {
			t.Fatalf("%q gave %v", bad, got)
		}
	}
}

const vmStat = `Mach Virtual Memory Statistics: (page size of 16384 bytes)
Pages free:                                1000.
Pages active:                            250000.
Pages inactive:                            2000.
Pages speculative:                          500.
Pages throttled:                              0.
Pages wired down:                         90000.
`

func TestParseVMStat(t *testing.T) {
	free, ok := parseVMStat([]byte(vmStat))
	if !ok || free != 57344000 {
		t.Fatalf("%d %v", free, ok)
	}
	// Files kept in memory make way at once; without them a Mac always looks full.
	cached := vmStat + "Pages purgeable:                           10000.\nFile-backed pages:                        90000.\nAnonymous pages:                         162500.\n"
	if free, ok := parseVMStat([]byte(cached)); !ok || free != 101000*16384 {
		t.Fatalf("with cached files: %d %v", free, ok)
	}
	if _, ok := parseVMStat([]byte("nothing here\n")); ok {
		t.Fatal("garbage parsed")
	}
}
