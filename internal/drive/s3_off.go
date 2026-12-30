//go:build no_s3

package drive

// HasS3 reports whether this build can use S3 (DISABLE_S3 in the Makefile).
const HasS3 = false

func s3Error(err error) error { return err }
