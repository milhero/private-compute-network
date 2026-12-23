package loadhist

import (
	"testing"
	"time"
)

var noon = time.Date(2027, 1, 12, 12, 0, 0, 0, time.UTC)

func TestMinuteMeans(t *testing.T) {
	h := New(time.Hour)
	h.Add("pc", noon.Add(10*time.Second), 10, 10)
	h.Add("pc", noon.Add(50*time.Second), 30, 90)
	h.Add("pc", noon.Add(65*time.Second), 50, 50)
	p := h.Points(60, noon.Add(70*time.Second))["pc"]
	if len(p) != 2 || !p[0].At.Equal(noon) || p[0].CPUPercent != 20 || p[0].BusiestPercent != 50 || !p[1].At.Equal(noon.Add(time.Minute)) || p[1].CPUPercent != 50 {
		t.Fatalf("%+v", p)
	}
}

func TestGapStaysGap(t *testing.T) {
	h := New(time.Hour)
	h.Add("pc", noon, 40, 40)
	h.Add("pc", noon.Add(12*time.Minute), 60, 60)
	p := h.Points(60, noon.Add(12*time.Minute))["pc"]
	if len(p) != 2 || !p[1].At.Equal(noon.Add(12*time.Minute)) {
		t.Fatalf("%+v", p)
	}
}

func TestWindow(t *testing.T) {
	h := New(time.Hour)
	now := noon.Add(2 * time.Hour)
	h.Add("pc", now.Add(-61*time.Minute), 10, 10)
	for i := range 10 {
		h.Add("pc", now.Add(-time.Duration(i)*time.Minute), float64(i), float64(i))
	}
	if p := h.Points(60, now)["pc"]; len(p) != 10 {
		t.Fatalf("hour: %d points", len(p))
	}
	p := h.Points(5, now)["pc"]
	if len(p) != 5 || !p[0].At.Equal(now.Add(-4*time.Minute)) {
		t.Fatalf("five minutes: %+v", p)
	}
	h.Add("mac", now.Add(-61*time.Minute), 10, 10)
	if _, ok := h.Points(60, now)["mac"]; ok {
		t.Fatal("device with only old samples still listed")
	}
}
