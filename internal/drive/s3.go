package drive

import (
	"context"
	"errors"
	"io"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	rfs "github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/config/configmap"
	"github.com/rclone/rclone/fs/hash"

	"github.com/dirkpetersen/drivethru/internal/awsconf"
)

// S3 reports whether s is a bucket, not a folder on an SSH server.
func (s Service) S3() bool { return s.Bucket != "" }

// Where names the server or bucket of s for the user.
func (s Service) Where() string {
	if s.S3() {
		return "bucket " + path.Join(s.Bucket, s.Root) + " (profile " + s.Profile + ")"
	}
	return s.Host
}

// SplitBucket splits "bucket/folder" as typed, also with s3:// in front.
func SplitBucket(typed string) (bucket, folder string) {
	typed = strings.Trim(strings.TrimPrefix(strings.TrimSpace(typed), "s3://"), "/")
	bucket, folder, _ = strings.Cut(typed, "/")
	return bucket, strings.Trim(folder, "/")
}

// BucketName is the default service name for a bucket.
func BucketName(bucket string) string {
	return strings.Trim(strings.ReplaceAll(bucket, ":", "-"), ".")
}

func (s *Service) cleanBucket() error {
	s.Bucket = strings.TrimSpace(s.Bucket)
	s.Root = strings.Trim(strings.TrimSpace(s.Root), "/")
	if s.Profile == "" {
		return errors.New("the profile with the access keys is missing")
	}
	if len(s.Bucket) > 255 || strings.ContainsFunc(s.Bucket, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._-:", r))
	}) || strings.Trim(s.Bucket, ".") == "" {
		return errors.New("a bucket name has only letters, digits, dots and dashes")
	}
	if s.Name == "" {
		s.Name = BucketName(s.Bucket)
	}
	return nil
}

// AmazonS3 stands for Amazon in Drive.S3Allow.
const AmazonS3 = "aws"

// S3Allowed reports whether the organization's settings let p be used.
func (d Drive) S3Allowed(p awsconf.Profile) bool {
	host := p.Host()
	if p.Endpoint == "" {
		host = AmazonS3
	}
	return len(d.S3Allow) == 0 || slices.Contains(d.S3Allow, host)
}

// CleanS3Allow reads a list such as "s3.example.edu,aws". "any" allows all.
func CleanS3Allow(typed string) ([]string, error) {
	var out []string
	for _, s := range strings.Split(typed, ",") {
		s = strings.ToLower(strings.TrimSpace(s))
		switch s {
		case "", "any":
			continue
		case AmazonS3:
		default:
			e, err := awsconf.CleanEndpoint(s)
			if err != nil {
				return nil, err
			}
			s = awsconf.Profile{Endpoint: e}.Host()
		}
		out = append(out, s)
	}
	return out, nil
}

// s3Options are rclone's settings for p. The keys are not in them: rclone
// takes them from the files of the AWS command line.
func s3Options(p awsconf.Profile) (map[string]string, error) {
	if !HasS3 {
		return nil, errNoS3
	}
	info, err := rfs.Find("s3")
	if err != nil {
		return nil, err
	}
	o := map[string]string{
		"provider":          "AWS",
		"env_auth":          "true",
		"profile":           p.Name,
		"region":            p.Region,
		"no_check_bucket":   "true", // never make one
		"directory_markers": "true", // so that new, empty folders stay
	}
	if p.Region == "" {
		o["region"] = awsconf.DefaultRegion
	}
	if p.Endpoint != "" {
		o["provider"], o["endpoint"] = "Ceph", p.Endpoint
		o["force_path_style"] = strconv.FormatBool(p.Style != "virtual" || !strings.Contains(p.Host(), "."))
	}
	return defaults(info.Options, o), nil
}

// s3Context has the rclone settings for S3. Files have the time of their
// upload: their own would take a request for each file in a listing.
func s3Context(ctx context.Context) context.Context {
	ctx, c := rfs.AddConfig(ctx)
	c.UseServerModTime = true
	c.LowLevelRetries = 3 // Explorer waits for them when there is no network
	c.ConnectTimeout = rfs.Duration(15 * time.Second)
	return ctx
}

// s3Remote is s as an rclone connection string.
func s3Remote(p awsconf.Profile, s Service) (string, error) {
	o, err := s3Options(p)
	if err != nil {
		return "", err
	}
	root := s.Bucket + "/"
	if s.Root != "" { // the slash at the end: do not look for a file with this name
		root += s.Root + "/"
	}
	return ":s3," + configmap.Simple(o).String() + ":" + root, nil
}

// errNoS3 is for a drive.json from another build.
var errNoS3 = errors.New("this version of DriveThru was built without S3")

// Why a bucket or account cannot be used.
var (
	ErrS3Keys     = errors.New("the S3 service does not accept these keys")
	ErrS3Denied   = errors.New("access denied")
	ErrS3NoBucket = errors.New("there is no such bucket or folder")
	ErrS3SignIn   = errors.New("the single sign-on is missing or has expired")
)

// S3Keys are access keys that are not in a file yet.
type S3Keys struct{ Access, Secret string }

func openS3(ctx context.Context, p awsconf.Profile, keys *S3Keys, root string) (rfs.Fs, error) {
	return openS3With(ctx, p, keys, root, nil)
}

