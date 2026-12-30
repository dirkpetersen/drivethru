// Package release finds the newest release of a GitHub project and downloads
// its files. It takes files only from that project's own release page and
// only when they match the SHA-256 digest that GitHub publishes.
package release

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Variables so tests can use their own server.
var (
	apiURL      = "https://api.github.com/repos/"
	downloadURL = "https://github.com/"
)

// Release is the newest release of a project.
type Release struct {
	Repo   string  `json:"-"` // owner/name
	Tag    string  `json:"tag_name"`
	Assets []Asset `json:"assets"`
}

// Asset is a file of a release.
type Asset struct {
	Name   string `json:"name"`
	URL    string `json:"browser_download_url"`
	Digest string `json:"digest"` // "sha256:<hex>"
}

// Latest asks GitHub for the newest release of repo (owner/name).
func Latest(ctx context.Context, repo string) (Release, error) {
	r := Release{Repo: repo}
	resp, err := get(ctx, apiURL+repo+"/releases/latest", "application/vnd.github+json")
	if err != nil {
		return r, err
	}
	defer resp.Body.Close()
	return r, json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&r)
}

func get(ctx context.Context, url, accept string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, errors.New(resp.Status)
	}
	return resp, nil
}

// Download saves the first file whose name match accepts in dir and returns
// its path. A file that is already there and has the right checksum is not
// downloaded again.
func (r Release) Download(ctx context.Context, dir string, match func(name string) bool) (string, error) {
	for _, a := range r.Assets {
		if match(a.Name) {
			return r.download(ctx, dir, a)
		}
	}
	return "", fmt.Errorf("release %s of %s has no file for this computer", r.Tag, r.Repo)
}

func (r Release) download(ctx context.Context, dir string, a Asset) (string, error) {
	if !strings.HasPrefix(a.URL, downloadURL+r.Repo+"/releases/download/") {
		return "", fmt.Errorf("unexpected download address %q", a.URL)
	}
	sum, ok := strings.CutPrefix(a.Digest, "sha256:")
	if !ok || len(sum) != 2*sha256.Size {
		return "", fmt.Errorf("GitHub has no checksum for %s", a.Name)
	}
	path := filepath.Join(dir, filepath.Base(a.Name))
	if have(path, sum) {
		return path, nil
	}
	resp, err := get(ctx, a.URL, "application/octet-stream")
	if err != nil {
		return "", fmt.Errorf("downloading %s: %w", a.Name, err)
	}
	defer resp.Body.Close()
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), resp.Body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && !strings.EqualFold(sum, hex.EncodeToString(h.Sum(nil))) {
		err = errors.New("the file is damaged (checksum does not match)")
	}
	if err != nil {
		os.Remove(path)
		return "", fmt.Errorf("downloading %s: %w", a.Name, err)
	}
	return path, nil
}

// have reports whether the file path has the SHA-256 checksum sum.
func have(path, sum string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, f)
	return err == nil && strings.EqualFold(sum, hex.EncodeToString(h.Sum(nil)))
}

// Newer reports whether the release tag is newer than the version current.
// A build after a release (v1.2.0-3-gabc, v1.2.0-dirty) counts as that
// release; without a version number nothing is newer.
func Newer(tag, current string) bool {
	t, ok1 := numbers(tag)
	c, ok2 := numbers(current)
	if !ok1 || !ok2 {
		return false
	}
	for i := range t {
		if t[i] != c[i] {
			return t[i] > c[i]
		}
	}
	return false
}

func numbers(v string) (n [3]int, ok bool) {
	v, ok = strings.CutPrefix(v, "v")
	v, _, _ = strings.Cut(v, "-")
	parts := strings.Split(v, ".")
	if !ok || len(parts) > 3 {
		return n, false
	}
	for i, p := range parts {
		var err error
		if n[i], err = strconv.Atoi(p); err != nil {
			return n, false
		}
	}
	return n, true
}
