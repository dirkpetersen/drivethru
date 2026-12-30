# Install

DriveThru is a single file. Download it, run it, and it installs itself for your user account.

!!! info "The downloads need a managed computer"
    The release files are the Enterprise edition. They run only on a computer that an organization manages (any organization). See [Editions](editions.md) for what counts as managed and how to build the standard edition for other computers.

## Download

Get the file for your computer from the [latest release](https://github.com/dirkpetersen/drivethru/releases/latest):

| Computer | File |
|---|---|
| Windows (most PCs) | `drivethru-windows-amd64.exe` |
| Windows on ARM | `drivethru-windows-arm64.exe` |
| Mac (Apple Silicon or Intel) | `drivethru-macos` |
| Linux | `drivethru-linux-amd64` or `drivethru-linux-arm64` |

`SHA256SUMS` in the same place has the checksums.

## Run it

=== "Windows"

    Needs Windows 10 or 11.

    1. Double-click the downloaded file. The files are not code-signed yet, so SmartScreen may ask: choose **More info**, then **Run anyway**.
    2. If [WinFsp](https://winfsp.dev) is missing, DriveThru offers to download and install it. You must be an administrator for this one step. If your organization gives you administrator rights only on request (for example with *Make Me Admin*), request them **before** you choose **Yes**.

=== "macOS"

    Needs macOS 12 or later, and no other software. For many Macs, see [Deploy on Macs](deploy-macs.md). If [macFUSE](how-it-works.md#macfuse) is installed, DriveThru can use it.

    Do not double-click the download: macOS would say that it cannot check the developer. Instead, open **Terminal** (in *Applications*, *Utilities*), copy these 4 lines, paste them there and press Return:

    ```bash
    cd ~/Downloads
    xattr -d com.apple.quarantine drivethru-macos
    chmod +x drivethru-macos
    ./drivethru-macos
    ```

    The second line is needed because the file is not signed by Apple yet: macOS blocks such files when they come from a browser. If it says `No such xattr`, the block is already gone and all is well.

    If macOS still blocks DriveThru, your organization probably allows only signed programs. Ask your IT department to allow it or to [install it for you](deploy-macs.md).

    !!! warning "Shared Macs"
        Without macFUSE, other users who are logged in to the same Mac could reach your files while the drive is connected. See [Shared Macs](how-it-works.md#shared-macs).

=== "Linux"

    Needs a system tray, the package `fuse3`, and `zenity` or `kdialog` for the dialogs. See [Linux packages](#linux-packages).

    ```bash
    chmod +x drivethru-linux-amd64
    ./drivethru-linux-amd64
    ```

DriveThru copies itself to `.local/bin` in your home folder, adds a **DriveThru** icon, and starts from there. The icon is in the Start menu on Windows, in the applications menu on Linux, and in the *Applications* folder of your home folder on macOS. You can then delete the download. It also starts when you log in; you can turn that off in its menu.

Continue with the [Quick start](quick-start.md).

### Linux packages

| Package | Why |
|---|---|
| `fuse3` | **Required.** DriveThru shows the drive with its program `fusermount3`. The older package `fuse` (version 2) is not enough. |
| `zenity` or `kdialog` | **Required** for the dialogs. GNOME and similar desktops often have `zenity`, KDE has `kdialog`. |
| `xdg-utils` | Opens the drive in your file manager, and an email for [Report a problem](using.md#report-a-problem). Most desktops have it. |

Many desktops have all of them already. To install them, as an administrator:

=== "Debian, Ubuntu"

    ```bash
    sudo apt install fuse3 zenity xdg-utils
    ```

=== "Fedora, RHEL, Rocky"

    ```bash
    sudo dnf install fuse3 zenity xdg-utils
    ```

=== "openSUSE"

    ```bash
    sudo zypper install fuse3 zenity xdg-utils
    ```

=== "Arch"

    ```bash
    sudo pacman -S fuse3 zenity xdg-utils
    ```

You do not need to change `/etc/fuse.conf`. In a container, the device `/dev/fuse` must be available.

## Upgrade

DriveThru looks for a new version shortly after it starts, and then once a day. It downloads a new version in the background (20 to 45 MB), checks its SHA-256 checksum, and then asks you once whether to install it. If you choose **No**, nothing changes, and the menu has **Upgrade to …** for later. You can also choose **About DriveThru…** at any time.

For an upgrade, DriveThru checks the downloaded file again, disconnects the drive and starts the new version. Close files that are open on the drive first. After the upgrade you may have to sign in again.

DriveThru does not tell you about new versions when your IT department installed it in a system folder, or when you built it yourself with other options.

!!! note "Coming from v0.0.1"
    That version has no **About** entry. Quit it, then download and run the new file. Your settings are kept, but your files move into a folder with the name of the service: `T:\report.docx` is now `T:\<service>\report.docx`.

## Uninstall

1. Wait until the icon is blue, so that everything is uploaded.
2. Turn off **Start when I log in** in the menu, then choose **Quit DriveThru**.
3. Delete `drivethru` (`drivethru.exe` on Windows) from `.local/bin`, its icon, and the [folders with settings and cache](cache.md#where-things-are).

Your files on the server are not touched.
