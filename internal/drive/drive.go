// Package drive holds DriveThru's one drive: its settings file, its SSH host
// entry and the rclone mount.
package drive

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/dirkpetersen/drivethru/internal/sshconfig"
)

// Drive is the one drive DriveThru connects.
type Drive struct {
	Host    string `json:"host"`              // SSH server, e.g. login.example.edu
	User    string `json:"user,omitempty"`    // "" means ask at sign-in
	Port    int    `json:"port,omitempty"`    // 0 means 22
	Jump    string `json:"jump,omitempty"`    // bastion in ProxyJump form, e.g. "me@bastion.example.edu"
	Service string `json:"service,omitempty"` // server part of \\service\share; "" means the host's first label
	Root    string `json:"root,omitempty"`    // remote folder; "" means the home folder
	Letter  string `json:"letter,omitempty"`  // Windows drive letter; "" means T
	Alias   string `json:"alias,omitempty"`   // SSH config alias DriveThru uses for Host
}

// Dir is DriveThru's settings folder.
func Dir() (string, error) {
	d, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "DriveThru"), nil
}

func file() (string, error) {
	d, err := Dir()
	return filepath.Join(d, "drive.json"), err
}

// ErrNotSet means there is no drive yet.
var ErrNotSet = errors.New("no drive set up yet")

// Load reads the drive settings.
func Load() (Drive, error) {
	var d Drive
	p, err := file()
	if err != nil {
		return d, err
	}
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return d, ErrNotSet
	}
	if err != nil {
		return d, err
	}
	if err := json.Unmarshal(b, &d); err != nil {
		return d, fmt.Errorf("reading %s: %w", p, err)
	}
	if d.Host == "" || d.Alias == "" {
		return d, ErrNotSet
	}
	return d, nil
}

// Save writes the drive settings (0600, folder 0700).
func Save(d Drive) error {
	p, err := file()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(d, "", "  ")
	return sshconfig.AtomicWrite(p, append(b, '\n'))
}

// Clean trims the fields and checks them. It fills nothing in.
func (d *Drive) Clean() error {
	d.Host = strings.TrimSpace(d.Host)
	d.User = strings.TrimSpace(d.User)
	d.Jump = strings.TrimSpace(d.Jump)
	d.Service = strings.Trim(strings.TrimSpace(d.Service), `\/`)
	d.Root = strings.TrimSpace(d.Root)
	d.Letter = strings.ToUpper(strings.TrimRight(strings.TrimSpace(d.Letter), `:\`))
	if d.Host == "" {
		return errors.New("the server name is empty")
	}
	if strings.ContainsAny(d.Host+d.User+d.Jump, " \t\r\n\"'\\") {
		return errors.New("server, user name and bastion may not contain spaces, quotes or backslashes")
	}
	if strings.ContainsAny(d.Service, `\/:*?"<>| `) {
		return errors.New(`the service name may not contain \ / : * ? " < > | or spaces`)
	}
	if strings.ContainsAny(d.Root, "\r\n\x00") {
		return errors.New("the folder may not contain line breaks")
	}
	if d.Letter != "" && (len(d.Letter) != 1 || d.Letter[0] < 'D' || d.Letter[0] > 'Z') {
		return errors.New("the drive letter must be one letter from D to Z")
	}
	return nil
}

// ServiceName is Service, or the first label of Host ("login" for
// login.example.edu) when Service is empty.
func (d Drive) ServiceName() string {
	if d.Service != "" {
		return d.Service
	}
	h, _, _ := strings.Cut(d.Host, ".")
	return h
}

// ShareName is the last folder of Root, or "home" for the home folder.
func (d Drive) ShareName() string {
	r := strings.TrimRight(d.Root, "/")
	if r == "" || r == "~" {
		return "home"
	}
	return path.Base(r)
}

// UNC is the network path Windows shows, \\service\share.
func (d Drive) UNC() string { return `\\` + d.ServiceName() + `\` + d.ShareName() }

// MountPoint is where the drive appears: "T:" on Windows,
// /Volumes/<service> on macOS when that folder can be made, else
// ~/<service>.
func (d Drive) MountPoint() (string, error) {
	switch runtime.GOOS {
	case "windows":
		l := d.Letter
		if l == "" {
			l = "T"
		}
		return l + ":", nil
	case "darwin":
		p := filepath.Join("/Volumes", d.ServiceName())
		if err := os.MkdirAll(p, 0o700); err == nil {
			return p, nil
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	p := filepath.Join(home, d.ServiceName())
	return p, os.MkdirAll(p, 0o700)
}

// SetupSSH writes the SSH host entry for d to DriveThru's own file in
// ~/.ssh/config.d and returns d with Alias set. A host the user already has
// an entry for keeps the user's alias and entry.
func SetupSSH(p sshconfig.Paths, d Drive) (Drive, error) {
	a, ours, ok, err := sshconfig.AliasSource(p, d.Host)
	if err != nil {
		return d, err
	}
	if ok && !ours && d.Jump == "" && d.Port == 0 {
		d.Alias = a
		return d, nil
	}
	alias := d.Alias
	if ok && ours {
		alias = a
	}
	if alias == "" {
		var err error
		if alias, err = sshconfig.UniqueAlias(p, "drivethru-"+strings.ToLower(d.ServiceName())); err != nil {
			return d, err
		}
	}
	h := sshconfig.Host{Alias: alias, HostName: d.Host, User: d.User, Port: d.Port, ProxyJump: d.Jump}
	if _, err := sshconfig.PutDrivethruHost(p, h, runtime.GOOS); err != nil {
		return d, err
	}
	// The Include makes "ssh <alias>" in a terminal work the same way.
	if _, err := sshconfig.EnsureInclude(p, time.Now()); err != nil {
		return d, err
	}
	d.Alias = alias
	return d, nil
}