// openS3With is openS3 with more of rclone's settings.
func openS3With(ctx context.Context, p awsconf.Profile, keys *S3Keys, root string, more map[string]string) (rfs.Fs, error) {
	if err := initRclone(); err != nil {
		return nil, err
	}
	o, err := s3Options(p)
	if err != nil {
		return nil, err
	}
	maps.Copy(o, more)
	if keys != nil {
		o["env_auth"], o["profile"] = "false", ""
		o["access_key_id"], o["secret_access_key"] = keys.Access, keys.Secret
	}
	info, err := rfs.Find("s3")
	if err != nil {
		return nil, err
	}
	return info.NewFs(s3Context(ctx), "s3check", root, configmap.Simple(o))
}

// Buckets lists the buckets of the account p. keys are nil when they are in
// the files of the AWS command line.
func Buckets(ctx context.Context, p awsconf.Profile, keys *S3Keys) ([]string, error) {
	f, err := openS3(ctx, p, keys, "")
	if err != nil {
		return nil, err
	}
	entries, err := f.List(ctx, "")
	if err != nil {
		return nil, s3Error(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Remote())
	}
	slices.Sort(out)
	return out, nil
}

// CheckBucket tries to list a folder of a bucket.
func CheckBucket(ctx context.Context, p awsconf.Profile, keys *S3Keys, bucket, folder string) error {
	root := bucket + "/"
	if folder != "" {
		root += folder + "/"
	}
	f, err := openS3(ctx, p, keys, root)
	if err != nil {
		return err
	}
	enough := errors.New("enough") // one page of the list will do
	err = f.Features().ListP(ctx, "", func(rfs.DirEntries) error { return enough })
	if errors.Is(err, enough) {
		return nil
	}
	return s3Error(err)
}

// inS3 reports whether the path name on the drive is in a bucket.
func (f *guardedFs) inS3(name string) bool {
	if f == nil || len(f.buckets) == 0 {
		return false
	}
	return f.buckets[serviceIn(f.buckets, name)]
}

// onlyBuckets reports whether there is no SSH service in the map of wrapMixed.
func onlyBuckets(buckets map[string]bool) bool {
	for _, b := range buckets {
		if !b {
			return false
		}
	}
	return true
}

// mixFeatures undoes what a bucket next to SSH services does: rclone's
// combine has only the features that all its remotes have. Without
// PartialUploads an upload that breaks off would damage the file on an SSH
// server, and without DirMove renaming a folder would take a request per file.
// combine itself knows for each service what is possible.
func mixFeatures(f rfs.Fs, ft *rfs.Features, onlyBuckets bool) {
	ft.PartialUploads = true // for buckets see putS3
	ft.CanHaveEmptyDirectories = true
	ft.BucketBased, ft.BucketBasedRootOK = false, false
	ft.SlowModTime = false // see s3Context
	if m, ok := f.(rfs.Mover); ok {
		ft.Move = m.Move
	}
	if m, ok := f.(rfs.DirMover); ok {
		ft.DirMove = m.DirMove
	}
	if a, ok := f.(rfs.Abouter); ok && !onlyBuckets { // for buckets alone it would say that the disk has no space
		ft.About = a.About
	}
}

// putS3 uploads to a bucket. S3 replaces a file only when the upload is
// complete, so it needs no temporary name: renaming would copy the file.
func (f *guardedFs) putS3(ctx context.Context, in io.Reader, src rfs.ObjectInfo, options ...rfs.OpenOption) (rfs.Object, error) {
	name := src.Remote()
	if partial.MatchString(name) {
		name = partial.ReplaceAllString(name, "")
		if u, ok := src.(interface{ UnWrap() rfs.Object }); ok { // rclone shortens long names
			if o := u.UnWrap(); o != nil && strings.HasPrefix(o.Remote(), name) {
				name = o.Remote()
			}
		}
		src = rfs.NewOverrideRemote(src, name)
	}
	o, err := f.Fs.Put(ctx, in, src, options...)
	f.why.note(name, err)
	if err == nil {
		f.fresh.ended(name, o)
	}
	return f.object(o), err
}

// s3Info tells the cache how it can see that a file in a bucket has changed.
type s3Info struct{ *guardedFs }

func (i s3Info) Hashes() hash.Set { return hash.Set(hash.MD5) } // from the listing

func (i s3Info) Features() *rfs.Features {
	ft := *i.guardedFs.Features()
	ft.SlowHash, ft.SlowModTime = false, false
	return &ft
}

// ModTime of a file in a bucket is in whole seconds: some answers of the
// server have no more, and the cache would see a change.
func (o *guardedObject) ModTime(ctx context.Context) time.Time {
	t := o.cur().ModTime(ctx)
	if o.f.inS3(o.Remote()) {
		return t.Truncate(time.Second)
	}
	return t
}

// SetModTime would copy a file in a bucket, for a time that nobody sees.
func (o *guardedObject) SetModTime(ctx context.Context, t time.Time) error {
	if o.f.inS3(o.Remote()) {
		return rfs.ErrorCantSetModTime
	}
	return o.cur().SetModTime(ctx, t)
}
