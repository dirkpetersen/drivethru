// Package awsconf reads profiles, and writes those with access keys, in the files of
// the AWS command line, ~/.aws/credentials and ~/.aws/config. It writes them
// as Bucketeer does (github.com/dirkpetersen/bucketeer), and never returns a
// secret key.
package awsconf

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/dirkpetersen/drivethru/internal/sshconfig"
)

// The names of the profiles that Bucketeer makes.
const (
	Local = "s3-onprem"
	Cloud = "s3-cloud"
)

// DefaultRegion is for profiles without one. Local services do not need it.
const DefaultRegion = "us-east-1"

// Profile is an account at Amazon or at another S3 service.
type Profile struct {
	Name     string
	Region   string
	Endpoint string // "" means Amazon
	Style    string // addressing_style: path, virtual, auto or ""
	Login    string // the profile for "aws sso login"; "" when access keys are in the files
}

// Where names the service of p for the user.
func (p Profile) Where() string {
	if p.Endpoint == "" {
		return "Amazon AWS"
	}
	return p.Host()
}

// Host is the name of the server, "" for Amazon.
func (p Profile) Host() string {
	u, err := url.Parse(p.Endpoint)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

func files() (credentials, config string, err error) {
	credentials, config = os.Getenv("AWS_SHARED_CREDENTIALS_FILE"), os.Getenv("AWS_CONFIG_FILE")
	home, err := os.UserHomeDir()
	if credentials == "" {
		credentials = filepath.Join(home, ".aws", "credentials")
	}
	if config == "" {
		config = filepath.Join(home, ".aws", "config")
	}
	return credentials, config, err
}

// section is one [header] of a file. The keys of a nested block have the
// name of the block and a dot in front, for example s3.addressing_style.
type section struct {
	header string
	values map[string]string
}

func read(file string) ([]section, error) {
	b, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []section
	block := ""
	for line := range strings.Lines(strings.TrimPrefix(string(b), "\ufeff")) {
		text := strings.TrimSpace(line)
		if text == "" || text[0] == '#' || text[0] == ';' {
			continue
		}
		if h, ok := header(line); ok {
			out, block = append(out, section{h, map[string]string{}}), ""
			continue
		}
		k, v, ok := strings.Cut(text, "=")
		if !ok || len(out) == 0 {
			continue
		}
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		if i := strings.Index(v, " #"); i >= 0 { // a comment
			v = strings.TrimSpace(v[:i])
		}
		if line[0] == ' ' || line[0] == '\t' {
			if block == "" {
				continue
			}
			k = block + "." + k
		} else if block = ""; v == "" {
			block = k
		}
		out[len(out)-1].values[k] = v
	}
	return out, nil
}

// header returns the name in a line such as [profile x], with single spaces.
func header(line string) (string, bool) {
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "[") {
		return "", false
	}
	name, _, ok := strings.Cut(line[1:], "]")
	return strings.Join(strings.Fields(name), " "), ok
}

func configHeader(name string) string {
	if name == "default" {
		return name
	}
	return "profile " + name
}

// known has the sections of both files.
type known struct{ cred, conf []section }

func (k known) config(header string) map[string]string {
	for _, s := range k.conf {
		if s.header == header {
			return s.values
		}
	}
	return nil
}

// get returns the value of key for the profile name. Like the AWS programs
// it looks in the credentials file first.
func (k known) get(name, key string) string {
	for _, s := range k.cred {
		if s.header == name && s.values[key] != "" {
			return s.values[key]
		}
	}
	return k.config(configHeader(name))[key]
}

// signIn says how the profile name gets its keys, in the order of the AWS
// programs. ok is false for a profile that DriveThru cannot use. login is ""
// when access keys are in the files, or else the profile to sign in with.
//
// Left out on purpose: credential_process, which would start a program, and
// roles that ask for a code (mfa_serial), which nothing here could ask for.
func (k known) signIn(name string, depth int) (login string, ok bool) {
	has := func(key string) bool { return k.get(name, key) != "" }
	if has("role_arn") && has("mfa_serial") {
		return "", false
	}
	if from := k.get(name, "source_profile"); from != "" {
		if !has("role_arn") || has("credential_source") || has("web_identity_token_file") || has("credential_process") || from == name || depth > 4 {
			return "", false
		}
		return k.signIn(from, depth+1)
	}
	switch {
	case has("aws_access_key_id") && has("aws_secret_access_key"):
		return "", true
	case has("credential_source"), has("web_identity_token_file"):
		return "", false
	case !has("sso_account_id") || !has("sso_role_name"):
		return "", false
	}
	if s := k.get(name, "sso_session"); s != "" {
		v := k.config("sso-session " + s)
		return name, v["sso_start_url"] != "" && v["sso_region"] != ""
	}
	return name, has("sso_start_url") && has("sso_region")
}

