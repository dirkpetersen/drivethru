# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What DriveThru is

A Go tray (Windows, Linux) and menu bar (macOS) app that shows folders on SSH servers ("services") as ONE drive with a folder per service: `T:` on Windows (network mode, `\\sshfs\DriveThru`), `/Volumes/drivethru` or `~/drivethru` on macOS (macFUSE if installed, else rclone NFS mount), `~/drivethru` on Linux (FUSE). It embeds rclone v1.76.1 as a library (sftp and combine backends, VFS cache, mount). README.md is the user-facing description; keep it true to the code.

## Owner decisions (2026-12-08)

- Base the function on `~/gh/yeetl`. Its packages were copied (not imported: they are `internal/`) and renamed: `internal/sshx`, `internal/sshconfig`, `internal/install`, `internal/textsafe`. yeetl-only parts (sites, Run:ai, broker, shell, SOCKS, port forward, startup timing) are removed.
- SSH as in yeetl: Go-native `x/crypto/ssh`, never the `ssh` binary; one authenticated connection reused for everything; bastion hosts through a ProxyJump chain.
- rclone is used as a Go library, never as a subprocess.
- Platforms: Windows, macOS and Linux. Windows was built first.
- Single-file install: the binary copies itself to `~/.local/bin/drivethru(.exe)`, starts that copy and exits; the copy runs in the tray.
- One drive letter for all services (2026-12-28): `\\sshfs\DriveThru` (so Explorer shows "DriveThru" first), one folder per service. The Windows letter defaults to the first free one counting down from `T`. A service's name defaults to the host's first label; its root defaults to the home folder.
- Files on the drive belong to the user's real account (2026-12-28), never to an ID that WinFsp derives.
- The Enterprise edition is the default build (2026-12-28). It installs and runs only on managed computers (`internal/managed`) and uses one user name everywhere, also for bastions (`signInName`, `enforceAccount`). Since 2026-12-29: the account of the computer when it is the organization's (`managed.OrgAccount`: always on Windows, where nobody is ever asked; Macs with Platform SSO; Linux domain accounts), and `--username` is ignored then. Otherwise the user is asked once (`askAccount`), and the answer is `account` in `drive.json`. No build option for this. Build tag `standard` (`ENTERPRISE=false` / `-Enterprise false`) gives the edition without these limits. Test both: `go test -tags standard ./...`. Any organization's managed computer is accepted, and GitHub releases contain only the Enterprise edition.
- Signs of a managed computer (2026-12-29, `rules` per OS in `internal/managed`), one is enough. Windows: domain, Entra ID or Defender for Endpoint (MDE). macOS: Platform SSO, Jamf, Intune or MDE, and MDM enrollment as before. Linux: domain or MDE. MDE must run and be onboarded to an organization.
- Menu (2026-12-28): the services are in the main menu between two separators, with "Add Service…" last. Adding asks step by step; changing shows all fields in one dialog.
- `--unattended` (2026-12-28, `cmd/drivethru/setup.go`) never shows a window. Without administrator rights to install a missing WinFsp it fails silently. `Start-Process -Wait` never returns, because it also waits for the tray: use `WaitForExit`. Interactively, the user is told to become an administrator before the UAC prompt comes.
- No new files in the home directory (2026-12-28): on by default, also for folders below it; build tag `home_upload` (`HOME_NO_UPLOAD=false` / `-HomeNoUpload false`) turns it off. A copy is refused when the file is created, with a friendly message; editing in place must keep working, also for programs that save through a temporary file and a rename.
- umask 007 (2026-12-28) on the server, not only in the mount: `sshx.execSFTP` runs `sftp-server` under it and falls back to the sftp subsystem.
- Ransomware warning (2026-12-28): 5 files that suddenly look encrypted stop all changes and ask "Is this what you intended?"; the user can dismiss it, also in the Enterprise edition, but only by typing the word yes (any case), never by a click. Only this trigger was chosen, no limits on the number of changed files.
- Tray icon colors (2026-12-28): blue = connected, orange = files wait for upload, green = uploading, red = problem (failed upload, lost service, ransomware hold), gray = not connected. `state` in `tray.go` decides; `watchUploads` polls rclone's upload queue every 0.5 s.
- Tooltip (2026-12-29): while uploading, percent and MiB/s (`internal/drive/progress.go`: queue sizes from rclone, bytes counted in `guardedFs`). Only the tooltip, not the menu, changes with every tick. systray has no tooltip on Linux.
- Cache limits (2026-12-29, `internal/drive/cache.go`): the size is half of the free disk space at each connect, with the cache itself counted as free, or else it would shrink at every start. The three `--vfs-cache-*` options override it and are kept in `drive.json`; `auto` resets one.
- Disconnecting (2026-12-29, `editing.go`): warn only for files that are open for writing, never because Explorer shows the drive. `mayDisconnect` asks in everything the user starts; changes by `--unattended` do not ask.
- Bastion (2026-12-29): one password question for the whole ProxyJump chain (`sharedPassword` in `sshx.go`): in memory while the chain is dialed, same user name only, and asked again when a hop refuses it.
- About (2026-12-28, `about.go`) is the last menu item: version, credits, and an upgrade from the latest GitHub release (`internal/release`, SHA-256 digest required). `watchReleases` also looks once a day (2026-12-29) and tells the user once per version (`told-version` in the state folder), not when `noUpgrade` has a reason. The WinFsp notice and link in About and README are a condition of its license: keep them word for word.
- macFUSE (2026-12-29): best-effort detection (`internal/drive/macfuse.go`), the kernel extension first. When it does not work and FSKit is there (macOS 15.4, macFUSE 5), the user chooses between FSKit, with a warning that it may not be mature, and NFS (`askFSKit`; owner, later on 2026-12-29, before: never FSKit). Older than 5.5.0: ask to upgrade, but go on. When found, the user is asked once, with Yes (recommended) as the default; the answer is `mac_mount` (`macfuse`, `fskit` or `nfs`) in `drive.json` and **Use macFUSE** in the menu. `--unattended` uses it without asking, `--no-mac-fuse` prevents that. If it does not work, NFS takes over and the menu says so. DriveThru never installs macFUSE (license).
- Reconnecting (2026-12-29, `reconnect.go`): only `sshx.ErrUnreachable` (nothing asked, no password or 2FA push sent) is tried again by itself, with growing pauses. When the server refused, `gaveUp`: never retry, or accounts get locked and phones flooded. The drive stays mounted. Accepted passwords stay in the tray's memory until it quits (`passwords`, by alias and host), never on disk.
- Shutdown (2026-12-29, `internal/shutdown`): Windows by a window procedure in front of systray's (it also hides `WM_ENDSESSION` with FALSE, on which systray would quit), macOS by `applicationShouldTerminate:` added to systray's delegate, Linux by a logind inhibitor. Call `quit()`, never `systray.Quit()`, or macOS asks.
- Earlier versions (2026-12-29, `internal/drive/history.go`, `restore.go`): read over SFTP, not through the drive. Ceph's `.snap` is not listed but opens by name, so never look for snapshot folders in a listing. Restored files are stored through the VFS (`Mounted.Store`), so guard and home rule apply; never through the mount point, which can freeze the process that serves it.
- Report a problem (2026-12-29, `report.go`, `internal/mail`): a file in Downloads, then an email draft. Never send, never sign in for the test.
- Linux needs `fuse3`: `bazil.org/fuse` runs only `fusermount3`. `ensureWinFsp` checks it.
- WinFsp: if missing, say that admin rights are needed, download the newest MSI from the WinFsp GitHub releases (SHA-256 digest checked), run `msiexec` elevated (UAC).
- Sign-in and setup UI: small native dialogs (WinForms via PowerShell and MessageBox on Windows, osascript on macOS, zenity/kdialog on Linux). No Wails, no WebView.
- rclone settings come from the rclone mount/VFS docs and must work with MS Office files (see `vfsSettings` in `internal/drive/mount.go` and the README table).
- Linux packages on this machine are installed with `mom install -y <pkg>`.

