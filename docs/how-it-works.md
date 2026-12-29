# How it works

```mermaid
graph LR
  A[Your programs] --> B[Drive<br>WinFsp, NFS or FUSE]
  B --> C[Cache on your disk]
  C --> D[Ransomware check]
  D --> E[rclone SFTP<br>one per service]
  E --> F[SSH helper<br>one sign-in per server]
  F --> G[(SSH servers)]
```

**Drive.** Windows uses [WinFsp](https://winfsp.dev), macOS its built-in NFS client and Linux FUSE. No kernel extension is needed on macOS.

**Cache.** [rclone](https://rclone.org) is built in as a library. Its VFS cache makes the drive behave like a local disk. See [Files and cache](cache.md).

**Ransomware check.** All changes to a server pass one place in DriveThru. Uploads are checked after the 5-second delay and before the file on the server is replaced; deletes and renames are checked at once. See [Ransomware warning](ransomware.md).

**SSH helper.** A small background process holds one signed-in SSH connection per server. Every file transfer uses it, so you approve a two-factor request once. It ends 10 minutes after DriveThru does.

## Security

- Passwords are never saved.
- Server fingerprints are checked by DriveThru's SSH client on every connection.
- The helper talks to DriveThru through a socket in your own home folder.
- Downloads of WinFsp and of new versions come only from the projects' own GitHub releases and must match the SHA-256 checksum that GitHub publishes.
- The release files are not code-signed yet.
