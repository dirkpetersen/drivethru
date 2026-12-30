# Earlier versions

If the storage system of your server keeps **snapshots**, you can get back an old or deleted file yourself. A snapshot is a read-only picture of all files at one time, often made every day.

## Get a file back

In the menu, choose your service, then **Restore earlier version…**

On Windows you can also start in File Explorer: right-click a file or folder on the drive and choose **Restore earlier version…** On Windows 11 it is under **Show more options**. The window opens with this file or folder.

**On Windows** one window shows everything:

1. Find the file. Either paste its path into the field at the top and choose **Open**, or open its folder in the tree on the left. The list on the right shows files with an earlier version first, then the others in gray: *unchanged* files are the same in every snapshot that has them, *new* ones are in no snapshot yet. Below it you see only the snapshots in which a file is different. Files and folders that no longer exist are marked *deleted*.
2. Choose the file, then one of its versions below. Each line shows when the file was last changed, its size and the snapshot.
3. Choose where you want it:

| Button | What happens |
|---|---|
| **Open this version** | Opens a read-only copy on your computer, so you can compare before you decide. Nothing changes on the server. Programs and scripts are not opened. |
| **Save a copy next to it** | The current file stays. The copy has the date in its name, for example `report (2026-12-27 14.03).docx`. |
| **Replace the current file** | The current file is overwritten, after a question. For a deleted file the button is **Put it back**. |
| **Save in Downloads** | Nothing changes on the server. |

The window stays open, so you can restore more files.

**On a Mac and on Linux** you make the same choices one after the other in a list. The list has only files with an earlier version. Choose **[Go to a path…]** at the top of the list to paste a path.

**These paths work:**

- on the drive, for example `T:\storage\project\report.docx`
- on the server, for example `/nfs/storage/project/report.docx`
- below the folder of the service, for example `project/report.docx`
- in a snapshot, for example `T:\storage\project\.snap\daily-1\report.docx`

The path of a file that was deleted works too.

DriveThru offers only what is possible. In your [home directory](cache.md#your-home-directory) you cannot store new files, so a copy or a deleted file goes to the Downloads folder. While the [ransomware warning](ransomware.md) stops all changes, the Downloads folder is the only choice too.

## Get a whole folder back

Choose the folder, then **Restore folder…** (on a Mac and on Linux **[Restore this whole folder…]**). Choose a snapshot and one of these:

| Choice | What happens |
|---|---|
| **As a new folder next to it** | All files of the snapshot go to a new folder with the date in its name, for example `project (2026-12-24)`. |
| **Put back only files that are missing now** | Files that were deleted come back. Files that are there stay as they are, also when they have changed. |
| **Into the Downloads folder** | Nothing changes on the server. |

DriveThru counts the files first and asks before it starts. **It never replaces a file.** To go back to the old content of files that were changed, use a new folder and compare.

- You can stop at any time. What was restored until then stays. Do the same again with **Put back only files that are missing now** to go on.
- The files come to your computer first and then go to the server, so your computer needs enough free disk space, and a large folder takes time. DriveThru says so when there is not enough space.
- Links are left out, and so is what you may not read. DriveThru tells you how many.
- The limit is 200,000 files. Ask your IT support for more: they can copy a snapshot on the server itself, which is much faster.

## Open the snapshots in the drive

You can also look at the snapshots yourself and copy from them. On Windows, double-click a snapshot in the window of **Restore earlier version…**, or choose **Open this snapshot**. Or go to the folder in Explorer, click the address bar and add the name of the snapshot folder, for example:

`T:\storage\project\.snap`

The name depends on the storage system, see [the list below](#for-it-where-drivethru-looks). Then open a snapshot and copy what you need to another folder.

- **You have to type the name.** The folder does not appear in the list, not even with hidden files shown. Otherwise, copying a folder would copy all its snapshots too.
- **You cannot change anything in it.** Windows may show a file there as deleted, but it is still on the server and appears again.

On a Mac, use **Go > Go to Folder…** in Finder. On Linux, type the path in the file manager or in a terminal.

## After ransomware

Snapshots that users cannot change are the best protection against ransomware. First make sure that it is gone from your computer, see [Ransomware warning](ransomware.md). Then restore a version from before the attack, or [a whole folder](#get-a-whole-folder-back) as a new folder.

## If no versions are found

*"The server shows no snapshots for this folder"* means that DriveThru found none of the folders below. There can still be a backup that only your IT support can reach.

An earlier version is one that differs from the current file in size or time. If several snapshots have the same version, you see it once, with the newest of them. So a folder can be in many snapshots and still show no earlier versions: nothing in it has changed. A file made after the last snapshot has no earlier version yet.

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
