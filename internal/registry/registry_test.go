package registry

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type transport func(*http.Request) *http.Response

func (t transport) RoundTrip(r *http.Request) (*http.Response, error) {
	res := t(r)
	res.Request = r
	if res.Body == nil {
		res.Body = io.NopCloser(strings.NewReader(""))
	}
	return res, nil
}

func answer(code int, header ...string) *http.Response {
	h := http.Header{}
	for i := 0; i < len(header); i += 2 {
		h.Set(header[i], header[i+1])
	}
	return &http.Response{StatusCode: code, Status: http.StatusText(code), Header: h}
}

var digest = "sha256:" + strings.Repeat("a", 64)

func client(t transport) *Client {
	return &Client{HTTP: &http.Client{Transport: t, CheckRedirect: defaultHTTP.CheckRedirect}}
}

func TestDigestWithAnAnonymousToken(t *testing.T) {
	var asked []string
	c := client(func(r *http.Request) *http.Response {
		asked = append(asked, r.Method+" "+r.URL.String())
		if r.URL.Host == "auth.docker.io" {
			if r.Header.Get("Authorization") != "" {
				t.Error("sent a login")
			}
			res := answer(200)
			res.Body = io.NopCloser(strings.NewReader(`{"token":"anybody"}`))
			return res
		}
		if r.Header.Get("Authorization") != "Bearer anybody" {
			return answer(401, "WWW-Authenticate", `Bearer realm="https://auth.docker.io/token",service="registry.docker.io",scope="repository:else:push"`)
		}
		return answer(200, "Docker-Content-Digest", digest)
	})
	got, err := c.Digest(context.Background(), "node:22")
	if err != nil || got != digest {
		t.Fatalf("%q %v", got, err)
	}
	want := []string{
		"HEAD https://registry-1.docker.io/v2/library/node/manifests/22",
		"GET https://auth.docker.io/token?scope=repository%3Alibrary%2Fnode%3Apull&service=registry.docker.io",
		"HEAD https://registry-1.docker.io/v2/library/node/manifests/22",
	}
	if strings.Join(asked, "\n") != strings.Join(want, "\n") {
		t.Errorf("asked\n%s", strings.Join(asked, "\n"))
	}
}

func TestDigestRefused(t *testing.T) {
	bearer := func(realm string) *http.Response { return answer(401, "WWW-Authenticate", `Bearer realm="`+realm+`"`) }
	for name, c := range map[string]struct {
		answer    *http.Response
		notPublic bool
	}{
		"missing":               {answer(404), true},
		"forbidden":             {answer(403), true},
		"wants a password":      {answer(401, "WWW-Authenticate", "Basic realm=x"), true},
		"too many questions":    {answer(429), false},
		"another image":         {answer(200, "Docker-Content-Digest", "sha256:"+strings.Repeat("b", 64)), false},
		"token at home":         {bearer("https://192.168.1.1/token"), false},
		"token without tls":     {bearer("http://auth.example.com/token"), false},
		"token at a local name": {bearer("https://router.lan/token"), false},
		"token at a port":       {bearer("https://auth.example.com:8443/token"), false},
		"redirect home":         {answer(302, "Location", "https://nas.local/x"), false},
	} {
		n := 0
		_, err := client(func(*http.Request) *http.Response { n++; return c.answer }).Digest(context.Background(), "ghcr.io/x/y@"+digest)
		if err == nil || errors.Is(err, ErrNotPublic) != c.notPublic {
			t.Errorf("%s: %v", name, err)
		}
		if n != 1 {
			t.Errorf("%s: %d requests", name, n)
		}
	}
}
