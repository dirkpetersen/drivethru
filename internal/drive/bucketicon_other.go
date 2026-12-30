//go:build !(cmount && (windows || (darwin && cgo)))

package drive

// BucketIcon is the icon of S3 buckets, which only the Windows drive shows.
var BucketIcon string
