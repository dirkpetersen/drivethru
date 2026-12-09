// Package winfsp finds WinFsp, which Windows needs to show a drive, and
// installs the newest release from GitHub when the user agrees.
package winfsp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const latestURL = "https://api.github.com/repos/winfsp/winfsp/releases/latest"

// downloadPrefix is the only place an MSI is fetched from.
const downloadPrefix = "https://github.com/winfsp/winfsp/releases/download/"

type release struct {
	TagName string `json:"tag_name"`
	Assets  []struct {
		Name   string `json:"name"`
		URL    string `json:"browser_download_url"`
		Digest string `json:"digest"` // "sha256:<hex>"
	} `json:"assets"`
}

// msiAsset picks the MSI of a release and checks where it comes from.
func msiAsset(r release) (name, url, sum string, err error) {
	for _, a := range r.Assets {
		if strings.HasSuffix(strings.ToLower(a.Name), ".msi") {
			if !strings.HasPrefix(a.URL, downloadPrefix) {
				return "", "", "", fmt.Errorf("unexpected WinFsp download address %q", a.URL)
			}
			return a.Name, a.URL, strings.TrimPrefix(a.Digest, "sha256:"), nil
		}
	}
	return "", "", "", fmt.Errorf("WinFsp release %s has no MSI file", r.TagName)
}

// Download saves the newest WinFsp MSI in dir and returns its path. When
// GitHub publishes a SHA-256 digest for the file, the download must match it.
func Download(ctx context.Context, dir string) (string, error) {
	var r release
	if err := getJSON(ctx, latestURL, &r); err != nil {
		return "", fmt.Errorf("finding the newest WinFsp: %w", err)
	}
	name, url, sum, err := msiAsset(r)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("downloading WinFsp: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("downloading WinFsp: %s", resp.Status)
	}
	path := filepath.Join(dir, filepath.Base(name))
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), resp.Body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(path)
		return "", fmt.Errorf("downloading WinFsp: %w", err)
	}
	if sum != "" && !strings.EqualFold(sum, hex.EncodeToString(h.Sum(nil))) {
		os.Remove(path)
		return "", fmt.Errorf("the WinFsp download is damaged (checksum does not match)")
	}
	return path, nil
}

func getJSON(ctx context.Context, url string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s", resp.Status)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(v)
}
