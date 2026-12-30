package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dirkpetersen/drivethru/internal/awsconf"
	"github.com/dirkpetersen/drivethru/internal/dialog"
	"github.com/dirkpetersen/drivethru/internal/drive"
)

// s3Script answers the dialogs of s3Setup in order. An answer to a list is the
// start of the item to choose.
type s3Script struct {
	t       *testing.T
	answers []any
	shown   []string // questions and messages
}

func (s *s3Script) next(what string) any {
	s.t.Helper()
	s.shown = append(s.shown, what)
	if len(s.answers) == 0 {
		s.t.Fatalf("unexpected question: %s", what)
	}
	a := s.answers[0]
	s.answers = s.answers[1:]
	return a
}

func (s *s3Script) saw(text string) {
	s.t.Helper()
	if !strings.Contains(strings.Join(s.shown, "\n"), text) {
		s.t.Errorf("the user did not see %q, but:\n%s", text, strings.Join(s.shown, "\n---\n"))
	}
}

// s3World makes a setup with the profiles in files of its own. Right keys have
// the secret key "right".
func s3World(t *testing.T, profiles []awsconf.Profile, answers ...any) (*s3Setup, *s3Script) {
	dir := t.TempDir()
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(dir, "credentials"))
	t.Setenv("AWS_CONFIG_FILE", filepath.Join(dir, "config"))
	for _, p := range profiles {
		if err := awsconf.Write(p, "ACCESSKEY", "right"); err != nil {
			t.Fatal(err)
		}
	}
	s := &s3Script{t: t, answers: answers}
	return &s3Setup{
		choose: func(msg string, items []string) (int, error) {
			a := s.next(msg + "\n" + strings.Join(items, "\n"))
			if err, ok := a.(error); ok {
				return 0, err
			}
			n := slices.IndexFunc(items, func(i string) bool { return strings.HasPrefix(i, a.(string)) })
			if n < 0 {
				t.Fatalf("no item %q in %q", a, items)
			}
			return n, nil
		},
		form: func(title string, f []dialog.Field) ([]string, error) {
			a := s.next("form " + title + ": " + f[0].Label + " = " + f[0].Value)
			for _, f := range f {
				if f.Secret != (f.Label == "Secret key") || f.Secret && f.Value != "" {
					t.Errorf("field %+v", f)
				}
			}
			out := a.([]string)
			if len(out) != len(f) {
				t.Fatalf("%d answers for the fields %v", len(out), f)
			}
			return out, nil
		},
		ask: func(prompt, def string) (string, error) {
			a := s.next(prompt + " [" + def + "]")
			if a == "" { // OK without a change
				return def, nil
			}
			return a.(string), nil
		},
		confirm: func(msg string) bool { return s.next(msg).(bool) },
		info:    func(msg string) { s.shown = append(s.shown, msg) },
		busy:    func(string) func() { return func() {} },
		buckets: func(p awsconf.Profile, k *drive.S3Keys) ([]string, error) {
			if k != nil && k.Secret != "right" {
				return nil, drive.ErrS3Keys
			}
			return []string{"alpha", "beta"}, nil
		},
		check: func(p awsconf.Profile, bucket, folder string) error {
			if bucket == "missing" {
				return drive.ErrS3NoBucket
			}
			return nil
		},
	}, s
}

var (
	localS3 = awsconf.Profile{Name: awsconf.Local, Region: "us-east-1", Endpoint: "https://s3.example.edu", Style: "auto"}
	cloudS3 = awsconf.Profile{Name: awsconf.Cloud, Region: "us-west-2"}
)

func wantService(t *testing.T, u *s3Setup, s *s3Script, want drive.Service) {
	t.Helper()
	got, err := u.service()
	if err != nil || got != want {
		t.Errorf("service %+v, %v, want %+v", got, err, want)
	}
	if len(s.answers) > 0 {
		t.Errorf("not asked: %v", s.answers)
	}
}

func TestAddS3OneProfile(t *testing.T) {
	// One profile is tried at once; the name defaults to the bucket.
	u, s := s3World(t, []awsconf.Profile{localS3}, "beta", "")
	wantService(t, u, s, drive.Service{Name: "beta", Bucket: "beta", Profile: awsconf.Local})
	s.saw("s3.example.edu")

	// Another name, and a name that is taken.
	u, s = s3World(t, []awsconf.Profile{cloudS3}, "beta", "hpc", "data")
	u.d.Services = []drive.Service{{Name: "HPC", Host: "x"}}
	wantService(t, u, s, drive.Service{Name: "data", Bucket: "beta", Profile: awsconf.Cloud})
	s.saw("already a service named HPC")
}

func TestAddS3Profiles(t *testing.T) {
	u, s := s3World(t, []awsconf.Profile{localS3, cloudS3}, awsconf.Cloud, "alpha", "")
	wantService(t, u, s, drive.Service{Name: "alpha", Bucket: "alpha", Profile: awsconf.Cloud})
	s.saw(newProfile)

	u, _ = s3World(t, []awsconf.Profile{localS3, cloudS3}, dialog.ErrCanceled)
	if _, err := u.service(); !canceled(err) {
		t.Errorf("canceled: %v", err)
	}
}

