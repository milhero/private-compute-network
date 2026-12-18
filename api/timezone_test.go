package api

import "testing"

func TestValidTimeZone(t *testing.T) {
	for _, ok := range []string{"UTC", "Europe/Berlin", "America/Argentina/Buenos_Aires", "Etc/GMT+1"} {
		if !ValidTimeZone(ok) {
			t.Errorf("%q rejected", ok)
		}
	}
	for _, bad := range []string{"", "/etc/localtime", "../x", "Europe/../x", "a b", "Europe//Berlin", "Europe/Berlin\n"} {
		if ValidTimeZone(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestTimeZoneIsChecked(t *testing.T) {
	s := JobSpec{Name: "t", Kind: KindTest, Toolbox: "base", Run: "true", TimeZone: "../etc"}
	s.ApplyDefaults()
	if err := s.Validate(); err == nil {
		t.Fatal("bad time zone accepted")
	}
}
