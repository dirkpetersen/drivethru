package winfsp

import "testing"

func TestMSIAsset(t *testing.T) {
	var r release
	r.Assets = append(r.Assets, struct {
		Name   string `json:"name"`
		URL    string `json:"browser_download_url"`
		Digest string `json:"digest"`
	}{"winfsp-2.1.zip", downloadPrefix + "v2.1/winfsp-2.1.zip", ""}, struct {
		Name   string `json:"name"`
		URL    string `json:"browser_download_url"`
		Digest string `json:"digest"`
	}{"winfsp-2.1.25156.msi", downloadPrefix + "v2.1/winfsp-2.1.25156.msi", "sha256:ab12"})
	name, _, sum, err := msiAsset(r)
	if err != nil || name != "winfsp-2.1.25156.msi" || sum != "ab12" {
		t.Fatalf("got %q %q %v", name, sum, err)
	}
	r.Assets[1].URL = "https://evil.example/winfsp.msi"
	if _, _, _, err := msiAsset(r); err == nil {
		t.Fatal("accepted an MSI from another site")
	}
}
