# 🚗 DriveThru
 
**Grab your files to go.**
 
DriveThru is a small tray and menu bar app for **Windows and macOS** that turns remote storage into ordinary drives. Pull up, pick a server, and your remote folders show up in File Explorer as `R:` or in Finder next to your other drives. No command line, no config files, no "mounting."
 
Under the hood it is written in Go and embeds [rclone](https://rclone.org) as a library. Anything rclone can talk to (SSH/SFTP servers, S3, WebDAV, SMB, cloud drives and more), DriveThru can serve up as a drive.
 
> *"Would you like SSH with that?"*
 
---
 
## ✨ Features
 
- **Drives, not mounts.** Remote folders appear as regular drives: a drive letter on Windows, a volume in the Finder sidebar on macOS. They work in Office, Explorer, Finder and every other app.
- **Lives in the tray / menu bar.** One click to connect or disconnect a drive; a glance at the icon shows what's connected.
- **SSH first.** Connect to HPC clusters and Linux servers over SSH/SFTP with your existing keys or a password.
- **Everything else too.** Any rclone backend works: S3 and Ceph object storage, WebDAV, SMB, Google Drive, OneDrive, Box, and more.
- **Single app, one config.** rclone is built in, and the same `drives.yaml` works on both Windows and macOS.
- **Reconnects on its own.** Laptop went to sleep or Wi-Fi dropped? DriveThru brings your drives back when the network returns.
- **Starts at login** (optional), so your drives are waiting when you sign in.
- **Built-in caching** via rclone's VFS cache, so opening and saving files feels local.
- **Passwords stay safe** in Windows Credential Manager or the macOS Keychain.
 
## 📸 Screenshots
 
*Coming soon.*
 
## 📋 Requirements
 
| | Windows | macOS |
|---|---|---|
| **OS** | Windows 10 or 11 (x64 or ARM64) | macOS 12 Monterey or later (Apple Silicon or Intel) |
| **Extra software** | [WinFsp](https://winfsp.dev), which the installer offers to install | Nothing by default (see below) |
 
### How drives appear on macOS
 
By default DriveThru uses rclone's built-in NFS mode on macOS. It needs no kernel extension, no extra download and no changes to your Mac's security settings.
 
If you prefer a FUSE-based mount, DriveThru can also use:
 
- [FUSE-T](https://www.fuse-t.org): kext-free, easy to install (`brew install fuse-t`)
- [macFUSE](https://osxfuse.github.io): requires approving a system extension, and on Apple Silicon reducing the startup security level
 
You can switch modes under **Settings → Advanced → Drive mode**.
 
## 📦 Installation
 
### Windows
 
- **Installer:** download `DriveThru-Setup.exe` from the [Releases](../../releases) page and run it.
- **winget:**
  ```powershell
  winget install DriveThru
  ```
- **Portable:** download `drivethru.exe`, make sure WinFsp is installed, and run it from anywhere.
 
### macOS
 
- **Disk image:** download `DriveThru.dmg` from the [Releases](../../releases) page and drag DriveThru to Applications.
- **Homebrew:**
  ```bash
  brew install --cask drivethru
  ```
 
The macOS app is a universal binary (Apple Silicon + Intel), signed and notarized.
 
## 🚀 Quick start
 
1. Launch DriveThru. A 🚗 icon appears in the Windows system tray or the macOS menu bar.
2. Click the icon (right-click on Windows) and choose **Add drive…**
3. Pick a type (for example **SSH server**), then enter:
   - **Server:** `login.cluster.example.edu`
   - **User name:** your user name
   - **Folder:** `/home/you` or a project path such as `/projects/mylab`
   - **Drive name:** `R:` on Windows, or a name like `Research` on macOS
4. Click **Connect**.
   - **Windows:** your files are in File Explorer under `R:`.
   - **macOS:** your files are in Finder under **Locations**, and at `/Volumes/Research`.
 
To disconnect, click the icon and uncheck the drive. To remove it permanently, choose **Manage drives…**
 
## 🔑 Authentication
 
For SSH servers, DriveThru tries, in order:
 
1. A running SSH agent (Windows OpenSSH agent or Pageant; the macOS `ssh-agent`, including keys in the Keychain)
2. Your key files in `~/.ssh/` (`%USERPROFILE%\.ssh\` on Windows): `id_ed25519`, `id_rsa`, …
3. A password, stored securely in Windows Credential Manager or the macOS Keychain
 
Your `~/.ssh/config` host aliases are honored too, so `Host hpc` entries just work.
 
Cloud backends (OneDrive, Google Drive, Box, …) open a browser window to sign in, just like rclone does.
 
## ⚙️ Configuration
 
Most users never need to touch a config file. If you do:
 
| What | Windows | macOS |
|------|---------|-------|
| Drive definitions | `%APPDATA%\DriveThru\drives.yaml` | `~/Library/Application Support/DriveThru/drives.yaml` |
| rclone remotes | `%APPDATA%\DriveThru\rclone.conf` | `~/Library/Application Support/DriveThru/rclone.conf` |
| Cache | `%LOCALAPPDATA%\DriveThru\cache\` | `~/Library/Caches/DriveThru/` |
| Logs | `%LOCALAPPDATA%\DriveThru\logs\` | `~/Library/Logs/DriveThru/` |
 
`rclone.conf` uses the standard rclone format. Already use rclone? Import your remotes via **Manage drives… → Import**.
 
### Pre-configured drives for organizations
 
IT teams can ship a default `drives.yaml` (for example, pointing at the campus HPC cluster and research storage) so users only need to enter their credentials. The same file works on both platforms. `letter` is used on Windows and `name` on macOS:
 
```yaml
drives:
  - name: HPC Home
    type: sftp
    host: login.cluster.example.edu
    path: /home/{username}
    letter: H
    autoconnect: true
 
  - name: Research Storage
    type: sftp
    host: storage.example.edu
    path: /projects
    letter: R
```
 
## 🛠️ Building from source
 
Requires Go 1.23+.
 
```bash
git clone https://github.com/dirkpetersen/drivethru.git
cd drivethru
```
 
**Windows** (WinFsp with developer files installed):
 
```powershell
go build -ldflags "-H windowsgui" -o drivethru.exe ./cmd/drivethru
```
 
`-H windowsgui` keeps a console window from popping up next to the tray icon.
 
**macOS** (Xcode command line tools installed):
 
```bash
make mac        # builds a universal DriveThru.app in ./dist
```
 
To distribute the macOS app, it has to be signed with a Developer ID and notarized. See `make sign` and `make notarize`.
 
## 🧱 How it works
 
```
┌──────────────────────────────────────────────┐
│  Tray / menu bar UI (Go)                     │
├──────────────────────────────────────────────┤
│  DriveThru core                              │  drive config, reconnect, credentials
├──────────────────────────────────────────────┤
│  rclone (embedded library)                   │  backends + VFS cache
├──────────────────────┬───────────────────────┤
│  Windows             │  macOS                │
│  cgofuse → WinFsp    │  NFS (default)        │
│  → drive letter      │  or FUSE-T / macFUSE  │
│                      │  → /Volumes/<name>    │
└──────────────────────┴───────────────────────┘
```
 
DriveThru imports rclone's backends and VFS layer directly, rather than shelling out to `rclone`. That keeps it a single app and lets the UI see connection state, errors and transfers directly.
 
## ❓ FAQ
 
**Is this the same as mapping a network drive?**
From your point of view, yes. It just works with many more kinds of servers than Windows' "Map network drive" or the Mac's "Connect to Server."
 
**Do my files get copied to my laptop?**
Only the ones you open, and only into a local cache to make things fast. Changes are written back to the server.
 
**Can I use it offline?**
No. The drive is a live view of the remote server. Files you've recently opened may still be cached, but treat the drive as online-only.
 
**Why doesn't my Mac ask me to install anything?**
DriveThru uses the NFS client built into macOS, so there's nothing to install. FUSE-T and macFUSE are optional.
 
**Why "DriveThru"?**
Because nobody wants to "mount a remote filesystem." Everyone knows how to grab something at the drive-thru.
 
## 🤝 Contributing
 
Issues and pull requests are welcome. Please open an issue first for larger changes so we can talk it through.
 
## 📄 License
 
DriveThru is released under the MIT License. See [LICENSE](LICENSE).
 
It builds on [rclone](https://github.com/rclone/rclone) (MIT) and, on Windows, [WinFsp](https://github.com/winfsp/winfsp) (GPLv3 with FLOSS exception). See their projects for details.
 
