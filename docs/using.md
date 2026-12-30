# Menu and icon

DriveThru has no main window. Everything is in the menu of its icon: in the system tray on Windows (maybe behind the **^** arrow) and Linux, and in the menu bar on macOS.

## The color of the icon

| Icon | Meaning | What to do |
|:---:|---|---|
| ![Blue](images/icon-blue.png){ .state } | **Blue:** connected, everything is uploaded. | Nothing. |
| ![Orange](images/icon-orange.png){ .state } | **Orange:** saved files wait for their upload, normally for about 5 seconds. | Wait before you shut down. |
| ![Green](images/icon-green.png){ .state } | **Green:** uploading. | Wait before you shut down. |
| ![Red](images/icon-red.png){ .state } | **Red:** there is a problem. An upload failed, a service or the drive is not connected, or the [ransomware warning](ransomware.md) stopped all changes. | Open the menu and read the first line. See [Troubleshooting](troubleshooting.md). |
| ![Gray](images/icon-gray.png){ .state } | **Gray:** not connected. | Choose **Connect**. |

The first line of the menu says the same in words, for example *Uploading 3 files*. On Windows and macOS, point at the green icon to see the progress and the speed: *Uploading 3 files, 50%, 12.3 MiB/s*. The percentage is for all files that were waiting, by size. While DriveThru disconnects, the icon says that this takes up to 1 minute.

!!! warning "Before you open a file on another computer"
    Wait for blue. Files that were not uploaded stay on your computer and are uploaded the next time DriveThru connects.

## Files that wait for their upload

**Waiting uploads…** in the menu lists the files that you saved and that are not on the server yet, with their size and state. If an upload failed, it shows why and when DriveThru tries again. **Upload now** tries at once. On Windows the list stays up to date; on a Mac and on Linux it shows the moment when you open it.

A copy of each of these files is safe on your computer, also when you disconnect or restart.

## When you shut down too early

If you shut down, restart or log off while files are still being uploaded, you are asked whether you want to wait:

| System | What you see | To wait | To go on |
|---|---|---|---|
| Windows | A full screen that names DriveThru and says, for example, *2 files are still uploading* | **Cancel** | **Shut down anyway** |
| macOS | A question from DriveThru | **Wait** | **Quit Anyway** |
| Linux | Depends on the desktop, for example a note that DriveThru prevents the shutdown. It needs systemd. | Cancel | Shut down anyway |

If you wait, shut down again when the icon is blue. If you go on, no saved file is lost: the upload continues the next time DriveThru connects. There is no question when the computer goes to sleep, or when the [ransomware warning](ransomware.md) holds the files back.

## The menu

| Entry | What it does |
|---|---|
| **Connect** / **Disconnect** | Shows or removes the drive. Disconnecting waits up to a minute for uploads, not for files that are only being read. |
| **Open drive** | Opens the drive in the file manager. |
| **Waiting uploads…** | Shows the saved files that are [not on the server yet](#files-that-wait-for-their-upload). |
| *Your services* | Each has **Open**, [**Restore earlier version…**](restore.md), **Change…** and **Remove…**, and **Connect again** when it is not connected. |
| **Add Service…** | Adds a folder on a server, step by step. |
| **Advanced Config…** | Settings that few users need. On Windows, **Change drive letter…** is here. |
| **Use macFUSE** | Only on a Mac with [macFUSE](how-it-works.md#macfuse). Off means NFS. |
| **Start when I log in** | On by default. |
| **Clear cache…** | Removes [the copies on this computer](cache.md#clear-the-cache) that are also on the server. |
| **Report a problem…** | Makes a [report for your IT support](#report-a-problem). |
| **Upgrade to …** | Only when there is a [new version](install.md#upgrade). |
| **About DriveThru…** | Version, credits, and [upgrade](install.md#upgrade). |
| **Quit DriveThru** | Disconnects and quits. |

**Change…** shows all settings of a service in one window. The drive disconnects for a moment when you save. **Remove…** removes the service from your drive; the files on the server stay.

After a [ransomware warning](ransomware.md) there are two more entries: **Review encrypted files…** and **Discard waiting changes…**

## Files that are still open

If a program has a file on the drive open for editing, DriveThru shows its name before it disconnects, and asks. Choose **No**, save and close the file, then disconnect again. DriveThru notices this on Windows, and on Macs with macFUSE.

Windows and programs that only read files, such as File Explorer, do not hold up disconnecting. If you are copying files *from* the drive, the copy stops.

## When the connection is lost

After sleep, or when you change the network or start a VPN, DriveThru signs in again by itself. You do not have to choose anything.

- **There is no network, or the server cannot be reached:** the icon is red, and the menu says *No connection to hpc, trying again*. DriveThru tries after 10, 20 and 40 seconds, and then every minute, for as long as it takes. After sleep it tries at once. This also works when there was no network yet when DriveThru started.
- **The server closes the connection at once:** it may be blocking your computer because of too many connections. DriveThru tries again after 1, 5 and 15 minutes, then stops and tells you. Wait some time, or ask the support of the server, then choose **Connect again**, or **Connect** when there is no drive.
- **The drive stays.** Files that you have open keep their data. Saved files wait on your computer and are uploaded later. Files that are not in the cache cannot be opened until the connection is back.
- **Your password:** with SSH keys there is no question. If you typed a password, DriveThru uses it again, so you do not type it twice. See [Passwords](sign-in.md#passwords). If your server asks for two-factor sign-in, you get a new request on your phone.
- **The server refuses the sign-in:** DriveThru stops trying and tells you. More tries could lock your account, or send one request after the other to your phone. Choose the service in the menu, then **Connect again**.

If some services connect and others cannot be reached at the start, for example because the VPN is not on yet, DriveThru shows the drive without them. Choose the missing service, then **Connect again**. This removes the drive for a moment.

## Report a problem

**Report a problem…** collects what your IT support needs to help you, in one text file:

- the versions of DriveThru and of the system
- the state of the drive and the settings
- a connection test for each service: whether the server, or the bastion host in front of it, answers (not when you are signed in)
- the end of the [log](cache.md#where-things-are)

The file has names of servers, folders and files, and your user name. It has no passwords, no keys and no contents of files.

DriveThru then opens a new email with the file attached. Add the address of your IT support, write what went wrong, and send it. **Nothing is sent by itself.** This works with classic Outlook on Windows, with Apple Mail and other mail programs on macOS that support it, and with `xdg-email` on Linux.

If DriveThru cannot open an email, for example with the new Outlook or with webmail, it shows you the file in your Downloads folder. Send it as an attachment.