## Architecture

- `cmd/drivethru/main.go`: subcommands. No args: self-install, then the tray. `ssh-helper`: `sshx.Serve`, the per-user process that holds SSH logins on a unix socket (`~/.local/state/drivethru/ssh-v2.sock`, AF_UNIX on Windows too) and exits 10 min after its last client. `ssh-exec <alias> -s sftp`: the command rclone's sftp backend runs as its "external ssh"; it relays one SFTP session over the helper's connection and never asks questions.
- `cmd/drivethru/tray.go`: tray menu, setup dialogs, connect/disconnect. Connect = WinFsp check, `sshx.Connect` (spawns the helper if needed; the helper relays sign-in questions back to the tray's `prompter`, which shows dialogs), then `drive.Mount` with `[exe, "ssh-exec", alias]` per service. A service that fails is left out and the others are mounted; adding, changing or removing one mounts the drive again. An `sshx.Keeper` holds the helper open while the tray runs, so idle periods do not drop the login. `watch` (`reconnect.go`) checks every 30 s, and at once after sleep, with `ConnectCached` and signs in again when the login was lost. A lock file (`tray.lock`) allows one tray per user.
- `internal/drive`: `drive.json` settings, `SetupSSH` (writes the host to `~/.ssh/config.d/drivethru` and the `Include` in `~/.ssh/config`; reuses the user's own alias when one exists), `Mount` (one sftp remote per service, joined by rclone's `combine`, + VFS + mountlib with options built from rclone defaults, so `RCLONE_*` env vars change nothing; rclone config path is `/dev/null`). `Unmount` waits up to 1 min for pending uploads (`settle`), not with `VFS.WaitForWriters`: that also waits for files that Explorer only reads. `parse` still reads the one-service settings file of v0.0.1. The combine remote's name (`services`) and the service names are VFS cache paths: renaming them strands uploads that are still waiting. The `local` backend must stay imported: the VFS cache needs it, and without it rclone silently disables the cache.
- `internal/drive/home.go`: `homeRule` decides about new names (`temporary` lists what programs make while saving); `serverHome` asks the server for real paths, so links out of the home directory accept files. The VFS has no hook for this, so `mount_{windows,linux,darwin}.go` have DriveThru's own mount functions in place of rclone's `cmount`, `mount` and `nfsmount`: they put the rule in front of rclone's file systems. Compare them with rclone's when it is updated.
- `internal/drive/guard.go`: `Guard` wraps the combined remote. Uploads (`Put`) are checked after the write-back delay, before the server's file is replaced; deletes also look in the VFS cache for a new encrypted copy, because they are not delayed. `wrap` switches off every other way to write (`PutStream`, `OpenWriterAt`, …): keep it so, or changes bypass the guard. rclone ignores a refused delete of a file with a waiting upload, so the user sees it vanish, but the server keeps it. `encrypted.go` decides what looks encrypted.
- `internal/drive/security_windows.go`: hides names that start with a dot (WinFsp `dothidden`, 2026-12-28) and sets WinFsp `FileSecurity` to the signed-in account. Do not remove it: when the account and the PC are in different AD domains WinFsp names a wrong owner, the user lacks "write extended attributes", and Office opens files read-only.
- `mountFs` tries for about 30 s on Windows: the share name of the last drive can still be taken (status 80070050). For the same reason two copies of DriveThru cannot have a drive at the same time; the tests use their own name (`share`).
- `internal/autostart`: "Start when I log in" (HKCU Run value, LaunchAgent plist, XDG autostart entry). Turned on at first run.
- `internal/dialog` on Windows: start WinForms scripts through `formCommand`, never with `HideWindow`. Windows applies that to the first window shown, so the dialog is invisible and the app waits forever.
- `internal/dialog.Notice`: non-blocking sign-in notice (Duo push) that the prompter closes when the wait ends.
- `cmd/drivethru-winres`: writes `cmd/drivethru/rsrc_windows_*.syso` (icon and version info; gitignored); `make windows` runs it. The icon is drawn in code (`internal/icon`); `assets/banner.svg` is the README banner and `assets/social-preview.png` the repo social preview.
- SFTP tuning was measured (2026-12-28, 40 ms round trip): `chunk_size` 255Ki, `vfs_read_chunk_streams` and `multithread_upload` gave nothing or less, so rclone's defaults stay.
- `systray` can only append, so `buildMenu` rebuilds the whole menu when the services change. Removing an item closes its `ClickedCh`: check `ok`, or a removal looks like a click.
- Mount method per OS: `cmount` (Windows, needs build tag `cmount`, no cgo), macFUSE (`mount_macfuse.go`, tag `cmount` with cgo) with `nfsmount` as the fallback (macOS), `mount` (Linux). `mount_fuse.go` is what WinFsp and macFUSE share. The Mac build needs the macFUSE headers (`brew install --cask macfuse`, or `MACFUSE=false`); the library is loaded at run time, so the binary also runs without it. If the Mac binary is ever signed with the hardened runtime, it needs the entitlement to load other libraries.
- The macOS NFS server has no password: other users of the same Mac can reach the drive. macFUSE without `allow_other` does not have this problem.
- Deliberate change from yeetl: `sshx.Dial` offers default key files and agent keys to every host, not only key-only hosts (`capSigners` still limits the count).

## Build and test

Development must work on both Windows and Linux: keep `Makefile` and `make.ps1` in step, and tests passing on both.

```
make check                                   # the gate: gofmt, vet (also windows+cmount, darwin, standard edition), tests
make windows linux                           # dist/ binaries, CGO_ENABLED=0
make mac                                     # universal binary, macOS only (cgo)
make live TARGET=$USER@localhost             # end-to-end: helper, agent login, FUSE mount
make live TARGET=peterdir@shell.hpc.oregonstate.edu   # same against the owner's real server (alias osujump)
go test ./internal/sshx -run TestDial        # one package / one test
```

On Windows there is usually no `make`; `make.ps1` has the targets `check`, `test`, `windows` and `linux`, and vets for Linux and macOS too:

```
powershell -ExecutionPolicy Bypass -File make.ps1 check
```

- With plain `go` on Windows set `CGO_ENABLED=0` (cgofuse needs FUSE headers with cgo), and build with `-tags cmount`: without the tag it compiles, but the drive cannot mount.
- `.gitattributes` forces LF in the working tree, because gofmt rejects CRLF.
- Running a built binary installs it over `~/.local/bin/drivethru(.exe)` and starts the tray. A tray that is already running keeps the old code and holds `tray.lock`, so quit it first.
- Live tests (`cmd/drivethru/live_test.go`) run only on Linux and macOS with `DRIVETHRU_LIVE=user@host`, use a temp HOME (so `~/.ssh` is untouched), need a key in the SSH agent, and create and remove a `drivethru-live-*` folder in the remote home. `make live` (also in CI) runs both: `TestLiveMount` and the Word/LibreOffice test.
- CI: `.github/workflows/ci.yml` (check, cross builds, govulncheck, live test against a local sshd, `make.ps1 check` on Windows, macOS build). `release.yml` on a `v*` tag builds all binaries and publishes a GitHub release with `SHA256SUMS`.
- Release: add the changes to `docs/changelog.md`, merge to `main`, then push a tag `vX.Y.Z` (only when the owner asks). The file names in the Makefile are what the upgrade in About looks for (`releaseFile`), and the tag must be plain `vX.Y.Z` for `release.Newer`.
- After a release, set `VERSION` and `SHA256` (from its `SHA256SUMS`) in the script in `docs/deploy-macs.md` (Jamf, Intune). CI runs that script on a Mac, as root and as the user; GitHub's Macs have no MDM, so DriveThru must refuse there.
- Documentation site (2026-12-28, owner: Zensical): `docs/*.md` and `zensical.toml`, published to https://dirkpetersen.github.io/drivethru/ by `.github/workflows/docs.yml` on every push to `main`. Check with `pip install zensical==0.1.8` and `zensical build --clean --strict`. When behavior changes, update `docs/`, README.md and this file. `docs/images/icon-*.png` are `internal/icon` at 128 px.
- macOS: CI runs the live tests (NFS mount) and opens every dialog (`DRIVETHRU_DIALOGS=1`) on GitHub's Mac runners. GitHub's Macs cannot load the macFUSE kernel extension and have its FSKit extension turned off, so CI tests only that NFS takes over. Not tested by hand yet: the macFUSE drive itself, the menu bar, Finder, Office for Mac, two-factor sign-in, and on Windows the silent WinFsp install.
