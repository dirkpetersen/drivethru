//go:build !no_s3

package drive

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/smithy-go"
	_ "github.com/rclone/rclone/backend/s3" // registers the s3 backend
	rfs "github.com/rclone/rclone/fs"
)

// HasS3 reports whether this build can use S3 (DISABLE_S3 in the Makefile).
const HasS3 = true

// s3Error adds one of the reasons above to err.
func s3Error(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, rfs.ErrorDirNotFound) {
		return ErrS3NoBucket
	}
	// The AWS code has no common type for these: a missing or expired file of
	// "aws sso login", and a sign-in that the service has ended.
	if t := err.Error(); strings.Contains(t, "SSO session") || strings.Contains(t, "SSO token") {
		return ErrS3SignIn
	}
	var api smithy.APIError
	if errors.As(err, &api) {
		switch api.ErrorCode() {
		case "UnauthorizedException": // of the sign-in service; S3 has no such answer
			return ErrS3SignIn
		case "InvalidAccessKeyId", "SignatureDoesNotMatch", "InvalidToken", "ExpiredToken", "UserSuspended", "InvalidSecurity":
			return fmt.Errorf("%w (%s)", ErrS3Keys, api.ErrorCode())
		case "AccessDenied", "Forbidden", "AllAccessDisabled", "AccountProblem":
			return fmt.Errorf("%w (%s)", ErrS3Denied, api.ErrorCode())
		case "NoSuchBucket", "InvalidBucketName":
			return ErrS3NoBucket
		case "RequestTimeTooSkewed":
			return errors.New("the clock of this computer is wrong. Set the right time, then try again")
		}
	}
	var resp *awshttp.ResponseError
	if errors.As(err, &resp) && resp.HTTPStatusCode() == http.StatusForbidden {
		return ErrS3Denied
	}
	return err
}
