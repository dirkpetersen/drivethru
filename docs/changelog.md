# Release notes

## Next version

**New**

- **File Explorer:** right-click a file or folder on the drive to [restore an earlier version](restore.md#get-a-file-back). On Windows 11 the entry is under *Show more options*.
- **[Restore a whole folder](restore.md#get-a-whole-folder-back)** from a snapshot: as a new folder, only the files that are missing, or into Downloads. It never replaces a file.
- **Look before you restore:** open an earlier version as a read-only copy, or open a snapshot in File Explorer from the same window.
- **[Waiting uploads…](using.md#files-that-wait-for-their-upload)** in the menu shows which files are not on the server yet, why an upload failed, and can try again at once.
- **[Clear cache…](cache.md#clear-the-cache)** in the menu removes the copies on this computer that are also on the server.
- **[Pause uploads](using.md#pause-uploads)** in the menu keeps saved files on your computer until you choose **Resume uploads**, for one hour at most, and **Limit upload speed…** under **Advanced Config…** (or `--upload-limit`) makes uploads slower. Both help on a hotel or phone connection.
- `--cache-dir` puts the [cache in another folder](cache.md#another-folder-for-the-cache), for example when your home folder is on a network drive or has a quota.

**Changed**

- The message and the [documentation](cache.md#your-home-directory) now explain why new files are refused in the home directory, and where to put them instead.
- **Change drive letter…** is now in the menu under **Advanced Config…**
- On Windows, files that start with `~`, such as the temporary files of Microsoft Office, are [hidden](cache.md#hidden-files).
- The window of [Restore earlier version…](restore.md#get-a-file-back) on Windows shows all files of a folder, not only those with an earlier version, and says how many snapshots have the folder. It lists only the snapshots in which a file is different.
- Windows shows the drive as **DriveThru (\\\\rclone)**, not *(\\\\sshfs)*. The drive letter stays the same. Shortcuts and links that begin with `\\sshfs\DriveThru` stop working: use the drive letter, or `\\rclone\DriveThru`.

**Fixed**

- A file could show its old size for up to a minute after it was uploaded, when a program had kept it open for some minutes before writing. A program that opened the file in that minute got a cut or wrong copy, and saving that copy damaged the file on the server. DriveThru now knows the new file as soon as the upload ends.
- Moving a file or folder from a service on one server to a service on another server could move a different file: the one with the same path on the other server. DriveThru now copies the file to the other server and then deletes the old one. On a Mac without macFUSE such a move gives an error: copy instead.
- On Windows, choosing **Restore earlier version…** again while its window was behind others seemed to do nothing. Now the window comes to the front.
- When DriveThru connected again while the last connection was still cleaning up, the drive could come back without its cache. Programs could then not save as usual, and saved files that waited for their upload stayed on the computer. DriveThru now waits until the cache works, and says so when it does not.
- On a Mac, connecting could fail with *helper login: ... socket is not connected* when the process that holds your sign-in was just ending. DriveThru now starts a new one.
- On a Mac, a program that opens a file in a [snapshot](restore.md#open-the-snapshots-in-the-drive) for writing is now refused at once, not only when it saves.

## v1.2.3

**New**

- [Snapshot folders](restore.md#open-the-snapshots-in-the-drive) that the server hides, such as Ceph's `.snap`, open on the drive when you type their name. You can look at old files there and copy them, but not change anything.
- [Restore earlier version…](restore.md#get-a-file-back) can open a path that you paste. On Windows it is now one window with a folder tree, the files and their versions, and you can restore several files without starting again.

**Changed**

- The log no longer names folders that you may not open. File Explorer looks into every folder, so on shared storage these lines hid the real problems.

## v1.2.2

**New**

- DriveThru downloads a new version by itself, in the background, and then asks whether to install it. Nothing is installed without your yes.
- When you start DriveThru while an earlier one is still running, or has left a process behind, it asks whether to end that first. If you choose **No**, the new one quits and changes nothing.

## v1.2.1

**Fixed**

- After you quit DriveThru, its background process for SSH connections kept running for 10 minutes. Now it ends at once, also when DriveThru crashes or is ended in Task Manager. You sign in again when you start DriveThru.
- On Windows, a second upgrade without a restart of the computer in between failed with *The upgrade did not work* and a message about renaming `drivethru.exe`. The older version does the upgrade, so v1.1.0 and v1.2.0 can still show this once: restart the computer, then upgrade.
- When the connection was lost, every program that looked at the drive, such as File Explorer, made DriveThru connect to the server again. So many connections can make a server block your computer. Now only DriveThru itself signs in again, with [pauses](using.md#when-the-connection-is-lost).

**Changed**

- When a server closes the connection before the sign-in, DriveThru waits longer between tries, stops after a few, and tells you that the server may be blocking your computer.
- **Report a problem…** does not test the connection to a server where you are signed in.
- The log is easier to read: a folder that you may not open is named once, and a harmless message about symlinks is gone. The log of the SSH helper no longer grows without a limit.
- **Quit DriveThru** is now the last entry in the menu, after **About DriveThru…**.

## v1.2.0

**New**

- [Restore an earlier version](restore.md) of a file, or a deleted file, from the snapshots of your storage system: in the menu of each service. It finds the snapshots of Ceph, NetApp, ZFS and others.
- DriveThru [reconnects by itself](using.md#when-the-connection-is-lost) after sleep, a network change or a missing VPN, and keeps trying until it works. The drive stays, and you do not type your password again while DriveThru is running.
- If you [shut down while files are still being uploaded](using.md#when-you-shut-down-too-early), you are asked whether you want to wait.
- [Report a problem…](using.md#report-a-problem) in the menu makes a file for your IT support and opens an email with it.
- DriveThru looks for a [new version](install.md#upgrade) once a day and tells you about it. Before, it looked only when you opened **About**.
- More computers count as [managed](editions.md#what-counts-as-managed): those where Microsoft Defender for Endpoint is running, and Macs with Platform SSO, Jamf or Intune.
- On Macs without Platform SSO, and on Linux with a local account, DriveThru asks once for your [user name at your organization](editions.md#user-names). Before, it always used the name of your account on the computer. After the upgrade it asks at the first connection.
- On a Mac where the kernel extension of macFUSE does not work, DriveThru asks whether to use [FSKit](how-it-works.md#macfuse), which may not be mature yet, or NFS. It also asks to upgrade a macFUSE older than 5.5.0.

**Fixed**

- **Saved changes could be lost or damaged** when another program, such as a virus scanner or a preview, had the same file open at that moment. This is a problem in rclone that DriveThru now [prevents](cache.md#saving-while-another-program-reads). It is in all earlier versions of DriveThru: please upgrade.
- On a Mac, hidden files named `.nfs.…` could stay on the server after a program replaced an open file. DriveThru now deletes them when it disconnects.
- On a Mac, a file in your home folder on the server could not be deleted while a program had it open.
- On Linux without the package `fuse3`, DriveThru now says what is missing. The documentation lists [the packages that Linux needs](install.md#linux-packages).

**Good to know**

- After this upgrade you sign in once more.
- Not tested by hand yet: the questions at shutdown on macOS and Linux, email drafts, and FSKit on a real Mac.

## v1.1.0

**New**

- Point at the green icon to see the progress and the speed of uploads, for example *50%, 12.3 MiB/s* (Windows and macOS).
- The [cache](cache.md#size-of-the-cache) may use half of the free disk space, instead of always 10 GiB. `--vfs-cache-max-size`, `--vfs-cache-max-age` and `--vfs-cache-min-free-space` set its limits in an [unattended setup](unattended.md#cache).
- Behind a [bastion host](sign-in.md#bastion-hosts) you type your password once, not once per server.
- On a Mac, DriveThru now has an icon in the *Applications* folder of your home folder.
- DriveThru warns before it disconnects while a file is [open for editing](using.md#files-that-are-still-open) (Windows, and Macs with macFUSE).

**Fixed**

- Disconnecting took a minute when File Explorer or another program was reading files on the drive.
- The icon in the Start menu and in the Linux applications menu is named **DriveThru**, not drivethru.
- While disconnecting, the menu says how many files are still being uploaded.

## v1.0.1

**New**

- On a Mac with [macFUSE](how-it-works.md#macfuse), DriveThru offers to use it. Other users of the Mac cannot reach your files then. `--no-mac-fuse` turns this off in an [unattended setup](unattended.md).
- The documentation explains how DriveThru can be [part of a ransomware strategy](ransomware.md#a-speed-bump-in-a-ransomware-strategy).

**Known limits**

- macFUSE needs its kernel extension; [FSKit is not supported](how-it-works.md#macfuse). This way was not tested on a real Mac yet.

## v1.0.0

The first production release.

!!! warning "Changes that affect you when you come from v0.0.1"
    - The downloads are now the **Enterprise edition** and run only on [managed computers](editions.md). They sign in with your user name on the computer.
    - Your files are now in a folder with the name of the service: `T:\<service>` instead of `T:\`.
    - You can no longer store new files in your home directory, which is the default folder of a service. Add your project or data folder as a service.
    - Quit v0.0.1 before you run the new file.

**New**

- One drive for several servers and folders. Add, change and remove services in the menu.
- The icon shows the state of your files: blue, orange, green, red or gray.
- [Ransomware warning](ransomware.md): changes stop when files suddenly look encrypted.
- [Unattended setup](unattended.md) for IT departments.
- **About DriveThru…** with credits and [upgrade](install.md#upgrade).
- New files and folders are [not stored in your home directory](cache.md#your-home-directory) on a server; the files there can be edited.
- Files and folders whose names start with a dot are [hidden](cache.md#hidden-files) on Windows.
- **Change…** shows all settings of a service in one window.
- This documentation.

**Better**

- Windows shows the drive as **DriveThru (\\\\sshfs)**.
- The drive letter defaults to the first free one counting down from `T`.
- New files on the server are for you and your group only (umask `007`).
- Users are told to become an administrator before Windows asks for permission to install WinFsp.
- rclone 1.76.1, and Go 1.27.5 with its latest security fixes.

**Fixed**

- Word opened files read-only on some Windows computers.
- The dialogs behind the menu did not appear on Windows.

**Known limits**

- The files are not code-signed.
- The macOS version is tested automatically on a Mac (the drive over SSH, and that each dialog opens), but nobody has used it by hand yet. Please report problems.
- On a [shared Mac](how-it-works.md#shared-macs), other users who are logged in could reach your files while the drive is connected.
- When you may not change a file on the server, you notice only when the upload fails and the icon turns red.

## v0.0.1

The first version: one SSH folder as a drive.
