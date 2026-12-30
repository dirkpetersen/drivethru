# Earlier versions

If the storage system of your server keeps **snapshots**, you can get back an old or deleted file yourself. A snapshot is a read-only picture of all files at one time, often made every day.

## Get a file back

1. In the menu, choose your service, then **Restore earlier version…**
2. Open the folder of the file. The list shows only files that have an earlier version. Files and folders that no longer exist are marked *(deleted)*.
3. Choose the file, then one of its versions. Each line shows when the file was last changed, its size and the snapshot.
4. Choose where you want it:

| Choice | What happens |
|---|---|
| **Save it as a copy in the same folder** | The current file stays. The copy has the date in its name, for example `report (2026-12-27 14.03).docx`. |
| **Replace the current file** | The current file is overwritten. For a deleted file this is **Put it back under its old name**. |
| **Save it in the Downloads folder of this computer** | Nothing changes on the server. |

DriveThru offers only what is possible. In your [home directory](cache.md#your-home-directory) you cannot store new files, so a copy or a deleted file goes to the Downloads folder. While the [ransomware warning](ransomware.md) stops all changes, the Downloads folder is the only choice too.

You restore one file at a time. Ask your IT support to restore a whole folder.

## After ransomware

Snapshots that users cannot change are the best protection against ransomware. First make sure that it is gone from your computer, see [Ransomware warning](ransomware.md). Then restore a version from before the attack.

## If no versions are found

*"The server shows no snapshots for this folder"* means that DriveThru found none of the folders below. There can still be a backup that only your IT support can reach.

A file appears only when a snapshot has a version that differs from the current one in size or time. A file made after the last snapshot has no earlier version yet.

## For IT: where DriveThru looks

DriveThru reads snapshots over the same SSH connection, with the rights of the user. The server needs no extra software, but the user must be able to read these folders:

| Folder | Typical for |
|---|---|
| `.snapshot` | NetApp, Isilon, VAST and others |
| `.snap` | Ceph (CephFS) |
| `.zfs/snapshot` | ZFS |
| `.snapshots` | IBM Storage Scale (GPFS), snapper |

It looks in the folder of the file first, then in each folder above it, up to `/`, and uses the first place where a snapshot has the folder. So it works both when snapshots appear in every folder and when they appear only at the top of a volume.

These folders do not have to be listed. Ceph does not show `.snap`, not even with `ls -a`, but it can be opened by name, and that is what DriveThru does. On ZFS, `.zfs` works in the same way with the default `snapdir=hidden`.
