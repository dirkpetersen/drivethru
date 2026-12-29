# DriveThru

![DriveThru: grab your files to go](images/banner.svg){ .banner }

**Folders on your SSH servers, as one ordinary drive.** DriveThru is a small app for Windows, macOS and Linux that lives in the system tray or menu bar and uses mature file transfer software such as [RClone](https://rclone.org/). Enter your server once, and your remote folders appear in File Explorer, in Finder or in your file manager.

[Install DriveThru](install.md){ .md-button .md-button--primary }
[Quick start](quick-start.md){ .md-button }

<div class="grid cards" markdown>

-   :lucide-hard-drive:{ .lg .middle } **One drive for all servers**

    ---

    Each service is a folder on the same drive: `T:\hpc`, `T:\lab`.

    [:lucide-arrow-right: Quick start](quick-start.md)

-   :lucide-key-round:{ .lg .middle } **Sign in once**

    ---

    SSH keys, agent, password and Duo-style two-factor, also through a bastion host. One approval, not one for every file.

    [:lucide-arrow-right: Sign-in](sign-in.md)

-   :lucide-file-text:{ .lg .middle } **Ready for Office**

    ---

    Word, Excel and PowerPoint open, edit and save files like on a local drive.

    [:lucide-arrow-right: Files and cache](cache.md)

-   :lucide-circle-check:{ .lg .middle } **You see what is uploaded**

    ---

    The color of the icon shows whether your files have reached the server.

    [:lucide-arrow-right: Menu and icon](using.md)

-   :lucide-shield-alert:{ .lg .middle } **Ransomware warning**

    ---

    When files suddenly look encrypted, DriveThru stops all changes to the server and asks you first.

    [:lucide-arrow-right: Ransomware warning](ransomware.md)

-   :lucide-history:{ .lg .middle } **Earlier versions**

    ---

    Get back an old or deleted file yourself, if your storage keeps snapshots.

    [:lucide-arrow-right: Earlier versions](restore.md)

-   :lucide-refresh-cw:{ .lg .middle } **Reconnects by itself**

    ---

    After sleep, a new network or a VPN, the drive comes back without a question.

    [:lucide-arrow-right: When the connection is lost](using.md#when-the-connection-is-lost)

-   :lucide-building-2:{ .lg .middle } **Made for organizations**

    ---

    Runs only on managed computers, uses the user name of your organization and installs unattended.

    [:lucide-arrow-right: For IT](editions.md)

</div>

Under the hood, DriveThru is written in Go and has [rclone](https://rclone.org) built in. See [How it works](how-it-works.md).
