package prompt

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// Enrollment is what a device needs to join a hub.
type Enrollment struct{ Hub, Name, Code, CA string }

// Complete asks for the parts that are missing. Without a Prompter it names them.
func (e *Enrollment) Complete(ctx context.Context, p Prompter, command string) error {
	fields := []struct {
		value *string
		flag  string
		q     Question
	}{
		{&e.Hub, "--hub", Question{Label: "Hub address", Hint: "e.g. https://10.86.0.1:7443", Check: func(s string) error {
			if u, err := url.Parse(s); err != nil || u.Scheme != "https" || u.Host == "" {
				return errors.New("write it like https://10.86.0.1:7443")
			}
			return nil
		}}},
		{&e.Name, "--name", Question{Label: "Device name", Hint: "the one given to pcn-hub code"}},
		{&e.Code, "--code", Question{Label: "One-time code", Hint: "printed by pcn-hub code"}},
		{&e.CA, "--ca", Question{Label: "CA fingerprint", Hint: "sha256:..., printed by pcn-hub code", Check: func(s string) error {
			if !strings.HasPrefix(s, "sha256:") {
				return errors.New("it starts with sha256:")
			}
			return nil
		}}},
	}
	var missing []string
	for _, f := range fields {
		if *f.value != "" {
			continue
		}
		if p == nil {
			missing = append(missing, f.flag)
			continue
		}
		v, err := p.Ask(ctx, f.q)
		if err != nil {
			return err
		}
		*f.value = v
	}
	if len(missing) > 0 {
		return fmt.Errorf("%s missing; on the hub, pcn-hub code prints the whole command: %s --hub URL --name NAME --code CODE --ca FINGERPRINT", strings.Join(missing, ", "), command)
	}
	return nil
}
