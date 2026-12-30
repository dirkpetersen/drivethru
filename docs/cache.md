# Files and cache

DriveThru keeps the files you open in a cache on your computer. That makes them fast and lets Office work as usual. When you save, the file goes to the cache at once and to the server about 5 seconds later. If you [pause the uploads](using.md#pause-uploads), it waits in the cache until you resume.

## What this means for you

- Opening a file a second time is fast, because it is read from your disk if it has not changed.
- Only the parts of a file that a program reads are downloaded.
- Files that others add on the server appear within about a minute.
- DriveThru does not merge edits. If two people change the same file at the same time, the last save wins. If the storage keeps snapshots, you may find the other one in [Earlier versions](restore.md).
- The cache holds ordinary copies of your files. DriveThru does not encrypt them, so use disk encryption (BitLocker, FileVault, LUKS) on laptops.

## Size of the cache

Each time DriveThru connects, it sets the largest size of the cache to **half of the free disk space**. Space that the cache already uses counts as free. The limit is at least 1 GiB. Nothing is reserved: the cache grows as you open files.

A file is removed from the cache when nobody used it for 24 hours, and earlier when the cache is too large or less than 2 GiB of the disk is free. The oldest go first. Open files and files that wait for their upload are never removed, so the cache can be larger than its limit for a while.

An [unattended setup](unattended.md#cache) can set these three limits.

### Clear the cache

**Clear cache…** in the menu shows how much the cache uses and removes the copies, for example when your disk is full or before you hand over the computer. Files that are open, or not on the server yet, stay. Files on the server do not change; the next time you open one, it is downloaded again. After you chose [another folder for the cache](#another-folder-for-the-cache), it clears the folder in use, not the old one.

## Where things are

| What | Windows | macOS | Linux |
|---|---|---|---|
| Cache, unless [you chose another folder](#another-folder-for-the-cache) | `%LOCALAPPDATA%\DriveThru` | `~/Library/Caches/DriveThru` | `~/.cache/DriveThru` |
| Settings | `%APPDATA%\DriveThru\drive.json` | `~/Library/Application Support/DriveThru/drive.json` | `~/.config/DriveThru/drive.json` |
| Log | `%USERPROFILE%\.local\state\drivethru\drivethru.log` | `~/.local/state/drivethru/drivethru.log` | `~/.local/state/drivethru/drivethru.log` |
| SSH entries | `%USERPROFILE%\.ssh\config.d\drivethru` | `~/.ssh/config.d/drivethru` | `~/.ssh/config.d/drivethru` |

!!! warning "Do not delete the cache by hand"
    It can hold saved files that are not on the server yet. Use [**Clear cache…**](#clear-the-cache) in the menu.

## Another folder for the cache

If your home folder is on a network drive or has a quota, as on many shared Linux computers, put the cache on a local disk:

=== "Linux"

    ```
    drivethru --unattended --cache-dir /scratch/$USER/drivethru
    ```

=== "macOS"

    ```
    ~/.local/bin/drivethru --unattended --cache-dir /Volumes/Data/drivethru-cache
    ```

=== "Windows"

    ```powershell
    & "$HOME\.local\bin\drivethru.exe" --unattended --cache-dir D:\DriveThru-cache
    ```

This needs a DriveThru that is already set up. A DriveThru that is running connects again with the new folder within seconds, so save and close your files first. The setting is kept; `--cache-dir auto` goes back to the normal folder.

- **Everything must be uploaded first.** While saved files wait for their upload, DriveThru changes nothing and says so. Wait until the icon is blue.
- **The old cache stays** where it is. When the icon is blue again, you can delete the folders `vfs` and `vfsMeta` in the old folder.
- **The folder is for you only.** DriveThru creates it that way. It refuses a folder that belongs to someone else, that other users can change (on Windows: open), or that has other files in it.
- **Use a disk of the computer.** A network drive works, but it is slower, and DriveThru warns you. Do not use a folder that is emptied automatically: a saved file could be deleted before it is uploaded.

The result, also of a refusal, is in the [log](#where-things-are). Without `--unattended` DriveThru shows it in a window.

## Your home directory

**Put your data in a shared folder, not in your home directory.** Every user of a research computing system gets a small home directory, usually for free. It is meant for your settings and for software that you install for yourself on the system. It is not meant for data, and research computing groups discourage storing data there. So there is no good reason to copy files from your computer into it, and DriveThru does not allow it.

### Where to put your files

Use a shared folder on the server, for example `/projects/mylab`. This is the right place even if you are the only one who uses it: it has room for data, and you can give others access later without moving anything.

1. If you do not have a shared folder yet, ask your research computing support for one.
2. In the DriveThru menu, choose **Add Service…**
3. Enter the path of the shared folder as the folder.

### What still works in the home directory

You can open and edit the files that are already there, for example settings and scripts. New files and folders are refused at once, also in the folders inside the home directory, and DriveThru tells you why.

- **Office works:** the temporary files that Word, Excel and other programs make while they save are allowed. *Save As* with a new name is not.
- **Renaming and deleting** in the home directory work.
- **Links** in your home directory that lead to another place on the server, such as `scratch`, accept files.

IT departments can [build DriveThru without this limit](editions.md#home-directory).

## Hidden files

On Windows, files and folders whose names start with a dot, such as `.bashrc` and `.ssh`, are hidden like other hidden files. So are files that start with `~`, such as the `~$report.docx` that Word makes while a document is open. To see them in File Explorer, choose **View > Show > Hidden items**. On macOS and Linux only names that start with a dot are hidden, as always. Nothing changes on the server.

Windows does not let some programs save over a hidden file, on any disk. If a program says *Access is denied* for such a file, save it with another editor.

## Saving while another program reads

Virus scanners, search and preview windows open files while you save them. With rclone 1.76.1 alone that can damage or lose what you saved, without an error. DriveThru prevents the cases that we know of:

- A new file that a program renames over the old one keeps its content, also when the old file is still open.
- Nothing is written to a file at the moment another program opens it in the cache.
- A part of a file that is still being downloaded for another program is not overwritten until it is there, so old content cannot replace new content.
- When the cache does not keep what a program writes, the program gets an error.
- A folder cannot be renamed while a file in it is open for writing.

Every version is tested with thousands of saves by several programs at once, and every byte on the server is compared. One thing DriveThru does not check: when two people change the same file at the same time, the last one to save wins.

## Permissions on the server

New files are for you and your group, not for others: umask `007`, which gives `660` for files and `770` for folders. DriveThru sets this on the server. If a server does not allow it, the server's own umask applies.

## Settings in detail

DriveThru uses rclone's [VFS cache](https://rclone.org/commands/rclone_mount/#vfs-file-caching). The settings are built in; `RCLONE_*` variables and an `rclone.conf` change nothing. IT professionals find every option explained in the documentation of [rclone mount](https://rclone.org/commands/rclone_mount/).

| Setting | Value | Why |
|---|---|---|
| `vfs-cache-mode` | `full` | Office opens files for reading and writing at once and saves through a temporary file and a rename. |
| `vfs-write-back` | `5s` | Saves go to the server 5 seconds after the file is closed. |
| `vfs-read-ahead` | `16Mi` | Reads ahead when a file is read in order. |
| `vfs-handle-caching` | `0` | A file is closed as soon as the last program closes it, which makes [saving over it](#saving-while-another-program-reads) safer. |
| `vfs-cache-max-age` | `24h` | Files you used today stay cached. |
| `vfs-cache-max-size` | half of the free disk space | See [Size of the cache](#size-of-the-cache). |
| `vfs-cache-min-free-space` | `2Gi` | Keeps your disk from filling up. |
| `dir-cache-time` | `1m` | New files on the server show up within a minute. |
| `vfs-fast-fingerprint` | on | Compares size and time. SFTP checksums would read the whole file. |
| `vfs-case-insensitive` | on (Windows, macOS) | rclone's default there: a program that asks for `Report.docx` finds `report.docx`. (`ignore-case` is something else: it only affects rclone's filters.) |
| `network-mode` | on (Windows) | Windows treats the drive as a network drive. |
| `FileSecurity` | your account (Windows) | Without it, Office can open files read-only. The server still decides what you may change. |

### Speed

With a private test server and 40 ms of network delay, DriveThru read about 35 MB/s, uploaded about 21 MB/s, and opened a 1 MB file for the first time in 0.4 seconds. Larger SFTP packets and parallel uploads made no real difference and parallel reads were slower, so rclone's defaults are used for those. Your speed depends on your network and server.
