<p align="center"><img src="assets/banner.svg" alt="DriveThru: grab your files to go. A folder on your SSH server as a drive, on Windows, macOS and Linux." width="100%"></p>

<p align="center">
  <a href="https://github.com/dirkpetersen/drivethru/actions/workflows/ci.yml"><img src="https://github.com/dirkpetersen/drivethru/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="https://github.com/dirkpetersen/drivethru/releases/latest"><img src="https://img.shields.io/github/v/release/dirkpetersen/drivethru" alt="Latest release"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue" alt="MIT License"></a>
</p>

# 🚗 DriveThru

**Grab your files to go.** &nbsp; 📖 **[Documentation](https://dirkpetersen.github.io/drivethru/)** · ⬇️ **[Download](https://github.com/dirkpetersen/drivethru/releases/latest)**

DriveThru is a small tray and menu bar app for **Windows, macOS and Linux** that shows folders on your SSH servers as one ordinary drive. Pull up, enter your server, and your remote folder shows up in File Explorer on `T:` (or in Finder and your file manager). No command line, no config files, no "mounting."

Under the hood it is written in Go and embeds [rclone](https://rclone.org) as a library.

> *"Would you like SSH with that?"*

---

## ✨ Features

- **One drive for all your servers.** Each service is a folder on the same drive: `T:\hpc`, `T:\lab`. Windows shows the drive as **DriveThru (\\rclone)**; on macOS and Linux it is a folder. It works in Office, Explorer, Finder and every other app.
- **Lives in the tray / menu bar.** One click to connect or disconnect; the color of the icon shows whether your files are uploaded.
- **SSH first.** Connect to HPC clusters and Linux servers over SSH with your SSH agent, your key files or a password, with Duo-style two-factor sign-in.
- **Bastion hosts.** Reach servers that sit behind a jump host.
- **Signs in once.** One authenticated SSH connection carries all file traffic, so you approve a Duo push once, not for every file.
- **Reconnects on its own.** Laptop went to sleep, Wi-Fi dropped or VPN off? DriveThru keeps trying and signs in again, with your keys or with the password you typed before (kept in memory only).
- **Earlier versions.** Get back an old or deleted file from the snapshots of your storage system (Ceph, NetApp, ZFS and others): right-click it in File Explorer, paste its path or browse the folders. Look at an old version first, or restore a whole folder. Hidden snapshot folders such as `.snap` also open on the drive, read-only.
- **Nothing left behind.** If you shut down while files are still being uploaded, you are asked whether you want to wait.
- **Starts when you log in** (on by default, a checkbox in the menu), so your drive is waiting when you sign in.
- **Office ready.** rclone's full VFS cache keeps the files you open on your disk, so Word, Excel and PowerPoint open, edit and save files like on a local drive.
- **Ransomware warning.** When files suddenly look encrypted, DriveThru stops all changes to the server and asks you first.
- **Made for organizations.** Runs on managed computers only, uses the user name of the organization, installs unattended, and upgrades from its **About** window.
- **A single file.** Download one program; it copies itself to your `.local/bin` folder and starts in the tray.

## 📋 Requirements

| | Windows | macOS | Linux |
|---|---|---|---|
| **OS** | Windows 10 or 11 (x64 or ARM64) | macOS 12 or later (Apple Silicon or Intel) | x64 or ARM64 with a system tray |
| **Extra software** | [WinFsp](https://winfsp.dev). DriveThru offers to download and install it; you must be an administrator for that, once. | Nothing: DriveThru uses [macFUSE](https://macfuse.github.io) if you have it (recommended on shared Macs; version 5.5.0 or newer, best with its kernel extension; DriveThru asks before it uses FSKit), else the NFS client built into macOS (read [the warning about shared Macs](https://dirkpetersen.github.io/drivethru/how-it-works/#shared-macs)) | The package `fuse3`, and `zenity` or `kdialog` for the dialogs ([how to install them](https://dirkpetersen.github.io/drivethru/install/#linux-packages)) |

## 📦 Installation

Download the file for your computer from the [Releases](../../releases) page and run it:

| Computer | File |
|---|---|
| Windows (most PCs) | `drivethru-windows-amd64.exe` |
| Windows on ARM | `drivethru-windows-arm64.exe` |
| Mac | `drivethru-macos` |
| Linux | `drivethru-linux-amd64` or `drivethru-linux-arm64` |

At first start DriveThru copies itself to `~/.local/bin/drivethru` (`%USERPROFILE%\.local\bin\drivethru.exe` on Windows), adds a **DriveThru** icon (Start menu on Windows, applications menu on Linux, `~/Applications` on macOS), and starts from there in the tray. You can delete the downloaded file afterwards. No administrator rights are needed, except to install WinFsp on Windows.

The release files are the Enterprise edition: they install only on a computer that an organization manages (any organization). For other computers, [build the standard edition](#enterprise-and-standard-edition) yourself.

The release files are not yet code-signed. On Windows, SmartScreen may ask you to confirm ("More info", then "Run anyway").

**On a Mac**, do not double-click the download: macOS would say that it cannot check the developer. Open Terminal, then copy and paste these 4 lines:

```bash
cd ~/Downloads
xattr -d com.apple.quarantine drivethru-macos
chmod +x drivethru-macos
./drivethru-macos
```

If the second line says `No such xattr`, all is well.

### Upgrading

DriveThru looks for a new release on GitHub once a day, downloads it in the background and asks you once whether to install it. You can also choose **About DriveThru…** at the bottom of the menu. For an upgrade, DriveThru downloads the file, checks its SHA-256 checksum, disconnects the drive and starts the new version. The standard edition has no release files, so build it again instead.

## 🚀 Quick start

1. Start DriveThru. It asks for your drive:
   - **SSH server:** `login.cluster.example.edu`
   - **User name:** your user name on that server (the Enterprise edition asks only when your computer does not know it, for example on a Mac without Platform SSO)
   - **Bastion (jump) host:** only if you must go through one first, for example `me@bastion.example.edu`
   - **Service name:** the name of its folder on the drive (default: the first part of the server name)
   - **Folder:** leave empty for your home folder, or a path such as `/projects/mylab`
   - **Drive letter** (Windows, first time only): the first free one counting down from `T`
2. Sign in. With an SSH key there are no questions. Otherwise enter your password and approve the two-factor request.
3. Your files are in:
   - **Windows:** File Explorer, `T:\<service>`
   - **macOS:** `/Volumes/drivethru/<service>` (or `~/drivethru/<service>` when that cannot be made)
   - **Linux:** `~/drivethru/<service>`

To add another server or folder, choose **Add Service…** in the menu. It appears next to the others on the same drive. Services on the same server with the same user name share one sign-in.

Click the tray icon for **Open drive**, **Waiting uploads…**, **Pause uploads for 1 hour** (saved files wait on your computer until **Resume uploads**, for example on a hotel or phone connection), **Disconnect**, your services (each with **Open**, **Restore earlier version…**, **Change…** and **Remove…**), **Add Service…**, **Advanced Config…** (with **Limit upload speed…**, and on Windows **Change drive letter…**), **Use macFUSE** (Macs that have it), **Start when I log in**, **Clear cache…**, **Report a problem…** (a file and an email draft for your IT support), **About DriveThru…** and **Quit DriveThru**. **Change…** shows all settings of a service in one window.

The color of the icon shows what happens with your files; the first line of the menu says it in words:

| Color | Meaning |
|---|---|
| Blue | Connected, everything is uploaded |
| Orange | Saved files are waiting to be uploaded (normally for about 5 seconds) |
| Green | Uploading |
| Red | A problem: an upload failed (DriveThru tries again), a service or the drive is not connected, or the ransomware warning stopped all changes |
| Gray | Not connected |

On Windows and macOS, point at the green icon to see the progress and the speed, for example *50%, 12.3 MiB/s*. Wait for blue before you open a file you just saved on another computer.

When the server sends a two-factor request, DriveThru shows a small window that says so, until you approve it on your phone.

## 🤖 Unattended setup

```
drivethru --unattended --ssh-server login.example.edu --service-name hpc --folder /projects/mylab
```

| Option | Default |
|---|---|
| `--ssh-server` | required the first time |
| `--username` | the signed-in user. In the Enterprise edition it counts only on Macs without Platform SSO and on Linux with a local account; without it, DriveThru asks the user once. |
| `--bastion-host` | none |
| `--service-name` | the first part of the server name. A service with the same name is replaced. |
| `--folder` | your home folder on the server |
| `--drive-letter` | the letter already in use by DriveThru, else the first free one counting down from `T` |
| `--cache-dir` | `auto`: the normal place, see *Files* below. Or the full path of a folder on this computer. |
| `--vfs-cache-max-size` | `auto`: half of the free disk space. Or a size such as `20G`. |
| `--vfs-cache-max-age` | `24h` |
| `--vfs-cache-min-free-space` | `2G` |
| `--upload-limit` | `off`: no limit. Or the fastest upload speed in MiB per second, such as `2` or `0.5`. |
| `--no-mac-fuse` | off: on a Mac, macFUSE is used when it is installed. With this option DriveThru uses NFS. |

It installs DriveThru, saves the service and starts the tray without showing any window. A DriveThru that is already running picks up the change within seconds. Run it as the user who will use the drive, not as SYSTEM. Signing in to the server can still ask for a password or a two-factor approval. For Jamf and Intune, see [Deploy on Macs](https://dirkpetersen.github.io/drivethru/deploy-macs/).

If WinFsp is missing it is installed too, which needs administrator rights. Without them the command ends silently and changes nothing. The exit code is 0 for success, 1 for a failure and 2 for wrong options; the reason is in the log. The [documentation](https://dirkpetersen.github.io/drivethru/unattended/) shows how to get the exit code in PowerShell (not with `Start-Process -Wait`, which would also wait for the tray).

Without `--unattended`, the options fill in the setup questions.

## 🔑 Sign-in

DriveThru uses its own SSH client (Go, no `ssh` program needed) and tries, in order:

1. Keys named by `IdentityFile` in your SSH config, then your default key files (`~/.ssh/id_ed25519`, `id_ecdsa`, `id_rsa`)
2. Keys in a running SSH agent (Windows OpenSSH agent, `ssh-agent` on macOS and Linux)
3. Your password, then two-factor (DriveThru picks Duo Push and waits for your approval)

Passwords are never written to disk. While DriveThru runs, it keeps an accepted password in memory to sign in again after sleep or a network change. On first contact DriveThru shows the server's fingerprint and asks you to confirm it, then remembers it in `~/.ssh/known_hosts`.

DriveThru writes its server entry in OpenSSH format to `~/.ssh/config.d/drivethru` and includes it from `~/.ssh/config` (a backup is made first), so `ssh drivethru-<service>` works in a terminal too. If you already have a `Host` entry for the server, DriveThru uses yours and does not change it. You can also enter the name of the entry as the server. If yours has another user name, DriveThru makes its own entry with the same bastion, port and keys.

## ⚙️ Files

| What | Windows | macOS | Linux |
|------|---------|-------|-------|
| Drive settings | `%APPDATA%\DriveThru\drive.json` | `~/Library/Application Support/DriveThru/drive.json` | `~/.config/DriveThru/drive.json` |
| SSH entry | `%USERPROFILE%\.ssh\config.d\drivethru` | `~/.ssh/config.d/drivethru` | `~/.ssh/config.d/drivethru` |
| File cache | `%LOCALAPPDATA%\DriveThru\` | `~/Library/Caches/DriveThru/` | `~/.cache/DriveThru/` |
| Log | `%USERPROFILE%\.local\state\drivethru\drivethru.log` | `~/.local/state/drivethru/drivethru.log` | `~/.local/state/drivethru/drivethru.log` |

`--cache-dir` moves the file cache, for example when the home folder is on a network drive or has a quota: `drivethru --unattended --cache-dir /scratch/$USER/drivethru`. See [Another folder for the cache](https://dirkpetersen.github.io/drivethru/cache/#another-folder-for-the-cache).

### Cache settings

From the rclone [mount](https://rclone.org/commands/rclone_mount/) and VFS documentation, chosen for Office and for slow links:

| Setting | Value | Why |
|---|---|---|
| `vfs-cache-mode` | `full` | Office opens files for read and write, seeks, and saves through a temp file and a rename. Files you read stay on disk, so the next open is local. |
| `vfs-cache-max-age` | `24h` | Files you used today stay cached. |
| `vfs-cache-max-size` | half of the free disk space | Upper limit for the cache, set at each connect. Space the cache already uses counts as free. |
| `vfs-cache-min-free-space` | `2Gi` | Never fill your disk. |
| `vfs-write-back` | `5s` | Saves go to the server 5 seconds after the file is closed. On disconnect DriveThru waits up to a minute for them. |
| `dir-cache-time` | `1m` | New files on the server show up within a minute. |
| `vfs-fast-fingerprint` | on | SFTP checksums would read the whole file. |
| `umask` | `007` | New files on the server are for you and your group (`660`, folders `770`), not for others. DriveThru starts the server's `sftp-server` this way; where a server does not allow that, its own umask applies. |
| `vfs-case-insensitive` | on (Windows, macOS) | rclone's default there: `Report.docx` also finds `report.docx`. |
| `network-mode` (Windows) | on | Windows treats `T:` as a network drive. |
| `FileSecurity` (Windows) | your account | Files belong to your Windows account, with full access. Otherwise Office can open them read-only. The server still decides what you may really change. |

## 🛡️ Ransomware warning

Saved files wait about 5 seconds on your computer before they go to the server. DriveThru uses that time to look at them. When **5 files within an hour** suddenly look encrypted, it stops all changes to your servers and asks: *Is this what you intended?*

- **It was intended:** type the word `yes` (upper or lower case) and choose OK. A click alone is not enough. The changes go to the server, and DriveThru does not ask again for an hour.
- **It was not, or you are not sure:** choose Cancel. Nothing more is changed, renamed or deleted on the server, also after a restart. You can still read files. The menu then has **Review encrypted files…** (to answer again) and **Discard waiting changes…** (the server keeps its files; a copy of the discarded changes stays on your computer).

A file looks encrypted when it is random data although its type (`.docx`, `.pdf`, `.txt`, …) or its earlier content says otherwise. Password-protected Office and PDF files do not count.

This limits the damage; it does not replace backups. Up to 4 files can be changed before the warning, encryption that leaves the start of a file readable is not noticed, and a program that runs under your account can get around DriveThru. Keep snapshots or backups on the server; DriveThru can [restore files from snapshots](https://dirkpetersen.github.io/drivethru/restore/).

**For IT departments: a speed bump, not a wall.** Many storage systems accept SMB connections from any computer with a valid password, also from an infected standalone computer without endpoint security. The Enterprise edition of DriveThru runs only on managed computers, and SFTP lets remote users come in through a bastion host with two-factor sign-in. This helps only if you also restrict SMB, control access on the SSH server (other SFTP programs can connect too) and keep backups. [More about this](https://dirkpetersen.github.io/drivethru/ransomware/#a-speed-bump-in-a-ransomware-strategy).

## 🛠️ Building from source

Requires Go 1.27.5 or later (an older `go` command downloads it by itself).

```bash
git clone https://github.com/dirkpetersen/drivethru.git
cd drivethru
make check      # format, vet, tests, Windows and macOS vet
make windows    # dist/drivethru-windows-{amd64,arm64}.exe (no cgo needed)
make linux      # dist/drivethru-linux-{amd64,arm64}
make mac        # dist/drivethru-macos, universal (on a Mac: the menu bar needs cgo)
```

On Windows, `make.ps1` has the same `check`, `test`, `windows` and `linux` targets and needs only Go and Git:

```powershell
powershell -ExecutionPolicy Bypass -File make.ps1 check
```

### Enterprise and standard edition

The default build is the **Enterprise edition**. It installs and runs only on computers that an organization manages, and it uses one user name for all servers: the name of the account on the computer (Windows, Macs with Platform SSO, Linux domain accounts), or the name the user gives once. The standard edition installs anywhere and lets you choose the user name:

```bash
make windows linux ENTERPRISE=false     # dist/drivethru-standard-*
```

```powershell
powershell -ExecutionPolicy Bypass -File make.ps1 windows -Enterprise false
```

A computer counts as managed when one of these is true:

- **Windows:** it is joined to an Active Directory domain or to Entra ID, or Microsoft Defender for Endpoint is running
- **macOS:** it is enrolled in device management (MDM), Apple's Platform SSO is configured, or Jamf, Intune or Microsoft Defender for Endpoint is running
- **Linux:** it is joined to a domain with `realmd`, or Microsoft Defender for Endpoint is running

A personal Windows PC with only a work account added does not count. Any organization counts, not one in particular.

### Uploads to the home directory

By default (`HOME_NO_UPLOAD=true`) DriveThru stores no new files or folders in the user's home directory on a server: home directories are for settings and software, and data belongs in a shared folder, even if only one person uses it. The files that are already there can be edited. `make windows linux HOME_NO_UPLOAD=false`, or `-HomeNoUpload false` with `make.ps1`, builds without this limit.

### Live test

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

## 🙏 Credits

- [rclone](https://github.com/rclone/rclone), Copyright (C) Nick Craig-Wood, MIT License. It is the engine inside DriveThru.
- WinFsp - Windows File System Proxy, Copyright (C) Bill Zissimopoulos, GPLv3 with FLOSS exception: https://github.com/winfsp/winfsp. It shows the drive on Windows.

## 📄 License

DriveThru is released under the MIT License. See [LICENSE](LICENSE).

It builds on [rclone](https://github.com/rclone/rclone) (MIT), [fyne systray](https://github.com/fyne-io/systray) (Apache-2.0) and, on Windows, [WinFsp](https://github.com/winfsp/winfsp) (GPLv3 with FLOSS exception). See their projects for details.
