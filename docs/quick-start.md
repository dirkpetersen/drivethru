# Quick start

## 1. Add your first service

A *service* is a folder on an SSH server. At the first start DriveThru asks for one, step by step:

| Question | What to enter |
|---|---|
| **SSH server** | For example `login.cluster.example.edu` |
| **User name** | Your user name on the server. The Enterprise edition asks only [when your computer does not know it](editions.md#user-names), and only once. |
| **Bastion (jump) host** | Only if you must go through another server first. Otherwise leave it empty. |
| **Service name** | The name of the folder on your drive. The default is the first part of the server name. |
| **Folder** | The shared folder with your data, such as `/projects/mylab`. If you leave it empty you get your home folder, where you can edit files but [not store new ones](cache.md#your-home-directory). |
| **Drive letter** (Windows) | Asked once. The default is the first free letter counting down from `T`. |

## 2. Sign in

With an SSH key there is nothing to do. Otherwise enter your password and approve the two-factor request on your phone. The first time, DriveThru shows the fingerprint of the server and asks you to confirm it.

## 3. Open your files

=== "Windows"

    File Explorer shows the drive **DriveThru (\\\\rclone)**. Your files are in `T:\<service>`.

=== "macOS"

    Your files are in `/Volumes/drivethru/<service>`, or in `~/drivethru/<service>` when that folder cannot be made.

=== "Linux"

    Your files are in `~/drivethru/<service>`.

!!! tip "Wait for blue"
    Saved files go to the server a few seconds later. When the [icon](using.md#the-color-of-the-icon) is blue, everything is uploaded. If you shut down earlier, you are asked whether you want to wait.

## Add more servers or folders

Choose **Add Service…** in the menu. The new service appears next to the others on the same drive. Services on the same server share one sign-in.
