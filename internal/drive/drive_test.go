package drive

import (
	"testing"

	"github.com/rclone/rclone/cmd/mountlib"
	"github.com/rclone/rclone/fs/config/configstruct"
	"github.com/rclone/rclone/vfs/vfscommon"
)

func TestNames(t *testing.T) {
	for _, c := range []struct {
		d   Drive
		unc string
	}{
		{Drive{Host: "login.example.edu"}, `\\login\home`},
		{Drive{Host: "login.example.edu", Service: "hpc", Root: "/projects/mylab/"}, `\\hpc\mylab`},
		{Drive{Host: "h", Root: "~"}, `\\h\home`},
	} {
		if got := c.d.UNC(); got != c.unc {
			t.Errorf("%+v: UNC %q, want %q", c.d, got, c.unc)
		}
	}
}

func TestClean(t *testing.T) {
	d := Drive{Host: " login.example.edu ", Letter: "t:", Service: `\\hpc\`}
	if err := d.Clean(); err != nil || d.Letter != "T" || d.Service != "hpc" || d.Host != "login.example.edu" {
		t.Fatalf("%+v %v", d, err)
	}
	for _, bad := range []Drive{{}, {Host: "a b"}, {Host: "h", Letter: "C"}, {Host: "h", Letter: "TT"}, {Host: "h", Service: "a/b"}, {Host: "h", Jump: `x"y`}} {
		if err := bad.Clean(); err == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
}

// The settings must parse with rclone's own option types.
func TestSettingsParse(t *testing.T) {
	var v vfscommon.Options
	if err := configstruct.Set(defaults(vfscommon.OptionsInfo, vfsSettings), &v); err != nil {
		t.Fatal(err)
	}
	if v.CacheMode != vfscommon.CacheModeFull || !v.FastFingerprint || v.CacheMaxSize != 10<<30 {
		t.Fatalf("%+v", v)
	}
	var m mountlib.Options
	if err := configstruct.Set(defaults(mountlib.OptionsInfo, map[string]string{"volname": `\\a\b`, "network_mode": "true"}), &m); err != nil || !m.NetworkMode || m.VolumeName != `\\a\b` {
		t.Fatalf("%+v %v", m, err)
	}
}
