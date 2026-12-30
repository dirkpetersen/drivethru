# Editions

| | Enterprise (default) | Standard |
|---|---|---|
| **Runs on** | Computers that an organization manages | Any computer |
| **User name on the server** | One name for all servers and bastion hosts, see [User names](#user-names) | You choose for each service |
| **Release files** | Yes | No, build it yourself |
| **Upgrade in About** | Yes | Shows that there is a new version |

Everything else is the same.

## What counts as managed

| System | Managed means |
|---|---|
| Windows | Joined to an Active Directory domain or to Entra ID, or Microsoft Defender for Endpoint is running. A personal PC with only a work account added does not count. |
| macOS | Enrolled in mobile device management (MDM), Apple's Platform SSO is configured, or Jamf, Intune or Microsoft Defender for Endpoint is running. See [how to check a Mac](deploy-macs.md#before-you-start). |
| Linux | Joined to a domain with `realmd`, or Microsoft Defender for Endpoint is running |

One of these is enough. Defender for Endpoint counts only when it is connected ("onboarded") to an organization, not the Defender that is part of Windows or the one for home users.

Any organization counts, not one in particular. The check runs at every start, before anything is installed.

!!! note
    The check keeps DriveThru off personal computers in normal use. It is not a security boundary: the source code is public, and anybody can build the standard edition. Control access on the server. See [how DriveThru fits into a ransomware strategy](ransomware.md#a-speed-bump-in-a-ransomware-strategy).

## User names

The Enterprise edition uses one user name for all servers and bastion hosts: the one you have at your organization.

| Computer | User name |
|---|---|
| Windows | The name you are signed in with. DriveThru never asks. |
| macOS with Apple's Platform SSO | The name of your account on the Mac. DriveThru does not ask. |
| macOS without Platform SSO | Your account on the Mac can have another name, so DriveThru asks once. |
| Linux, joined to a domain, with a domain account | The name you are signed in with. DriveThru does not ask. |
| Other Linux computers and local accounts | DriveThru asks once. |

The domain is left out: `CORP\jdoe` and `jdoe@example.edu` become `jdoe`. On Windows computers with only Entra ID it is the part of the sign-in name before the `@`.

Where DriveThru asks, you can correct the name with **Change…** in the menu of any service; it then changes for all of them. For an [unattended setup](unattended.md), `--username` gives the name. Where DriveThru does not ask, user names in saved settings are corrected and `--username` is ignored.

## Build the standard edition

You need [Go](https://go.dev/dl/) and Git.

=== "Windows"

    ```powershell
    git clone https://github.com/dirkpetersen/drivethru.git
    cd drivethru
    powershell -ExecutionPolicy Bypass -File make.ps1 windows -Enterprise false
    ```

    The program is `dist\drivethru-standard-windows-amd64.exe`.

=== "macOS"

    ```bash
    git clone https://github.com/dirkpetersen/drivethru.git
    cd drivethru
    make mac ENTERPRISE=false
    ```

    The program is `dist/drivethru-standard-macos`. This needs the Xcode command line tools.

=== "Linux"

    ```bash
    git clone https://github.com/dirkpetersen/drivethru.git
    cd drivethru
    make linux ENTERPRISE=false
    ```

    The program is `dist/drivethru-standard-linux-amd64`.

## Home directory

Home directories on research computing systems are for settings and software, not for data. So by default DriveThru stores [no new files in the home directory](cache.md#your-home-directory) on a server, and tells users to use a shared folder. The downloads are built this way. To build without this limit:

=== "Linux and macOS"

    ```sh
    make linux HOME_NO_UPLOAD=false
    ```

=== "Windows"

    ```powershell
    powershell -ExecutionPolicy Bypass -File make.ps1 windows -HomeNoUpload false
    ```

The files then have `-home-upload` in their names. They do not upgrade themselves, because the releases have the limit.
