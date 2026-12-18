package daemon

import "testing"

func TestParsePSCPU(t *testing.T) {
	if got := parsePSCPU([]byte("12.5\n 3.0\n0.0\n"), 4); got != 3.875 {
		t.Fatalf("got %v", got)
	}
	if got := parsePSCPU([]byte("250\n250\n"), 4); got != 100 {
		t.Fatalf("over 100: %v", got)
	}
	if got := parsePSCPU([]byte("1,5\nx\n"), 0); got != 0 {
		t.Fatalf("garbage: %v", got)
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
	if _, ok := parseVMStat([]byte("nothing here\n")); ok {
		t.Fatal("garbage parsed")
	}
}
