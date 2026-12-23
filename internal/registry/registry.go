// Package registry asks image registries what they hand out to everybody. It never logs in.
package registry

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/milhero/private-compute-network/api"
)

// ErrNotPublic means that the registry does not give the image to somebody without a login. Registries
// do not say whether it exists.
var ErrNotPublic = errors.New("not a public image, or it does not exist")

// ErrBusy means that the registry counts too many requests from this address.
var ErrBusy = errors.New("the registry gets too many requests from this address, try again in an hour")

// Client asks registries. The zero value is ready to use.
type Client struct {
	// HTTP replaces the default client in tests.
	HTTP *http.Client
}

var defaultHTTP = &http.Client{
	Timeout: 30 * time.Second,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		return checkURL(req.URL)
	},
}

// checkURL keeps an answer of a registry from sending this device to a host on its own network.
func checkURL(u *url.URL) error {
	if u.Scheme != "https" {
		return fmt.Errorf("%s is not https", u.Redacted())
	}
	if p := u.Port(); p != "" && p != "443" {
		return fmt.Errorf("%s has a port of its own", u.Redacted())
	}
	return api.CheckRegistryHost(strings.ToLower(u.Hostname()))
}

// Digest returns the digest that the registry has for an image, given as name:tag or name@digest. It is
// ErrNotPublic if the registry wants a login. Asking does not count as a pull at Docker Hub.
func (c *Client) Digest(ctx context.Context, ref string) (string, error) {
	host, path, _ := strings.Cut(api.ImageRepository(ref), "/")
	if host == "docker.io" {
		host = "registry-1.docker.io"
	}
	version := "latest"
	name, digest, byDigest := strings.Cut(ref, "@")
	if i := strings.LastIndex(name, ":"); i > strings.LastIndex(name, "/") {
		version = name[i+1:]
	}
	if byDigest {
		version = digest
	}
	manifest := &url.URL{Scheme: "https", Host: host, Path: "/v2/" + path + "/manifests/" + version}
	res, err := c.head(ctx, manifest, "")
	if err == nil && res.StatusCode == http.StatusUnauthorized {
		var token string
		if token, err = c.token(ctx, res.Header.Get("WWW-Authenticate"), path); err == nil {
			res, err = c.head(ctx, manifest, token)
		}
	}
	if err != nil {
		return "", err
	}
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
		return "", ErrNotPublic
	case http.StatusTooManyRequests:
		return "", ErrBusy
	default:
		return "", fmt.Errorf("%s answers %s", host, res.Status)
	}
	got := res.Header.Get("Docker-Content-Digest")
	if byDigest && got != "" && got != digest {
		return "", fmt.Errorf("%s answers with another image", host)
	}
	if got = cmp.Or(got, digest); !api.ValidImageDigest(got) {
		return "", fmt.Errorf("%s names no digest", host)
	}
	return got, nil
}

func (c *Client) do(req *http.Request) (*http.Response, error) {
	if err := checkURL(req.URL); err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "pcn")
	return cmp.Or(c.HTTP, defaultHTTP).Do(req)
}

func (c *Client) head(ctx context.Context, u *url.URL, token string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, u.String(), nil)
	if err != nil {
		return nil, err
	}
	for _, t := range []string{
		"application/vnd.oci.image.index.v1+json", "application/vnd.docker.distribution.manifest.list.v2+json",
		"application/vnd.oci.image.manifest.v1+json", "application/vnd.docker.distribution.manifest.v2+json",
	} {
		req.Header.Add("Accept", t)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := c.do(req)
	if err == nil {
		res.Body.Close()
	}
	return res, err
}

var challengeParam = regexp.MustCompile(`(\w+)="([^"]*)"`)

// token gets the token that registries give to anybody for reading public images.
func (c *Client) token(ctx context.Context, challenge, path string) (string, error) {
	scheme, params, _ := strings.Cut(challenge, " ")
	if !strings.EqualFold(scheme, "Bearer") {
		return "", ErrNotPublic
	}
	q := url.Values{"scope": {"repository:" + path + ":pull"}}
	var realm string
	for _, m := range challengeParam.FindAllStringSubmatch(params, -1) {
		switch strings.ToLower(m[1]) {
		case "realm":
			realm = m[2]
		case "service":
			q.Set("service", m[2])
		}
	}
	u, err := url.Parse(realm)
	if err != nil {
		return "", err
	}
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	res, err := c.do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusOK:
	case res.StatusCode == http.StatusTooManyRequests:
		return "", ErrBusy
	case res.StatusCode >= 400 && res.StatusCode < 500:
		return "", ErrNotPublic
	default:
		return "", fmt.Errorf("%s answers %s", u.Host, res.Status)
	}
	var answer struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&answer); err != nil {
		return "", fmt.Errorf("token from %s: %w", u.Host, err)
	}
	return cmp.Or(answer.Token, answer.AccessToken), nil
}
