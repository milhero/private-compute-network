package lan

import "testing"

func TestGateway(t *testing.T) {
	const head = "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n"
	const local = "eth0\t00F01FAC\t00000000\t0001\t0\t0\t0\t00F0FFFF\t0\t0\t0\n"
	if a := gateway(head + local + "eth0\t00000000\t01F01FAC\t0003\t0\t0\t0\t00000000\t0\t0\t0\n"); a.String() != "172.31.240.1" {
		t.Errorf("got %s", a)
	}
	if a := gateway(head + local); a.IsValid() {
		t.Errorf("got %s without a default route", a)
	}
}
