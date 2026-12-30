# Unattended setup

With `--unattended`, DriveThru installs itself, saves a service and starts in the tray without showing a window:

```powershell
drivethru-windows-amd64.exe --unattended --ssh-server login.example.edu --service-name hpc --folder /projects/mylab
```

## Options

| Option | Default |
|---|---|
| `--ssh-server` | Required the first time |
| `--username` | The signed-in user. In the Enterprise edition it counts only [where DriveThru would ask](editions.md#user-names), on some Macs and Linux computers. Without it, DriveThru asks the user once. |
| `--bastion-host` | None |
| `--service-name` | The first part of the server name. A service with the same name is replaced. |
| `--folder` | The home folder on the server |
| `--drive-letter` | The letter DriveThru already uses, otherwise the first free one counting down from `T` |
| `--no-mac-fuse` | Off: on a Mac with [macFUSE](how-it-works.md#macfuse), DriveThru uses it. With this option it uses NFS, also when macFUSE is installed later. `--no-mac-fuse=false` turns macFUSE on again. |
| `--cache-dir` | `auto`: [the normal place](cache.md#where-things-are) |
| `--vfs-cache-max-size` | `auto`: half of the free disk space |
| `--vfs-cache-max-age` | `24h` |
| `--vfs-cache-min-free-space` | `2G` |
| `--upload-limit` | `off`: no limit. Or the [fastest speed for uploads](#upload-speed), for example `2` for 2 MiB per second. |

Run it once per service to set up several. A DriveThru that is already running picks up the change within seconds. Without `--ssh-server`, it only installs the new file and keeps the services.

Without `--unattended`, the same options fill in the setup questions.

### Cache

`--cache-dir` puts the cache in [another folder](cache.md#another-folder-for-the-cache). The other three cache options have the names and the notation of [rclone mount](https://rclone.org/commands/rclone_mount/), which explains them in detail under [VFS File Caching](https://rclone.org/commands/rclone_mount/#vfs-file-caching):

```powershell
drivethru-windows-amd64.exe --unattended --vfs-cache-max-size 20G --vfs-cache-max-age 7d --vfs-cache-min-free-space 5G
```

- `--vfs-cache-max-size` is the largest size of the [cache](cache.md#size-of-the-cache) on the computer. A size replaces the rule of half of the free disk space.
- `--vfs-cache-max-age` is how long a file stays that nobody uses.
- `--vfs-cache-min-free-space` is the disk space that the cache leaves free.

A number needs a unit, such as `20G` or `12h`. `off` means no limit. The values are kept until you set them again; `auto` goes back to the default.

### Upload speed

`--upload-limit` sets the fastest speed for all uploads together, so that they leave room for other programs on a slow connection:

```powershell
drivethru-windows-amd64.exe --unattended --upload-limit 2
```

A number is in MiB per second (`2`, `0.5`); `500K` is 500 KiB per second. The lowest limit is `1K`. The value is kept until you set it again; `off` takes the limit away. Opening files is not slowed down. The user can change the limit in the menu, under **Advanced Config…**, **Limit upload speed…** There is no option to [pause uploads](using.md#pause-uploads): a pause is the user's, and it ends after one hour or when DriveThru quits.

This is DriveThru's own limit, not rclone's `--bwlimit`.

### Other rclone options

DriveThru has [rclone mount](https://rclone.org/commands/rclone_mount/) built in. Its other options cannot be changed: `RCLONE_*` variables and an `rclone.conf` have no effect. [Settings in detail](cache.md#settings-in-detail) lists the values that differ from rclone's defaults and the reason for each.

## Deploy it

!!! important "Run it as the user, not as SYSTEM"
    DriveThru is installed per user, in the user's home folder.

1. Install [WinFsp](https://github.com/winfsp/winfsp/releases) first, as an administrator or with your management tool.
2. Run DriveThru in the context of the user, for example from a logon script.

**On Linux**, install the package `fuse3` and `zenity` or `kdialog` first. See [Linux packages](install.md#linux-packages).

On Windows, if WinFsp is missing, DriveThru installs it only when it already has administrator rights. Without them it shows no prompt, changes nothing and ends with exit code 1.

**On Macs**, use the script in [Deploy on Macs](deploy-macs.md), with Jamf, Intune or another management system.

On a Mac, the setup does not ask about macFUSE. When its kernel extension does not work, DriveThru uses NFS, and on macOS 15.4 or later it asks the user once, after connecting, whether to use [FSKit](how-it-works.md#macfuse) instead. `--no-mac-fuse` prevents this question. Read [the warning about shared Macs](how-it-works.md#shared-macs) first.

Signing in to the server can still ask the user for a password or a two-factor approval. SSH keys avoid that.

## Exit codes

| Code | Meaning |
|---|---|
| `0` | Done |
| `1` | Failed. The reason is in the [log](cache.md#where-things-are). |
| `2` | Wrong options |

DriveThru is a windowed program, so PowerShell does not wait for it by itself. This waits for the setup and gets the exit code:

```powershell
$p = Start-Process .\drivethru-windows-amd64.exe -PassThru -ArgumentList `
    '--unattended', '--ssh-server', 'login.example.edu', '--service-name', 'hpc'
$null = $p.Handle   # keeps the exit code available
$p.WaitForExit()
$p.ExitCode
```

!!! warning "Do not use `Start-Process -Wait`"
    It also waits for the programs that the setup starts. That is the tray, which keeps running, so the command would not end.

## Network access

| To | Why |
|---|---|
| Your SSH servers, usually port 22 | Files and sign-in |
| `api.github.com`, `github.com` and GitHub's download servers | To install WinFsp, and to look for a new version and download it: once a day, and when a user opens **About DriveThru…** |

DriveThru sends no usage data. If a computer cannot reach GitHub, everything else works.
