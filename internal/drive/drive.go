// Package drive holds DriveThru's one drive: its settings file, the SSH host
// entries of its services and the rclone mount. Each service is a folder on
// an SSH server and shows up as a folder of the drive.
package drive

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/dirkpetersen/drivethru/internal/sshconfig"
)

// Drive is the one drive DriveThru connects.
type Drive struct {
	Letter   string      `json:"letter,omitempty"`    // Windows drive letter; "" means T
	MacMount string      `json:"mac_mount,omitempty"` // MacFUSE or MacNFS; "" means the user was not asked yet, and NFS
	Services []Service   `json:"services"`
	Cache    CacheLimits `json:"cache,omitzero"`
	CacheDir string      `json:"cache_dir,omitempty"` // "" means cacheHome
	// OldCacheDir was the cache folder before. Uploads can still wait there.
	OldCacheDir string `json:"old_cache_dir,omitempty"`
	// Account is the user name on every server (Enterprise edition), as the
	// user typed it. "" means not asked, or that the computer knows it.
	Account string `json:"account,omitempty"`
	// For S3, from the options of the organization: the address that new
	// profiles start with, and the only servers to use (none: any).
	S3Endpoint string   `json:"s3_endpoint,omitempty"`
	S3Allow    []string `json:"s3_allow,omitempty"`
	// UploadLimit is the fastest that uploads go, in bytes per second; 0 means
	// no limit. See ParseSpeed.
	UploadLimit int64 `json:"upload_limit,omitempty"`
}

// Service is one folder on an SSH server, shown as the folder Name of the drive.
type Service struct {
	Name  string `json:"name"`            // folder name in the drive
	Host  string `json:"host"`            // SSH server, e.g. login.example.edu
	User  string `json:"user,omitempty"`  // "" means ask at sign-in
	Port  int    `json:"port,omitempty"`  // 0 means 22
	Jump  string `json:"jump,omitempty"`  // bastion in ProxyJump form, e.g. "me@bastion.example.edu"
	Root  string `json:"root,omitempty"`  // remote folder; "" means the home folder
	Alias string `json:"alias,omitempty"` // SSH config alias DriveThru uses for Host

	// A bucket has these and Name and Root, and nothing for SSH.
	Bucket  string `json:"bucket,omitempty"`
	Profile string `json:"profile,omitempty"` // in ~/.aws, with the keys
}

// UNC is the network path Windows shows for the drive. Windows needs a
// share name after the server name; Explorer shows it first: DriveThru (\\rclone).
const UNC = `\\rclone\DriveThru`

// OldUNC is what it was up to v1.2.3. Users may still have such paths.
const OldUNC = `\\sshfs\DriveThru`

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

// ErrNotSet means there is no service yet.
var ErrNotSet = errors.New("no drive set up yet")

// Load reads the drive settings.
func Load() (Drive, error) {
	p, err := file()
	if err != nil {
		return Drive{}, err
	}
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return Drive{}, ErrNotSet
	}
	if err != nil {
		return Drive{}, err
	}
	d, err := parse(b)
	if err != nil {
		return d, fmt.Errorf("reading %s: %w", p, err)
	}
	if len(d.Services) == 0 {
		return d, ErrNotSet
	}
	return d, nil
}

// parse reads the settings file. Up to v0.0.1 it held one service, with its
// fields at the top level and its name under "service".
func parse(b []byte) (Drive, error) {
	var f struct {
		Drive
		Service
		OldName string `json:"service"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return Drive{}, err
	}
	d := f.Drive
	if len(d.Services) == 0 && f.Host != "" && f.Alias != "" {
		s := f.Service
		s.Name = f.OldName
		if s.Name == "" {
			s.Name = DefaultName(s.Host)
		}
		d.Services = []Service{s}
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

// DefaultName is the first label of host ("login" for login.example.edu).
func DefaultName(host string) string {
	h, _, _ := strings.Cut(strings.TrimSpace(host), ".")
	return h
}

// CleanLetter checks a drive letter as typed ("t:") and returns it as "T".
func CleanLetter(l string) (string, error) {
	l = strings.ToUpper(strings.TrimRight(strings.TrimSpace(l), `:\`))
	if l != "" && (len(l) != 1 || l[0] < 'D' || l[0] > 'Z') {
		return "", errors.New("the drive letter must be one letter from D to Z")
	}
	return l, nil
}

// Clean trims the fields and checks them. An empty name becomes the default.
func (s *Service) Clean() error {
	s.Host = strings.TrimSpace(s.Host)
	s.User = strings.TrimSpace(s.User)
	s.Jump = strings.TrimSpace(s.Jump)
	s.Name = strings.Trim(strings.TrimSpace(s.Name), `\/`)
	s.Root = strings.TrimSpace(s.Root)
	if s.S3() {
		if err := s.cleanBucket(); err != nil {
			return err
		}
	} else if s.Host == "" {
		return errors.New("the server name is empty")
	}
	if strings.ContainsAny(s.Host+s.User+s.Jump, " \t\r\n\"'\\") {
		return errors.New("server, user name and bastion may not contain spaces, quotes or backslashes")
	}
	if s.Name == "" {
		s.Name = DefaultName(s.Host)
	}
	if strings.ContainsAny(s.Name, "\\/:*?\"<>|= \t\r\n") || strings.Trim(s.Name, ".") != s.Name {
		return errors.New(`the service name may not contain \ / : * ? " < > | = or spaces, or start or end with a dot`)
	}
	if strings.ContainsAny(s.Root, "\r\n\x00") {
		return errors.New("the folder may not contain line breaks")
	}
	return nil
}

