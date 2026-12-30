package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/dirkpetersen/drivethru/internal/awsconf"
	"github.com/dirkpetersen/drivethru/internal/dialog"
	"github.com/dirkpetersen/drivethru/internal/drive"
	"github.com/dirkpetersen/drivethru/internal/icon"
)

// s3Setup asks for a bucket. Its functions are dialogs and requests, or
// stand-ins in tests.
type s3Setup struct {
	choose  func(msg string, items []string) (int, error)
	form    func(title string, fields []dialog.Field) ([]string, error)
	ask     func(prompt, def string) (string, error)
	confirm func(msg string) bool
	info    func(msg string)
	busy    func(msg string) (done func())
	buckets func(awsconf.Profile, *drive.S3Keys) ([]string, error)
	check   func(p awsconf.Profile, bucket, folder string) error

	d drive.Drive // for the settings of the organization
}

func (a *app) s3Setup() *s3Setup {
	ctx := a.ctx
	a.mu.Lock()
	d := a.d
	a.mu.Unlock()
	limited := func(do func(context.Context) error) error {
		ctx, stop := context.WithTimeout(ctx, time.Minute)
		defer stop()
		return do(ctx)
	}
	const t = title + ": S3"
	return &s3Setup{
		d:       d,
		choose:  func(msg string, items []string) (int, error) { return dialog.Choose(ctx, t, msg, items) },
		form:    func(what string, f []dialog.Field) ([]string, error) { return dialog.Form(ctx, t+": "+what, f) },
		ask:     func(prompt, def string) (string, error) { return dialog.Ask(ctx, t, prompt, def, false) },
		confirm: func(msg string) bool { return dialog.Confirm(ctx, t, msg) },
		info:    func(msg string) { dialog.Info(ctx, t, msg) },
		busy:    func(msg string) func() { return dialog.Notice(t, msg) },
		buckets: func(p awsconf.Profile, k *drive.S3Keys) (out []string, err error) {
			err = limited(func(ctx context.Context) error { out, err = drive.Buckets(ctx, p, k); return err })
			return out, err
		},
		check: func(p awsconf.Profile, bucket, folder string) error {
			return limited(func(ctx context.Context) error { return drive.CheckBucket(ctx, p, nil, bucket, folder) })
		},
	}
}

// addS3 adds a bucket to the drive.
func (a *app) addS3() {
	s, err := a.s3Setup().service()
	letter := ""
	if err == nil && runtime.GOOS == "windows" {
		a.mu.Lock()
		letter = a.d.Letter
		a.mu.Unlock()
		if letter == "" {
			letter, err = askLetter(a.ctx, "")
		}
	}
	if err != nil {
		if !canceled(err) {
			dialog.Info(a.ctx, title, err.Error())
		}
		return
	}
	a.change(func(d *drive.Drive) error {
		if letter != "" {
			d.Letter = letter
		}
		return d.Put("", s)
	})
}

const (
	newProfile  = "Set up a new profile…"
	otherBucket = "Enter another bucket name…"
)

// service asks until there is a bucket that can be opened.
func (u *s3Setup) service() (drive.Service, error) {
	all, err := awsconf.Profiles()
	if err != nil {
		return drive.Service{}, err
	}
	all = slices.DeleteFunc(all, func(p awsconf.Profile) bool { return !u.d.S3Allowed(p) })
	var p awsconf.Profile
	fresh := false // the keys of p are known to work
	switch len(all) {
	case 0:
		u.info("There is no profile with S3 access keys on this computer yet. Set one up now. You need an access key and a secret key.")
		p, err = u.newProfile()
		fresh = true
	case 1:
		p = all[0]
	default:
		p, fresh, err = u.pickProfile(all)
	}
	for err == nil {
		var names []string
		var lerr error
		what := "Checking the keys of the profile "
		if p.Login != "" {
			what = "Checking the sign-in of the profile "
		}
		done := u.busy(what + p.Name + "…")
		names, lerr = u.buckets(p, nil)
		done()
		switch {
		case lerr == nil || errors.Is(lerr, drive.ErrS3Denied):
			var s drive.Service
			var other bool
			if s, other, err = u.pickBucket(p, names, lerr != nil); err != nil || !other {
				return s, err
			}
			p, err = u.newProfile()
			fresh = true
			continue
		case fresh && errors.Is(lerr, drive.ErrS3Keys): // cannot be: they were checked
			return drive.Service{}, lerr
		}
		p, fresh, err = u.failed(p, all, lerr)
	}
	return drive.Service{}, err
}

