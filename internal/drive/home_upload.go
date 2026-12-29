//go:build home_upload

package drive

// HomeNoUpload reports whether this build stores no new files in the user's
// home directory on a server. Files that are there can be edited.
const HomeNoUpload = false
