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

The first line of the menu says the same in words, for example *Uploading 3 files*.

!!! warning "Before you shut down, or open a file on another computer"
    Wait for blue. Files that were not uploaded stay on your computer and are uploaded the next time DriveThru connects.

## The menu

| Entry | What it does |
|---|---|
| **Connect** / **Disconnect** | Shows or removes the drive. Disconnecting waits up to a minute for uploads. |
| **Open drive** | Opens the drive in the file manager. |
| *Your services* | Each has **Open**, **Change…** and **Remove…**, and **Connect again** when it is not connected. |
| **Add Service…** | Adds a folder on a server, step by step. |
| **Change drive letter…** | Windows only. |
| **Use macFUSE** | Only on a Mac with [macFUSE](how-it-works.md#macfuse). Off means NFS. |
| **Start when I log in** | On by default. |
| **Quit DriveThru** | Disconnects and quits. |
| **About DriveThru…** | Version, credits, and [upgrade](install.md#upgrade). |

**Change…** shows all settings of a service in one window. The drive disconnects for a moment when you save. **Remove…** removes the service from your drive; the files on the server stay.

After a [ransomware warning](ransomware.md) there are two more entries: **Review encrypted files…** and **Discard waiting changes…**

## When the connection is lost

After sleep or a network change, DriveThru signs in again by itself. With keys you notice nothing. If it cannot sign in, the icon turns red and only the services on that server are affected.
