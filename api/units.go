package api

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// Bytes is a size in bytes that reads and writes human units such as "512M" or "4G".
type Bytes int64

const (
	KiB Bytes = 1 << 10
	MiB Bytes = 1 << 20
	GiB Bytes = 1 << 30
)

// ParseBytes accepts a plain integer or a number followed by K, M, G or T (binary units).
func ParseBytes(s string) (Bytes, error) {
	s = strings.TrimSpace(strings.ToUpper(s))
	s = strings.TrimSuffix(strings.TrimSuffix(s, "B"), "I")
	if s == "" {
		return 0, fmt.Errorf("empty size")
	}
	mult := Bytes(1)
	switch s[len(s)-1] {
	case 'K':
		mult = KiB
	case 'M':
		mult = MiB
	case 'G':
		mult = GiB
	case 'T':
		mult = GiB << 10
	}
	if mult != 1 {
		s = s[:len(s)-1]
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f < 0 {
		return 0, fmt.Errorf("invalid size %q", s)
	}
	return Bytes(f * float64(mult)), nil
}

// Set and Type let a size be a command line flag.
func (b *Bytes) Set(s string) error {
	v, err := ParseBytes(s)
	if err != nil {
		return err
	}
	*b = v
	return nil
}

func (b *Bytes) Type() string { return "size" }

func (b Bytes) String() string {
	switch {
	case b >= GiB && b%GiB == 0:
		return strconv.FormatInt(int64(b/GiB), 10) + "G"
	case b >= MiB && b%MiB == 0:
		return strconv.FormatInt(int64(b/MiB), 10) + "M"
	default:
		return strconv.FormatInt(int64(b), 10)
	}
}

// Human formats b for people, e.g. "3.2 GiB".
func (b Bytes) Human() string {
	switch {
	case b >= GiB:
		return strconv.FormatFloat(float64(b)/float64(GiB), 'f', 1, 64) + " GiB"
	case b >= MiB:
		return strconv.FormatFloat(float64(b)/float64(MiB), 'f', 1, 64) + " MiB"
	default:
		return strconv.FormatInt(int64(b), 10) + " B"
	}
}

func (b *Bytes) UnmarshalYAML(n *yaml.Node) error {
	v, err := ParseBytes(n.Value)
	if err != nil {
		return err
	}
	*b = v
	return nil
}

// MarshalYAML writes sizes the way people write them, e.g. "20G".
func (b Bytes) MarshalYAML() (any, error) { return b.String(), nil }

// Sizes travel as plain integers on the wire.
func (b Bytes) MarshalJSON() ([]byte, error) { return json.Marshal(int64(b)) }

func (b *Bytes) UnmarshalJSON(data []byte) error {
	var n int64
	if err := json.Unmarshal(data, &n); err == nil {
		*b = Bytes(n)
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	v, err := ParseBytes(s)
	*b = v
	return err
}

// Duration is a time.Duration that reads Go duration strings such as "30m".
type Duration time.Duration

func (d Duration) D() time.Duration { return time.Duration(d) }

func (d Duration) String() string { return time.Duration(d).String() }

func (d *Duration) UnmarshalYAML(n *yaml.Node) error {
	v, err := ParseDuration(n.Value)
	if err != nil {
		return err
	}
	*d = Duration(v)
	return nil
}

// ParseDuration reads what time.ParseDuration does, and days in front of it, such as "7d" or "1d12h".
func ParseDuration(s string) (time.Duration, error) {
	var days int
	rest := s
	if n, after, ok := strings.Cut(s, "d"); ok {
		var err error
		if days, err = strconv.Atoi(n); err != nil || days < 0 || days > 10000 {
			return 0, fmt.Errorf("invalid duration %q", s)
		}
		if rest = after; rest == "" {
			rest = "0"
		}
	}
	v, err := time.ParseDuration(rest)
	if err != nil {
		return 0, fmt.Errorf("invalid duration %q", s)
	}
	return time.Duration(days)*24*time.Hour + v, nil
}

// MarshalYAML writes durations as Go duration strings.
func (d Duration) MarshalYAML() (any, error) { return d.String(), nil }

// Durations travel as strings on the wire so they stay readable in --json output.
func (d Duration) MarshalJSON() ([]byte, error) { return json.Marshal(time.Duration(d).String()) }

func (d *Duration) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return err
	}
	*d = Duration(v)
	return nil
}