// Put adds s, or replaces the service named old. Two services cannot have
// the same name, also when only the case differs (Windows folder names).
func (d *Drive) Put(old string, s Service) error {
	at := -1
	for i, o := range d.Services {
		if old != "" && o.Name == old {
			at = i
		} else if strings.EqualFold(o.Name, s.Name) {
			return fmt.Errorf("there is already a service named %s. Choose another name", o.Name)
		}
	}
	list := append([]Service(nil), d.Services...) // never change a copy's list
	if at >= 0 {
		list[at] = s
	} else {
		list = append(list, s)
	}
	d.Services = list
	return nil
}

// Remove takes the service called name off the drive.
func (d *Drive) Remove(name string) {
	var list []Service
	for _, s := range d.Services {
		if s.Name != name {
			list = append(list, s)
		}
	}
	d.Services = list
}

// Others returns the services not called name.
func (d Drive) Others(name string) []Service {
	d.Remove(name)
	return d.Services
}

// MountPoint is where the drive appears: "T:" on Windows,
// /Volumes/drivethru on macOS when that folder can be made, else
// ~/drivethru.
func (d Drive) MountPoint() (string, error) {
	switch runtime.GOOS {
	case "windows":
		l := d.Letter
		if l == "" {
			l = "T"
		}
		return l + ":", nil
	case "darwin":
		p := "/Volumes/drivethru"
		if err := os.MkdirAll(p, 0o700); err == nil {
			return p, nil
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	p := filepath.Join(home, "drivethru")
	return p, os.MkdirAll(p, 0o700)
}

// UseAccount makes every service, and every bastion, use the user name name
// (Enterprise edition). With "" the name is still unknown.
func (s *Service) UseAccount(name string) {
	if s.S3() {
		return
	}
	s.User = name
	s.Jump = strings.TrimSpace(s.Jump)
	if s.Jump == "" {
		return
	}
	if name == "" {
		s.Jump = BareJump(s.Jump)
		return
	}
	hops := strings.Split(BareJump(s.Jump), ",")
	for i, h := range hops {
		hops[i] = name + "@" + h
	}
	s.Jump = strings.Join(hops, ",")
}

// BareJump is jump without user names.
func BareJump(jump string) string {
	hops := strings.Split(jump, ",")
	for i, h := range hops {
		hops[i] = strings.TrimSpace(h[strings.LastIndex(h, "@")+1:])
	}
	return strings.Join(hops, ",")
}

// SetupSSH writes the SSH host entry for s to DriveThru's own file in
// ~/.ssh/config.d and returns s with Alias set. A host the user already has
// an entry for (s.Host may also be the name of that entry) keeps the user's alias and entry, unless it names another user:
// then DriveThru makes its own entry with the same port, bastion and keys. Services on the same server
// share an entry, and so one sign-in, unless their user, port or bastion
// differ; others are the drive's other services. The caller clears s.Alias
// when the host changed.
func SetupSSH(p sshconfig.Paths, s Service, others []Service) (Service, error) {
	alias, ours, ok, err := sshconfig.AliasSource(p, s.Host)
	if err != nil {
		return s, err
	}
	hostName := s.Host
	if !ok { // maybe s.Host is not a server but the name of an entry
		h, found, err := sshconfig.Lookup(p, s.Host)
		if err != nil {
			return s, err
		}
		if found && !strings.EqualFold(h.HostName, s.Host) {
			alias, ok, hostName = s.Host, true, h.HostName
		}
	}
	var own sshconfig.Host // the user's entry
	if ok && !ours {
		if own, _, err = sshconfig.Lookup(p, alias); err != nil {
			return s, err
		}
		if s.Jump == "" && s.Port == 0 && (s.User == "" || s.User == own.User) {
			s.Alias = alias
			return s, nil
		}
	}
	if ok && ours {
		for _, o := range others {
			if o.Alias == alias && (o.User != s.User || o.Port != s.Port || o.Jump != s.Jump) {
				ok = false // its entry must stay as it is
			}
		}
		if !ok && s.Alias != alias && strings.HasPrefix(s.Alias, "drivethru-") {
			alias, ok = s.Alias, true // s has an entry of its own already
		}
	}
	if !ok || !ours {
		if alias, err = sshconfig.UniqueAlias(p, "drivethru-"+strings.ToLower(s.Name)); err != nil {
			return s, err
		}
	}
	h := sshconfig.Host{Alias: alias, HostName: hostName, User: s.User, Port: s.Port, ProxyJump: s.Jump, IdentityFiles: own.IdentityFiles}
	if h.Port == 0 {
		h.Port = own.Port
	}
	if h.ProxyJump == "" {
		h.ProxyJump = own.ProxyJump
	}
	if _, err := sshconfig.PutDrivethruHost(p, h, runtime.GOOS); err != nil {
		return s, err
	}
	// The Include makes "ssh <alias>" in a terminal work the same way.
	if _, err := sshconfig.EnsureInclude(p, time.Now()); err != nil {
		return s, err
	}
	s.Alias = alias
	return s, nil
}