func profileText(p awsconf.Profile) string {
	if p.Login != "" {
		return p.Name + "  (" + p.Where() + ", single sign-on)"
	}
	return p.Name + "  (" + p.Where() + ")"
}

// pickProfile lets the user choose one of all, or make a new one.
func (u *s3Setup) pickProfile(all []awsconf.Profile) (p awsconf.Profile, fresh bool, err error) {
	var items []string
	for _, p := range all {
		items = append(items, profileText(p))
	}
	n, err := u.choose("Which profile has the access keys for the bucket?", append(items, newProfile))
	if err != nil {
		return p, false, err
	}
	if n < len(all) {
		return all[n], false, nil
	}
	p, err = u.newProfile()
	return p, true, err
}

// failed says why the profile p does not work and what the user can do.
func (u *s3Setup) failed(p awsconf.Profile, all []awsconf.Profile, why error) (awsconf.Profile, bool, error) {
	items := []string{"Try again", newProfile}
	if len(all) > 1 {
		items = append(items, "Choose another profile…")
	}
	n, err := u.choose("The profile "+profileText(p)+" does not work: "+s3Text(p, why), items)
	switch {
	case err != nil:
		return p, false, err
	case n == 0:
		return p, false, nil
	case n == 1:
		p, err = u.newProfile()
		return p, true, err
	}
	return u.pickProfile(all)
}

// s3Text says for the user why a request to the service of p failed.
func s3Text(p awsconf.Profile, err error) string {
	switch {
	case errors.Is(err, drive.ErrS3SignIn), p.Login != "" && errors.Is(err, drive.ErrS3Keys):
		// DriveThru does not sign in itself: the AWS command line does.
		return drive.SignInText(p.Login) + "\n\nThen try again."
	case errors.Is(err, drive.ErrS3Keys):
		return p.Where() + " does not accept these access keys. They may be mistyped, expired or deleted."
	case errors.Is(err, drive.ErrS3Denied):
		return "you do not have permission."
	case errors.Is(err, drive.ErrS3NoBucket):
		return "there is no bucket or folder with this name. Upper and lower case matter."
	case errors.Is(err, context.DeadlineExceeded):
		return p.Where() + " does not answer. Are you connected to the network, or to the VPN?"
	}
	return p.Where() + " cannot be reached, or gave an unexpected answer. Are you connected to the network, or to the VPN?\n\n" + err.Error()
}

// pickBucket lets the user choose one of names, or type one. other means
// that the user wants a new profile instead.
func (u *s3Setup) pickBucket(p awsconf.Profile, names []string, denied bool) (s drive.Service, other bool, err error) {
	why := "You have no buckets at " + p.Where() + ", or you are not allowed to list them."
	if denied {
		why = "The access keys work, but you are not allowed to list the buckets at " + p.Where() + "."
	}
	prompt := why + "\n\nEnter the name of a bucket that you may use, also with a folder (bucket/folder):"
	typed := ""
	for {
		var bucket, folder string
		if len(names) > 0 {
			n, err := u.choose("The keys of "+profileText(p)+" work. Choose a bucket:", slices.Concat(names, []string{otherBucket, newProfile}))
			if err != nil {
				return s, false, err
			}
			switch {
			case n < len(names):
				bucket = names[n]
			case n > len(names):
				return s, true, nil
			}
			prompt = "Name of the bucket, also with a folder (bucket/folder):"
		}
		if bucket == "" {
			if typed, err = u.ask(prompt, typed); err != nil {
				return s, false, err
			}
			bucket, folder = drive.SplitBucket(typed)
		}
		s = drive.Service{Profile: p.Name, Bucket: bucket, Root: folder}
		if bucket == "" {
			err = errors.New("the name of the bucket is empty")
		} else {
			err = s.Clean()
		}
		if err != nil {
			prompt = "This does not work: " + err.Error() + ".\n\nName of the bucket, also with a folder (bucket/folder):"
			if len(names) > 0 {
				u.info(err.Error())
			}
			continue
		}
		done := u.busy("Opening the bucket " + bucket + "…")
		err = u.check(p, bucket, folder)
		done()
		if err == nil {
			s, err = u.name(s)
			return s, false, err
		}
		text := "The bucket " + typedBucket(s) + " cannot be opened: " + s3Text(p, err)
		if len(names) > 0 {
			u.info(text)
		} else {
			prompt = text + "\n\nEnter another name, also with a folder (bucket/folder):"
		}
	}
}