func TestAddS3NoBuckets(t *testing.T) {
	for _, denied := range []error{nil, drive.ErrS3Denied} {
		u, s := s3World(t, []awsconf.Profile{localS3}, "missing", "gamma/sub folder/", "")
		u.buckets = func(awsconf.Profile, *drive.S3Keys) ([]string, error) { return nil, denied }
		wantService(t, u, s, drive.Service{Name: "gamma", Bucket: "gamma", Root: "sub folder", Profile: awsconf.Local})
		s.saw("not allowed to list")
		s.saw("missing cannot be opened: there is no bucket")
	}
}

func TestAddS3NewProfile(t *testing.T) {
	// No profile yet. Wrong keys are not saved.
	u, s := s3World(t, nil, "A local",
		[]string{"s3.example.edu", "KEY", "wrong", awsconf.Local},
		[]string{"https://s3.example.edu", "KEY", "right", awsconf.Local}, "alpha", "")
	u.d.S3Endpoint = "https://s3.example.edu"
	info := u.info
	u.info = func(msg string) {
		info(msg)
		if awsconf.Exists(awsconf.Local) {
			t.Error("wrong keys were saved")
		}
	}
	wantService(t, u, s, drive.Service{Name: "alpha", Bucket: "alpha", Profile: awsconf.Local})
	s.saw("does not accept these access keys")
	s.saw("= https://s3.example.edu") // the address of the organization
	if p, err := awsconf.Find(awsconf.Local); err != nil || p.Endpoint != "https://s3.example.edu" {
		t.Errorf("profile %+v, %v", p, err)
	}

	// Another one at Amazon, from the list of buckets.
	u, s = s3World(t, []awsconf.Profile{cloudS3}, newProfile, "At Amazon",
		[]string{"KEY2", "right", awsconf.Cloud + "-2", "eu-west-1"}, "alpha", "")
	wantService(t, u, s, drive.Service{Name: "alpha", Bucket: "alpha", Profile: awsconf.Cloud + "-2"})

	// An existing profile is replaced only with a yes.
	u, s = s3World(t, []awsconf.Profile{cloudS3}, newProfile, "At Amazon",
		[]string{"KEY2", "right", awsconf.Cloud, "eu-west-1"}, false,
		[]string{"KEY2", "right", "mine", "eu-west-1"}, "alpha", "")
	wantService(t, u, s, drive.Service{Name: "alpha", Bucket: "alpha", Profile: "mine"})
	if p, _ := awsconf.Find(awsconf.Cloud); p.Region != "us-west-2" {
		t.Errorf("the old profile was changed: %+v", p)
	}
}

func TestAddS3Failing(t *testing.T) {
	u, s := s3World(t, []awsconf.Profile{localS3, cloudS3}, awsconf.Local, "Try again", "Choose another", awsconf.Cloud, "alpha", "")
	ok := u.buckets
	u.buckets = func(p awsconf.Profile, k *drive.S3Keys) ([]string, error) {
		if p.Name == awsconf.Local {
			return nil, errors.New("no route")
		}
		return ok(p, k)
	}
	wantService(t, u, s, drive.Service{Name: "alpha", Bucket: "alpha", Profile: awsconf.Cloud})
	s.saw("VPN")
}

func TestAddS3Limited(t *testing.T) {
	// Only the server of the organization: Amazon is not offered.
	u, s := s3World(t, []awsconf.Profile{cloudS3},
		[]string{"https://other.example.com", "KEY", "right", awsconf.Local},
		[]string{"https://s3.example.edu", "KEY", "right", awsconf.Local}, "alpha", "")
	u.d.S3Allow = []string{"s3.example.edu"}
	wantService(t, u, s, drive.Service{Name: "alpha", Bucket: "alpha", Profile: awsconf.Local})
	s.saw("does not allow")
	if drive.HasS3 {
		if err := s3Usable(u.d, drive.Service{Bucket: "b", Profile: awsconf.Cloud}); err == nil {
			t.Error("a forbidden service can be used")
		}
		if err := s3Usable(u.d, drive.Service{Bucket: "b", Profile: awsconf.Local}); err != nil {
			t.Error(err)
		}
	}
}

func TestS3Options(t *testing.T) {
	if !drive.HasS3 {
		if _, err := parseSetup([]string{"--s3-endpoint", "x"}, io.Discard); err == nil {
			t.Error("a build without S3 has S3 options")
		}
		return
	}
	o, err := parseSetup([]string{"--s3-endpoint", "s3.example.edu", "--s3-allow", "S3.example.edu,aws"}, os.Stderr)
	if err != nil {
		t.Fatal(err)
	}
	var d drive.Drive
	o.options(&d)
	if d.S3Endpoint != "https://s3.example.edu" || !slices.Equal(d.S3Allow, []string{"s3.example.edu", "aws"}) {
		t.Errorf("settings %+v", d)
	}
	setup{}.options(&d) // not given: kept
	if d.S3Endpoint == "" || len(d.S3Allow) != 2 {
		t.Errorf("settings lost: %+v", d)
	}
	if o, err = parseSetup([]string{"--s3-endpoint", "", "--s3-allow", "any"}, os.Stderr); err != nil {
		t.Fatal(err)
	}
	if o.options(&d); d.S3Endpoint != "" || len(d.S3Allow) != 0 {
		t.Errorf("not reset: %+v", d)
	}
}
