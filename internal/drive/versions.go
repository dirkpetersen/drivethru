package drive

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"time"

	rfs "github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/lib/version"

	"github.com/dirkpetersen/drivethru/internal/awsconf"
)

// Why a bucket has no earlier versions to show.
var (
	ErrS3NoVersions     = errors.New("this bucket keeps no earlier versions: versioning is not turned on for it. Whoever manages the bucket can turn it on; versions are kept from then on")
	ErrS3VersionsDenied = errors.New("your access keys may not read the earlier versions in this bucket. Ask whoever manages the bucket for the right to list and read versions")
)

// bucketHistory finds the earlier versions that a bucket with versioning
// keeps of its files. It has no snapshots: each file has versions of its own,
// so there is no folder as it was at one time, and Tree does not work.
type bucketHistory struct {
	ctx context.Context
	// f is a remote of its own, not the one of the drive: rclone lists old
	// versions only with the setting "versions", and then as files with the
	// time in their names (a-v2026-12-30-101500-000.txt), which the drive
	// must not show. Only List and Open are used.
	f rfs.Fs
}

// OpenS3History reads the earlier versions in the bucket of s. It works
// until ctx ends.
func OpenS3History(ctx context.Context, p awsconf.Profile, s Service) (*History, error) {
	if !HasS3 {
		return nil, errNoS3
	}
	root := s.Bucket + "/"
	if s.Root != "" {
		root += s.Root + "/"
	}
	f, err := openS3With(ctx, p, nil, root, map[string]string{"versions": "true"})
	if err != nil {
		return nil, s3Error(err)
	}
	ctx = s3Context(ctx)
	if cmd := f.Features().Command; cmd != nil {
		status, err := cmd(ctx, "versioning", nil, nil)
		// Without the right to ask, the listing shows whether there are versions.
		if err = s3Error(err); err != nil && !errors.Is(err, ErrS3Denied) {
			return nil, err
		}
		if err == nil && fmt.Sprint(status) == "Unversioned" { // "Suspended" still has the old ones
			return nil, ErrS3NoVersions
		}
	}
	return &History{bucket: &bucketHistory{ctx, f}, stop: func() {}, base: "/" + path.Join(s.Bucket, s.Root)}, nil
}

// folder lists dir with one request per 1000 versions in it: the service is
// asked for this folder only, never for all versions of the bucket.
func (b *bucketHistory) folder(dir string) ([]HistoryEntry, error) {
	entries, err := b.f.List(b.ctx, dir)
	if errors.Is(err, rfs.ErrorDirNotFound) {
		return nil, nil
	}
	if err = s3Error(err); errors.Is(err, ErrS3Denied) {
		return nil, ErrS3VersionsDenied
	}
	if err != nil {
		return nil, err
	}
	dirs, files := map[string]bool{}, map[string]*HistoryEntry{}
	file := func(name string) *HistoryEntry {
		if files[name] == nil {
			files[name] = &HistoryEntry{Name: name, Deleted: true} // until the current one comes
		}
		return files[name]
	}
	for _, e := range entries {
		name := path.Base(e.Remote())
		o, ok := e.(rfs.Object)
		if !ok {
			dirs[name] = true
			continue
		}
		at := o.ModTime(b.ctx)
		// rclone gives every version but the current one its time as a
		// part of the name. A current file can have such a name by itself,
		// but then not with the time of its own upload.
		if named, plain := version.Remove(name); !named.IsZero() && named.Equal(at.Truncate(time.Millisecond)) {
			if plain != "" { // "": an old marker of the folder itself
				e := file(plain)
				e.Versions = append(e.Versions, Version{Size: o.Size(), Time: at, object: o})
			}
			continue
		}
		file(name).Deleted = false
	}
	var list []HistoryEntry
	for name := range dirs {
		list = append(list, HistoryEntry{Name: name, Dir: true})
	}
	for _, e := range files {
		slices.SortFunc(e.Versions, func(a, b Version) int { return b.Time.Compare(a.Time) })
		list = append(list, *e)
	}
	sortEntries(list)
	return list, nil
}

// SignInText says how to sign in again with the profile login.
func SignInText(login string) string {
	return "you are not signed in to AWS, or the sign-in has expired. Open a terminal and run: aws sso login --profile " + login
}

// signInReason says why the upload of name failed with err, when the reason
// is a sign-in that the user can repeat. The file waits in the cache, and
// rclone tries again, also after the user signed in: the AWS code reads the
// files of "aws sso login" each time it needs new keys.
func (f *guardedFs) signInReason(name string, err error) string {
	login := f.logins[serviceIn(f.logins, name)]
	if login == "" {
		return ""
	}
	if e := s3Error(err); errors.Is(e, ErrS3SignIn) || errors.Is(e, ErrS3Keys) {
		return SignInText(login)
	}
	return ""
}
