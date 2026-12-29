// Command drivethru-winres writes the Windows resource object (.syso) with
// DriveThru's icon (16-256 px) and version information. `go build` links a
// rsrc_windows_<arch>.syso in cmd/drivethru automatically, so drivethru.exe
// shows its icon in Explorer and in the Start menu. Pure Go, runs on Linux.
//
//	go run ./cmd/drivethru-winres -arch amd64 -version 0.0.1 -o cmd/drivethru/rsrc_windows_amd64.syso
package main

import (
	"flag"
	"fmt"
	"image"
	"os"

	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"

	"github.com/dirkpetersen/drivethru/internal/icon"
)

func main() {
	out := flag.String("o", "cmd/drivethru/rsrc_windows_amd64.syso", "output .syso file")
	arch := flag.String("arch", "amd64", "amd64 or arm64")
	ver := flag.String("version", "0.0.0", "file and product version (dotted numbers)")
	flag.Parse()
	if err := run(*out, *arch, *ver); err != nil {
		fmt.Fprintln(os.Stderr, "drivethru-winres:", err)
		os.Exit(1)
	}
}

func run(out, arch, ver string) error {
	a, ok := map[string]winres.Arch{"amd64": winres.ArchAMD64, "arm64": winres.ArchARM64}[arch]
	if !ok {
		return fmt.Errorf("unsupported arch %q", arch)
	}
	var imgs []image.Image
	for _, n := range []int{16, 24, 32, 48, 64, 128, 256} {
		imgs = append(imgs, icon.Image(n, icon.Blue))
	}
	ico, err := winres.NewIconFromImages(imgs)
	if err != nil {
		return err
	}
	rs := winres.ResourceSet{}
	if err := rs.SetIcon(winres.ID(1), ico); err != nil {
		return err
	}
	var vi version.Info
	vi.SetFileVersion(ver)
	vi.SetProductVersion(ver)
	for k, v := range map[string]string{
		version.ProductName:      "DriveThru",
		version.FileDescription:  "DriveThru: a folder on an SSH server as a drive",
		version.OriginalFilename: "drivethru.exe",
		version.LegalCopyright:   "MIT License",
	} {
		if err := vi.Set(version.LangDefault, k, v); err != nil {
			return err
		}
	}
	rs.SetVersionInfo(vi)
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	if err := rs.WriteObject(f, a); err != nil {
		f.Close()
		os.Remove(out)
		return err
	}
	return f.Close()
}