func typedBucket(s drive.Service) string {
	if s.Root == "" {
		return s.Bucket
	}
	return s.Bucket + "/" + s.Root
}

// name asks for the service name. The default is the bucket name.
func (u *s3Setup) name(s drive.Service) (drive.Service, error) {
	const question = "Service name. It is the name of the folder on the drive (default: the bucket name):"
	prompt, def := question, s.Name
	for {
		n, err := u.ask(prompt, def)
		if err != nil {
			return s, err
		}
		s.Name = n
		if err = s.Clean(); err == nil {
			d := u.d
			if err = d.Put("", s); err == nil {
				return s, nil
			}
		}
		prompt, def = err.Error()+"\n\n"+question, n
	}
}

// newProfile asks for keys, tries them and then writes the profile.
func (u *s3Setup) newProfile() (awsconf.Profile, error) {
	amazon := u.d.S3Allowed(awsconf.Profile{})
	local := len(u.d.S3Allow) == 0 || len(u.d.S3Allow) > 1 || !amazon
	if amazon && local {
		n, err := u.choose("Where is the storage?", []string{"At Amazon (AWS)", "A local S3 service, for example of your organization"})
		if err != nil {
			return awsconf.Profile{}, err
		}
		local = n == 1
	}
	p, what := awsconf.Profile{Name: awsconf.Cloud, Region: "us-west-2"}, "Amazon AWS"
	if local {
		p = awsconf.Profile{Name: awsconf.Local, Region: awsconf.DefaultRegion, Endpoint: u.d.S3Endpoint, Style: "auto"}
		what = "local S3 service"
	}
	p.Name = freeProfile(p.Name)
	keys := drive.S3Keys{}
	for {
		fields := []dialog.Field{{Label: "Access key", Value: keys.Access}, {Label: "Secret key", Secret: true}, {Label: "Name for this profile", Value: p.Name}}
		if local {
			fields = append([]dialog.Field{{Label: "Address of the S3 service (for example https://s3.example.edu)", Value: p.Endpoint}}, fields...)
		} else {
			fields = append(fields, dialog.Field{Label: "Region", Value: p.Region})
		}
		out, err := u.form(what, fields)
		if err != nil {
			return p, err
		}
		for i := range out {
			out[i] = strings.TrimSpace(out[i])
		}
		if local {
			p.Endpoint, out = out[0], out[1:]
			if e, err := awsconf.CleanEndpoint(p.Endpoint); err != nil {
				keys.Access, p.Name = out[0], out[2]
				u.info(err.Error())
				continue
			} else {
				p.Endpoint = e
			}
		} else {
			p.Region = out[3]
		}
		keys, p.Name = drive.S3Keys{Access: out[0], Secret: out[1]}, out[2]
		if !u.d.S3Allowed(p) {
			u.info("Your organization does not allow this S3 service in DriveThru: " + p.Where())
			continue
		}
		if err := awsconf.Check(p, keys.Access, keys.Secret); err != nil {
			u.info(err.Error())
			continue
		}
		if awsconf.Exists(p.Name) {
			if !u.confirm("There is already a profile " + p.Name + ". Replace it? Other programs that use this profile then use the new keys too.\n\nThe old files are kept next to the new ones.") {
				continue
			}
		}
		done := u.busy("Checking the keys…")
		_, err = u.buckets(p, &keys)
		done()
		if err != nil && !errors.Is(err, drive.ErrS3Denied) { // denied: the keys work
			u.info("The profile is not saved: " + s3Text(p, err))
			continue
		}
		if err := awsconf.Write(p, keys.Access, keys.Secret); err != nil {
			return p, fmt.Errorf("saving the profile: %w", err)
		}
		return p, nil
	}
}

