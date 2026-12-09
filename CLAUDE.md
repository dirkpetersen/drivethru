# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What DriveThru is

A Go tray (Windows, Linux) and menu bar (macOS) app that shows ONE folder on an SSH server as a drive: `T:` on Windows (network mode, label `\\service\share`), `/Volumes/<service>` or `~/<service>` on macOS (rclone NFS mount), `~/<service>` on Linux (FUSE). It embeds rclone v1.76 as a library (sftp backend, VFS cache, mount). README.md is the user-facing description; keep it true to the code.

## Owner decisions (2026-12-08)

- Base the function on `~/gh/yeetl`. Its packages were copied (not imported: they are `internal/`) and renamed: `internal/sshx`, `internal/sshconfig`, `internal/install`, `internal/textsafe`. yeetl-only parts (sites, Run:ai, broker, shell, SOCKS, port forward, startup timing) are removed.
- SSH as in yeetl: Go-native `x/crypto/ssh`, never the `ssh` binary; one authenticated connection reused for everything; bastion hosts through a ProxyJump chain.
- rclone is used as a Go library, never as a subprocess.
- Platforms: Windows, macOS and Linux. Windows was built first.
- Single-file install: the binary copies itself to `~/.local/bin/drivethru(.exe)`, starts that copy and exits; the copy runs in the tray.
- One drive only. Windows letter defaults to `T`. `service` defaults to the host's first label; `root` defaults to the home folder.
- WinFsp: if missing, say that admin rights are needed, download the newest MSI from the WinFsp GitHub releases (SHA-256 digest checked), run `msiexec` elevated (UAC).
- Sign-in and setup UI: small native dialogs (WinForms via PowerShell and MessageBox on Windows, osascript on macOS, zenity/kdialog on Linux). No Wails, no WebView.
- rclone settings come from the rclone mount/VFS docs and must work with MS Office files (see `vfsSettings` in `internal/drive/mount.go` and the README table).
- Linux packages on this machine are installed with `mom install -y <pkg>`.

## Architecture

- `cmd/drivethru/main.go`: subcommands. No args: self-install, then the tray. `ssh-helper`: `sshx.Serve`, the per-user process that holds SSH logins on a unix socket (`~/.local/state/drivethru/ssh-v1.sock`, AF_UNIX on Windows too) and exits 10 min after its last client. `ssh-exec <alias> -s sftp`: the command rclone's sftp backend runs as its "external ssh"; it relays one SFTP session over the helper's connection and never asks questions.
- `cmd/drivethru/tray.go`: tray menu, setup dialogs, connect/disconnect. Connect = WinFsp check, `sshx.Connect` (spawns the helper if needed; the helper relays sign-in questions back to the tray's `prompter`, which shows dialogs), then `drive.Mount` with `[exe, "ssh-exec", alias]`. An `sshx.Keeper` holds the helper open while the tray runs, so idle periods do not drop the login. `watch` checks every 30 s with `ConnectCached` and signs in again when the login was lost. A lock file (`tray.lock`) allows one tray per user.
- `internal/drive`: `drive.json` settings, `SetupSSH` (writes the host to `~/.ssh/config.d/drivethru` and the `Include` in `~/.ssh/config`; reuses the user's own alias when one exists), `Mount` (sftp Fs + VFS + mountlib with options built from rclone defaults, so `RCLONE_*` env vars change nothing; rclone config path is `/dev/null`). `Unmount` waits up to 1 min for pending uploads (`VFS.WaitForWriters`) like `rclone mount` does at exit. The `local` backend must stay imported: the VFS cache needs it, and without it rclone silently disables the cache.
- `internal/autostart`: "Start when I log in" (HKCU Run value, LaunchAgent plist, XDG autostart entry). Turned on at first run.
- `internal/dialog.Notice`: non-blocking sign-in notice (Duo push) that the prompter closes when the wait ends.
- `cmd/drivethru-winres`: writes `cmd/drivethru/rsrc_windows_*.syso` (icon and version info; gitignored); `make windows` runs it. The icon is drawn in code (`internal/icon`); `assets/banner.svg` is the README banner and `assets/social-preview.png` the repo social preview.
- Mount method per OS: `cmount` (Windows, needs build tag `cmount`, no cgo), `nfsmount` (macOS), `mount` (Linux). macOS needs cgo only for the systray.
- Deliberate change from yeetl: `sshx.Dial` offers default key files and agent keys to every host, not only key-only hosts (`capSigners` still limits the count).

## Build and test

```
make check                                   # the gate: gofmt, vet (also windows+cmount, darwin), tests
make windows linux                           # dist/ binaries, CGO_ENABLED=0
make mac                                     # universal binary, macOS only (cgo)
make live TARGET=$USER@localhost             # end-to-end: helper, agent login, FUSE mount, Word file, LibreOffice
make live TARGET=peterdir@shell.hpc.oregonstate.edu   # same against the owner's real server (alias osujump)
go test ./internal/sshx -run TestDial        # one package / one test
```

- Live tests (`cmd/drivethru/live_test.go`) run only with `DRIVETHRU_LIVE=user@host`, use a temp HOME (so `~/.ssh` is untouched), need a key in the SSH agent, and create and remove a `drivethru-live-*` folder in the remote home.
- CI: `.github/workflows/ci.yml` (check, cross builds, govulncheck, live test against a local sshd with LibreOffice, macOS build). `release.yml` on a `v*` tag builds all binaries and publishes a GitHub release with `SHA256SUMS`.
- Not tested on real Windows or macOS yet: the WinForms/osascript dialogs, WinFsp install, the `T:` mount and the macOS NFS mount.
