# How it works

```mermaid
graph LR
  A[Your programs] --> B[Drive<br>WinFsp, macFUSE, NFS or FUSE]
  B --> C[Cache on your disk]
  C --> D[Ransomware check]
  D --> E[rclone SFTP<br>one per service]
  E --> F[SSH helper<br>one sign-in per server]
  F --> G[(SSH servers)]
```

**Drive.** Windows uses [WinFsp](https://winfsp.dev), macOS [macFUSE](#macfuse) or its built-in NFS client, and Linux FUSE. All of this stays on your computer: the connection to a server is always SSH, and a server needs nothing but SSH.

**Cache.** [rclone](https://rclone.org) is built in as a library, with the function of [rclone mount](https://rclone.org/commands/rclone_mount/). Its VFS cache makes the drive behave like a local disk. See [Files and cache](cache.md).

**Ransomware check.** All changes to a server pass one place in DriveThru. Uploads are checked after the 5-second delay and before the file on the server is replaced; deletes and renames are checked at once. See [Ransomware warning](ransomware.md).

**SSH helper.** A small background process holds one signed-in SSH connection per server. Every file transfer uses it, so you approve a two-factor request once. It ends when you quit DriveThru.

**Earlier versions.** DriveThru reads the snapshot folders of the storage system over SFTP. A restored file goes to the server like any other change, so it passes the ransomware check too. A snapshot folder that the server hides, such as `.snap`, also opens on the drive by name; DriveThru refuses all changes in it. See [Earlier versions](restore.md#for-it-where-drivethru-looks).

## Security

- Passwords are never written to disk. While DriveThru runs, it keeps accepted passwords in memory to [sign in again](sign-in.md#passwords).
- Server fingerprints are checked by DriveThru's SSH client on every connection.
- The helper talks to DriveThru through a socket in your own home folder.
- Downloads of WinFsp and of new versions come only from the projects' own GitHub releases and must match the SHA-256 checksum that GitHub publishes.
- The release files are not code-signed yet.

### macFUSE

If [macFUSE](https://macfuse.github.io) is installed on a Mac, DriveThru offers to use it. This is recommended: macFUSE lets only you use the drive, not other users of the Mac. You can change it with **Use macFUSE** in the menu.

- DriveThru does not install macFUSE. Without it, everything works through NFS.
- The kernel extension of macFUSE must be allowed in **System Settings, Privacy & Security**. Macs with Apple silicon also need a change in Recovery Mode. See [the steps of macFUSE](https://github.com/macfuse/macfuse/wiki/Getting-Started).
- Use macFUSE 5.5.0 or newer. With an older version DriveThru asks you to upgrade, but works.
- If macFUSE does not work, DriveThru uses NFS. The menu then says **Use macFUSE (does not work, using NFS)**.

!!! warning "FSKit may not be mature"
    Since version 5, macFUSE can also work through Apple's FSKit, without a kernel extension (macOS 15.4 or later). If the kernel extension does not work on your Mac, DriveThru asks whether you want to continue with FSKit or use NFS. FSKit is slower, and in macFUSE 5.5 reading a file can fail when its size has just changed on the server. Before macFUSE 5.4, FSKit could store zeros in place of small changes.

    macOS must allow the extension: **System Settings, General, Login Items & Extensions, File System Extensions**. To try the kernel extension again, turn **Use macFUSE** off and on in the menu. DriveThru with FSKit has not been tested on a real Mac yet. On a [shared Mac](#shared-macs), do not rely on it to keep other users out.

### Shared Macs

!!! warning "Without macFUSE, do not use DriveThru on a Mac while other people are logged in to it"
    Without [macFUSE](#macfuse), the drive is shown through an NFS connection inside the Mac. It accepts connections only from the Mac itself, on a random port, but it has no password. While the drive is connected, another user who is logged in to the same Mac, also remotely, could find the port and read or change your files on the server.

On a Mac that only you use this is not a concern. On a shared Mac, use macFUSE with its kernel extension, or choose **Quit DriveThru** before you let someone else log in, also with fast user switching. Windows and Linux do not use NFS for the drive.
