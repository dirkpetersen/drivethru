<p align="center"><img src="assets/banner.svg" alt="DriveThru: grab your files to go. A folder on your SSH server as a drive, on Windows, macOS and Linux." width="100%"></p>

<p align="center">
  <a href="https://github.com/dirkpetersen/drivethru/actions/workflows/ci.yml"><img src="https://github.com/dirkpetersen/drivethru/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="https://github.com/dirkpetersen/drivethru/releases/latest"><img src="https://img.shields.io/github/v/release/dirkpetersen/drivethru" alt="Latest release"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue" alt="MIT License"></a>
</p>

# 🚗 DriveThru

**Grab your files to go.**

DriveThru is a small tray and menu bar app for **Windows, macOS and Linux** that shows a folder on an SSH server as an ordinary drive. Pull up, enter your server, and your remote folder shows up in File Explorer as `T:` (or in Finder and your file manager). No command line, no config files, no "mounting."

Under the hood it is written in Go and embeds [rclone](https://rclone.org) as a library.

> *"Would you like SSH with that?"*

---

## ✨ Features

- **One drive, not a mount.** Your remote folder appears as drive `T:` on Windows (shown as `\\service\folder`, like a network drive), and as a folder on macOS and Linux. It works in Office, Explorer, Finder and every other app.
- **Lives in the tray / menu bar.** One click to connect or disconnect; the icon turns blue when the drive is connected.
- **SSH first.** Connect to HPC clusters and Linux servers over SSH with your SSH agent, your key files or a password, with Duo-style two-factor sign-in.
- **Bastion hosts.** Reach servers that sit behind a jump host.
- **Signs in once.** One authenticated SSH connection carries all file traffic, so you approve a Duo push once, not for every file.
- **Reconnects on its own.** Laptop went to sleep or Wi-Fi dropped? DriveThru signs in again (silently if you use keys).
- **Starts when you log in** (on by default, a checkbox in the menu), so your drive is waiting when you sign in.
- **Office ready.** rclone's full VFS cache keeps the files you open on your disk, so Word, Excel and PowerPoint open, edit and save files like on a local drive.
- **A single file.** Download one program; it copies itself to your `.local/bin` folder and starts in the tray.

## 📋 Requirements

| | Windows | macOS | Linux |
|---|---|---|---|
| **OS** | Windows 10 or 11 (x64 or ARM64) | macOS 12 or later (Apple Silicon or Intel) | x64 or ARM64 with a system tray |
| **Extra software** | [WinFsp](https://winfsp.dev). DriveThru offers to download and install it; this needs administrator rights once. | Nothing (uses the NFS client built into macOS) | FUSE (`fusermount3`), and `zenity` or `kdialog` for the dialogs |

## 📦 Installation

Download the file for your computer from the [Releases](../../releases) page and run it:

| Computer | File |
|---|---|
| Windows (most PCs) | `drivethru-windows-amd64.exe` |
| Windows on ARM | `drivethru-windows-arm64.exe` |
| Mac | `drivethru-macos` |
| Linux | `drivethru-linux-amd64` or `drivethru-linux-arm64` |

At first start DriveThru copies itself to `~/.local/bin/drivethru` (`%USERPROFILE%\.local\bin\drivethru.exe` on Windows), adds a Start menu or applications menu entry, and starts from there in the tray. You can delete the downloaded file afterwards. No administrator rights are needed, except to install WinFsp on Windows.

The release files are not yet code-signed. On Windows, SmartScreen may ask you to confirm ("More info", then "Run anyway"). On macOS, right-click the file and choose **Open** the first time, or run `xattr -d com.apple.quarantine drivethru-macos`.

## 🚀 Quick start

1. Start DriveThru. It asks for your drive:
   - **SSH server:** `login.cluster.example.edu`
   - **User name:** your user name on that server
   - **Bastion (jump) host:** only if you must go through one first, for example `me@bastion.example.edu`
   - **Service name:** the name the drive shows as, `\\service\folder` (default: the first part of the server name)
   - **Folder:** leave empty for your home folder, or a path such as `/projects/mylab`
   - **Drive letter** (Windows): `T` by default
2. Sign in. With an SSH key there are no questions. Otherwise enter your password and approve the two-factor request.
3. Your files are in:
   - **Windows:** File Explorer, drive `T:`
   - **macOS:** `/Volumes/<service>` (or `~/<service>` when that cannot be made)
   - **Linux:** `~/<service>`

Click the tray icon for **Open drive**, **Disconnect**, **Change drive…**, **Start when I log in** and **Quit**.

When the server sends a two-factor request, DriveThru shows a small window that says so, until you approve it on your phone.

## 🔑 Sign-in

DriveThru uses its own SSH client (Go, no `ssh` program needed) and tries, in order:

1. Keys named by `IdentityFile` in your SSH config, then your default key files (`~/.ssh/id_ed25519`, `id_ecdsa`, `id_rsa`)
2. Keys in a running SSH agent (Windows OpenSSH agent, `ssh-agent` on macOS and Linux)
3. Your password, then two-factor (DriveThru picks Duo Push and waits for your approval)

Passwords are never written to disk. On first contact DriveThru shows the server's fingerprint and asks you to confirm it, then remembers it in `~/.ssh/known_hosts`.

DriveThru writes its server entry in OpenSSH format to `~/.ssh/config.d/drivethru` and includes it from `~/.ssh/config` (a backup is made first), so `ssh drivethru-<service>` works in a terminal too. If you already have a `Host` entry for the server, DriveThru uses yours and does not change it.

## ⚙️ Files

| What | Windows | macOS | Linux |
|------|---------|-------|-------|
| Drive settings | `%APPDATA%\DriveThru\drive.json` | `~/Library/Application Support/DriveThru/drive.json` | `~/.config/DriveThru/drive.json` |
| SSH entry | `%USERPROFILE%\.ssh\config.d\drivethru` | `~/.ssh/config.d/drivethru` | `~/.ssh/config.d/drivethru` |
| File cache | `%LOCALAPPDATA%\DriveThru\` | `~/Library/Caches/DriveThru/` | `~/.cache/DriveThru/` |
| Log | `%USERPROFILE%\.local\state\drivethru\drivethru.log` | `~/.local/state/drivethru/drivethru.log` | `~/.local/state/drivethru/drivethru.log` |

### Cache settings

From the rclone [mount](https://rclone.org/commands/rclone_mount/) and VFS documentation, chosen for Office and for slow links:

| Setting | Value | Why |
|---|---|---|
| `vfs-cache-mode` | `full` | Office opens files for read and write, seeks, and saves through a temp file and a rename. Files you read stay on disk, so the next open is local. |
| `vfs-cache-max-age` | `24h` | Files you used today stay cached. |
| `vfs-cache-max-size` | `10Gi` | Upper limit for the cache. |
| `vfs-cache-min-free-space` | `2Gi` | Never fill your disk. |
| `vfs-write-back` | `5s` | Saves go to the server 5 seconds after the file is closed. On disconnect DriveThru waits up to a minute for them. |
| `dir-cache-time` | `1m` | New files on the server show up within a minute. |
| `vfs-fast-fingerprint` | on | SFTP checksums would read the whole file. |
| `network-mode` (Windows) | on | Windows treats `T:` as a network drive. |

## 🛠️ Building from source

Requires Go 1.26+.

```bash
git clone https://github.com/dirkpetersen/drivethru.git
cd drivethru
make check      # format, vet, tests, Windows and macOS vet
make windows    # dist/drivethru-windows-{amd64,arm64}.exe (no cgo needed)
make linux      # dist/drivethru-linux-{amd64,arm64}
make mac        # dist/drivethru-macos, universal (on a Mac: the menu bar needs cgo)
```

End-to-end test against a real SSH server (Linux or macOS, key login through the SSH agent):

```bash
make live TARGET=you@server.example.edu
```

It mounts a new folder in your home folder on the server, saves and opens a Word file the way Office does (with LibreOffice when installed), checks the server copy, and removes the folder.

## 🧱 How it works

```
┌──────────────────────────────────────────────┐
│  Tray / menu bar (fyne systray) + dialogs    │
├──────────────────────────────────────────────┤
│  SSH helper: one signed-in connection,       │  agent, keys, password, Duo, bastion
│  shared by every file transfer               │
├──────────────────────────────────────────────┤
│  rclone (embedded): sftp backend + VFS cache │  through "drivethru ssh-exec"
├───────────────┬───────────────┬──────────────┤
│  Windows      │  macOS        │  Linux       │
│  WinFsp → T:  │  NFS → folder │  FUSE        │
└───────────────┴───────────────┴──────────────┘
```

rclone runs inside DriveThru. Each SFTP session it opens runs `drivethru ssh-exec`, which goes through the SSH helper's existing connection, so there is only one sign-in.

## ❓ FAQ

**Is this the same as mapping a network drive?**
From your point of view, yes. It works with any SSH server, where Windows' "Map network drive" needs an SMB server.

**Do my files get copied to my laptop?**
Only the ones you open, into a local cache to make things fast. Changes are written back to the server.

**Can I use it offline?**
No. The drive is a live view of the server.

**Why "DriveThru"?**
Because nobody wants to "mount a remote filesystem." Everyone knows how to grab something at the drive-thru.

## 🤝 Contributing

Issues and pull requests are welcome. Please open an issue first for larger changes so we can talk it through.

## 📄 License

DriveThru is released under the MIT License. See [LICENSE](LICENSE).

It builds on [rclone](https://github.com/rclone/rclone) (MIT), [fyne systray](https://github.com/fyne-io/systray) (Apache-2.0) and, on Windows, [WinFsp](https://github.com/winfsp/winfsp) (GPLv3 with FLOSS exception). See their projects for details.
