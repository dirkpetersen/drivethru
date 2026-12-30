package drive

import (
	"context"
	"errors"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"

	rfs "github.com/rclone/rclone/fs"
	"golang.org/x/time/rate"
)

// The upload speed limit is DriveThru's own, in front of every upload
// (guardedFs.upload). rclone's --bwlimit does not do it: with a limit for
// uploads only it slows just HTTP connections, so S3 but not SFTP, which
// goes through DriveThru's ssh-exec. With one limit for both directions it
// also slows opening files (fs/accounting/token_bucket.go, v1.76.1).

const (
	// MinUploadLimit is the lowest limit, in bytes per second.
	MinUploadLimit = 1 << 10
	minBurst       = 4 << 10
)

// SetUploadLimit lets all uploads together send at most perSecond bytes per
// second; 0 means no limit. It also changes uploads that are running. Mount
// sets it from the drive's settings.
func (g *Guard) SetUploadLimit(perSecond int64) {
	if perSecond <= 0 {
		if g.limit.Swap(nil) != nil {
			rfs.Logf(nil, "upload speed: no limit")
		}
		return
	}
	perSecond = max(perSecond, MinUploadLimit)
	if l := g.limit.Load(); l != nil && l.Limit() == rate.Limit(perSecond) {
		return
	}
	// Pieces of an eighth of a second keep the speed even.
	g.limit.Store(rate.NewLimiter(rate.Limit(perSecond), max(int(perSecond/8), minBurst)))
	rfs.Logf(nil, "upload speed: at most %s", SpeedText(perSecond))
}

// upload returns in for an upload: what is read from it is counted, and not
// faster than the limit allows.
func (f *guardedFs) upload(ctx context.Context, in io.Reader) io.Reader {
	return &uploadReader{ctx: ctx, in: in, f: f}
}

type uploadReader struct {
	ctx context.Context
	in  io.Reader
	f   *guardedFs
}

func (r *uploadReader) Read(p []byte) (int, error) {
	l := r.f.g.limit.Load()
	if l != nil && len(p) > l.Burst() {
		p = p[:l.Burst()] // the limiter gives no more at once
	}
	n, err := r.in.Read(p)
	r.f.sent.Add(int64(n))
	if l != nil && n > 0 {
		if werr := l.WaitN(r.ctx, n); werr != nil && r.ctx.Err() != nil && err == nil {
			err = r.ctx.Err() // canceled: the file changed, or the drive goes
		}
	}
	return n, err
}

var speedForm = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?|\.[0-9]+)(?:([kmg])(?:i?b)?)?(?:/s)?$`)

// ParseSpeed reads an upload speed as typed: a number of MiB per second (2,
// 0.5), or with a unit (500K, 2M, 2 MiB/s). It returns bytes per second;
// nothing, 0 and off mean no limit, which is 0.
func ParseSpeed(s string) (int64, error) {
	s = strings.ReplaceAll(strings.ToLower(strings.Join(strings.Fields(s), "")), ",", ".")
	switch s {
	case "", "off", "none", "no":
		return 0, nil
	}
	m := speedForm.FindStringSubmatch(s)
	if m == nil {
		return 0, errors.New("the speed must be a number of MiB per second, for example 2 or 0.5, or with a unit, for example 500K")
	}
	n, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, err
	}
	switch m[2] {
	case "k":
		n *= 1 << 10
	case "g":
		n *= 1 << 30
	default:
		n *= 1 << 20
	}
	switch {
	case n == 0:
		return 0, nil
	case n < MinUploadLimit:
		return 0, errors.New("the lowest speed limit is 1 KiB per second (1K). Leave it empty for no limit")
	case n > 1<<50:
		return 0, errors.New("this speed is too high. Leave it empty for no limit")
	}
	return int64(n), nil
}

// SpeedText is perSecond bytes per second for the user, for example
// "2 MiB/s". ParseSpeed reads it.
func SpeedText(perSecond int64) string {
	unit, name := float64(1<<20), " MiB/s"
	if perSecond < 1<<20 {
		unit, name = 1<<10, " KiB/s"
	}
	return strconv.FormatFloat(math.Round(float64(perSecond)/unit*100)/100, 'f', -1, 64) + name
}