// freeProfile is name, or name with a number when a profile has it already.
func freeProfile(name string) string {
	for n, try := 2, name; ; n++ {
		if !awsconf.Exists(try) {
			return try
		}
		try = fmt.Sprintf("%s-%d", name, n)
	}
}

// editS3 changes the name and the bucket of the service old.
func (a *app) editS3(old drive.Service) {
	u := a.s3Setup()
	s := old
	for {
		out, err := dialog.Form(a.ctx, title+": "+old.Name, []dialog.Field{
			{Label: "Service name (folder on the drive)", Value: s.Name},
			{Label: "Bucket, also with a folder (bucket/folder)", Value: typedBucket(s)},
			{Label: "Profile with the access keys", Value: s.Profile},
		})
		if err != nil {
			if !canceled(err) {
				dialog.Info(a.ctx, title, err.Error())
			}
			return
		}
		s.Name, s.Profile = out[0], strings.TrimSpace(out[2])
		s.Bucket, s.Root = drive.SplitBucket(out[1])
		if s.Bucket == "" {
			err = errors.New("the name of the bucket is empty")
		} else {
			err = s.Clean()
		}
		var p awsconf.Profile
		if err == nil {
			p, err = awsconf.Find(s.Profile)
		}
		if err == nil && !u.d.S3Allowed(p) {
			err = errors.New("your organization does not allow this S3 service in DriveThru: " + p.Where())
		}
		if err == nil {
			d := u.d
			err = d.Put(old.Name, s)
		}
		if err != nil {
			dialog.Info(a.ctx, title, err.Error())
			continue
		}
		if s == old {
			return
		}
		if s.Bucket != old.Bucket || s.Root != old.Root || s.Profile != old.Profile {
			done := u.busy("Opening the bucket " + s.Bucket + "…")
			err = u.check(p, s.Bucket, s.Root)
			done()
			if err != nil {
				dialog.Info(a.ctx, title, "The bucket "+typedBucket(s)+" cannot be opened: "+s3Text(p, err))
				continue
			}
		}
		a.change(func(d *drive.Drive) error { return d.Put(old.Name, s) })
		return
	}
}

// setBucketIcon gives buckets their icon in Explorer. It is only decoration, so
// errors do not matter.
func setBucketIcon() {
	if runtime.GOOS != "windows" {
		return
	}
	d, err := stateDir()
	if err != nil {
		return
	}
	f := filepath.Join(d, "bucket.ico")
	if want := icon.BucketICO(); !sameFile(f, want) && os.WriteFile(f, want, 0o600) != nil {
		return
	}
	drive.BucketIcon = f
}

func sameFile(name string, want []byte) bool {
	b, err := os.ReadFile(name)
	return err == nil && bytes.Equal(b, want)
}

// s3Usable reports why the bucket s may not be used, or nil.
func s3Usable(d drive.Drive, s drive.Service) error {
	if !drive.HasS3 {
		return errors.New("this version of DriveThru was built without S3")
	}
	p, err := awsconf.Find(s.Profile)
	if err != nil {
		return err
	}
	if !d.S3Allowed(p) {
		return errors.New("your organization does not allow this S3 service in DriveThru: " + p.Where())
	}
	return nil
}

// checkBuckets tells the user when a service refuses the keys of a bucket, or
// when a single sign-on is missing. It says nothing when there is only no
// network.
func (a *app) checkBuckets(m *drive.Mounted) {
	u := a.s3Setup()
	for _, s := range m.Services {
		if !s.S3() {
			continue
		}
		p, err := awsconf.Find(s.Profile)
		if err == nil {
			err = u.check(p, s.Bucket, s.Root)
		}
		if errors.Is(err, drive.ErrS3SignIn) || errors.Is(err, drive.ErrS3Keys) || errors.Is(err, drive.ErrS3Denied) || errors.Is(err, drive.ErrS3NoBucket) {
			dialog.Info(a.ctx, title, "The files of "+s.Name+" cannot be opened: "+s3Text(p, err))
		}
	}
}
