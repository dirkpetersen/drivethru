# Troubleshooting

The first line of the menu says what is going on. Details are in the [log](cache.md#where-things-are).

## The icon is red

| First line of the menu | What it means |
|---|---|
| *Upload failed, trying again* | The server refused a file or cannot be reached. DriveThru keeps trying. Common reasons: no write permission in that folder, a full disk or quota on the server, or no network. The log names the file. |
| *No connection to …, trying again* | The network or the VPN is off, or the server is down. DriveThru connects by itself when it is back. See [When the connection is lost](using.md#when-the-connection-is-lost). |
| *No connection to …* | The server refused the sign-in, or closed the connection several times and may be [blocking your computer](using.md#when-the-connection-is-lost). Choose the service in the menu, then **Connect again**, or **Connect** when there is no drive. |
| *Not connected: there was a problem* | Choose **Connect** to try again. |
| *Changes stopped: files look encrypted* | See [Ransomware warning](ransomware.md). |
| *Connected: …* | One service is missing: it is marked *(not connected)* in the menu. Choose it, then **Connect again**. |

!!! note "Files you may not change"
    A file that you may only read on the server still looks writable on the drive. Saving works at first, then the upload fails and the icon turns red.

## "DriveThru is already running"

Only one DriveThru can run at a time. Choose **Yes** to end the earlier one and start again. It disconnects the drive first; saved changes that are not on the server yet are uploaded later. Choose **No** to keep it: the new one quits and changes nothing.

The same question comes when an earlier DriveThru left a process behind. Versions before v1.2.1 did that for up to 10 minutes after you quit.

While DriveThru runs, Task Manager shows more than one process: the program, its [SSH helper](how-it-works.md), and a short one for each file transfer. All of them end when you quit.

## "Showing the drive … failed" on Windows

Windows keeps the name of the drive while a program still uses it. DriveThru tries for about half a minute. Close the files and windows that show the drive, then choose **Connect**. Only one user of a computer can have the drive at a time.

## "… was not stored" or "access denied" when I copy a file

The folder is in your home directory on the server. See [Your home directory](cache.md#your-home-directory).

## "DriveThru needs the package fuse3" on Linux

The program `fusermount3` is missing. See [what Linux needs](install.md#linux-packages).

## I need an old or deleted file

See [Earlier versions](restore.md).

## I do not see the icon

- **Windows:** look behind the **^** arrow at the bottom right. You can drag the icon out.
- **Linux:** your desktop needs a system tray. GNOME needs an extension such as *AppIndicator*.

## "It can only be installed on a computer that your organization manages"

The downloads are the Enterprise edition. See [Editions](editions.md).

## A Mac says that it cannot check the developer

DriveThru is not signed by Apple yet. Install it with the [4 lines for Terminal](install.md#run-it).

## Windows asks for an administrator

Only WinFsp needs this, once. Become an administrator first, then choose **Connect** again. DriveThru itself never needs administrator rights.

## A file is missing or old

Changes made on the server show up within about a minute. If you saved the file on another computer, wait until the icon there is blue.

## No dialogs on Linux

Install `zenity` or `kdialog`. See [what Linux needs](install.md#linux-packages).

## Questions

**Is this the same as mapping a network drive?**
:   For you, yes. But it works with any SSH server, while *Map network drive* in Windows needs a file server.

**Are my files copied to my computer?**
:   Only the ones you open, into the [cache](cache.md).

**Can I work offline?**
:   No. The drive shows what is on the server.

Still stuck? Choose [**Report a problem…**](using.md#report-a-problem) in the menu and send the report to your IT support. You can also [open an issue](https://github.com/dirkpetersen/drivethru/issues), but that is public: do not post the report there, or remove the names of servers, users and files first.