// Profiles returns the profiles that DriveThru can use, in the order of the
// files: those with access keys, those that sign in with AWS IAM Identity
// Center (single sign-on), and roles that such a profile may take.
func Profiles() ([]Profile, error) {
	credentials, config, err := files()
	if err != nil {
		return nil, err
	}
	var k known
	if k.cred, err = read(credentials); err != nil {
		return nil, err
	}
	if k.conf, err = read(config); err != nil {
		return nil, err
	}
	var out []Profile
	seen := map[string]bool{}
	add := func(name string, own map[string]string) {
		if seen[name] {
			return
		}
		seen[name] = true
		login, ok := k.signIn(name, 0)
		if !ok {
			return
		}
		c := k.config(configHeader(name))
		get := func(key string) string {
			if v := c[key]; v != "" {
				return v
			}
			return own[key]
		}
		p := Profile{Name: name, Login: login, Region: get("region"), Style: strings.ToLower(get("s3.addressing_style"))}
		if s := get("services"); s != "" {
			p.Endpoint = k.config("services " + s)["s3.endpoint_url"]
		}
		if p.Endpoint == "" {
			p.Endpoint = get("endpoint_url")
		}
		out = append(out, p)
	}
	for _, s := range k.cred {
		add(s.header, s.values)
	}
	for _, s := range k.conf {
		if name, ok := strings.CutPrefix(s.header, "profile "); ok || s.header == "default" {
			add(name, s.values)
		}
	}
	return out, nil
}

// Find returns the profile called name.
func Find(name string) (Profile, error) {
	all, err := Profiles()
	if err != nil {
		return Profile{}, err
	}
	for _, p := range all {
		if p.Name == name {
			return p, nil
		}
	}
	return Profile{}, fmt.Errorf("there is no profile %s that DriveThru can use in the folder .aws of your home folder any more", name)
}

var (
	plain = regexp.MustCompile(`^[A-Za-z0-9._:/@+=~%-]{1,256}$`)
	key   = regexp.MustCompile(`^[A-Za-z0-9/+=._-]{1,256}$`)
)

// CleanEndpoint checks the address of an S3 service as typed.
func CleanEndpoint(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", errors.New("the address of the S3 service is empty")
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	if !strings.HasSuffix(s, "://") {
		s = strings.TrimRight(s, "/")
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !plain.MatchString(s) {
		return "", errors.New("this is not the address of an S3 service. It looks like https://s3.example.edu")
	}
	return s, nil
}

// Check says what is wrong with a profile and its keys before it is written:
// nothing may add lines or sections to the files.
func Check(p Profile, access, secret string) error {
	switch {
	case !plain.MatchString(p.Name) || strings.ContainsAny(p.Name, "=:/%"):
		return errors.New("the profile name may only have letters, digits, dots, dashes and underscores")
	case !key.MatchString(access):
		return errors.New("the access key is empty or has characters that access keys do not have")
	case !key.MatchString(secret):
		return errors.New("the secret key is empty or has characters that secret keys do not have")
	case !plain.MatchString(p.Region):
		return errors.New("the region may not contain spaces. It looks like us-west-2")
	case p.Style != "" && p.Style != "path" && p.Style != "virtual" && p.Style != "auto":
		return errors.New("the addressing style must be path, virtual or auto")
	}
	if p.Endpoint != "" {
		if e, err := CleanEndpoint(p.Endpoint); err != nil || e != p.Endpoint {
			return errors.New("the address of the S3 service is not right")
		}
	}
	return nil
}

// Write puts p with its keys into the files, in place of a profile with the
// same name. All others stay as they are, and the files as they were are kept
// next to them.
func Write(p Profile, access, secret string) error {
	if err := Check(p, access, secret); err != nil {
		return err
	}
	credentials, config, err := files()
	if err != nil {
		return err
	}
	conf := []string{"[" + configHeader(p.Name) + "]", "region = " + p.Region}
	if p.Endpoint != "" {
		conf = append(conf, "endpoint_url = "+p.Endpoint)
	}
	conf = append(conf,
		"# Newer AWS CLI/SDKs add CRC checksums that many Ceph RGW versions reject.",
		"request_checksum_calculation = when_required",
		"response_checksum_validation = when_required")
	if p.Endpoint != "" && p.Style != "" {
		conf = append(conf, "s3 =", "  addressing_style = "+p.Style)
	}
	stamp := time.Now().Format("20060102150405")
	if err := install(config, stamp, configHeader(p.Name), conf); err != nil {
		return err
	}
	return install(credentials, stamp, p.Name, []string{"[" + p.Name + "]", "aws_access_key_id = " + access, "aws_secret_access_key = " + secret})
}

// install replaces the section head of file with body.
func install(file, stamp, head string, body []string) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	if to, err := filepath.EvalSymlinks(file); err == nil {
		file = to // keep the link
	}
	old, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	nl := "\n"
	if strings.Contains(string(old), "\r\n") {
		nl = "\r\n"
	}
	backup := file + ".drivethru-backup-" + stamp
	if _, err := os.Lstat(backup); len(old) > 0 && err != nil { // keep the oldest of this second
		if err := sshconfig.AtomicWrite(backup, old); err != nil {
			return err
		}
	}
	var out strings.Builder
	skip := false
	for line := range strings.Lines(string(old)) {
		if h, ok := header(strings.TrimPrefix(line, "\ufeff")); ok {
			skip = h == head
		}
		if !skip {
			out.WriteString(line)
		}
	}
	text := out.String()
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += nl
	}
	if t := strings.TrimSuffix(strings.TrimSuffix(text, "\n"), "\r"); t != "" && !strings.HasSuffix(t, "\n") {
		text += nl
	}
	return sshconfig.AtomicWrite(file, []byte(text+strings.Join(body, nl)+nl))
}

// Exists reports whether either file has a section for the profile name, also
// one without access keys. When a file cannot be read it says so for no name.
func Exists(name string) bool {
	credentials, config, err := files()
	if err != nil {
		return false
	}
	for file, head := range map[string]string{credentials: name, config: configHeader(name)} {
		all, _ := read(file)
		for _, s := range all {
			if s.header == head {
				return true
			}
		}
	}
	return false
}
