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

## S3 storage

DriveThru can also show S3 buckets, from Amazon or from a local S3 service such as Ceph, as folders on the drive. This is an advanced feature that only a few users need, so it is not in the rest of this documentation. Users find it in the menu under **Advanced Config… > Add S3 Service…**

- **Keys:** DriveThru uses the profiles with access keys in `~/.aws`, the files of the AWS command line. It can add a profile there, and keeps a copy of the old files. It stores no keys anywhere else.
- **Single sign-on:** profiles of AWS IAM Identity Center (`sso_session`, or the older `sso_start_url`) work too, and so do roles (`role_arn` with `source_profile`) that such a profile or a profile with access keys may take. DriveThru does not sign in itself. When the sign-in is missing or has expired, it tells the user to run `aws sso login --profile NAME` in a terminal. Files that are saved meanwhile wait on the computer and are uploaded after the sign-in. Profiles with `credential_process`, and roles that ask for a code (`mfa_serial`), are not offered.
- **Earlier versions:** in a bucket with versioning, **Restore earlier version…** shows the earlier versions of a file, and deleted files, and restores them. The keys need the right to list and read versions (`s3:ListBucketVersions`, `s3:GetObjectVersion`). Without versioning DriveThru says so; it never turns it on. Whole folders cannot be restored from a bucket: a bucket has no snapshots.
- **Limits:** Renaming a file copies it on the server, so renaming a large folder takes long. Files show the time of their upload.
- **Ransomware warning:** it covers buckets too.

Two options, also with [`--unattended`](unattended.md), prepare S3 for your users. They are kept until you set them again:

| Option | What it does |
|---|---|
| `--s3-endpoint https://s3.example.edu` | The address that DriveThru suggests when a user sets up keys for a local S3 service. An empty value removes it. |
| `--s3-allow s3.example.edu,aws` | The only S3 servers that users can add or connect; `aws` is Amazon. `any` removes the limit, which is the default. |

!!! note
    `--s3-allow` prevents mistakes. It is not a security boundary: the setting is in a file of the user.

To build DriveThru without S3, which also makes the program about a third smaller:

=== "Linux and macOS"

    ```sh
    make linux DISABLE_S3=true
    ```

=== "Windows"

    ```powershell
    powershell -ExecutionPolicy Bypass -File make.ps1 windows -DisableS3 true
    ```

The files then have `-no-s3` in their names. They do not upgrade themselves, because the releases have S3.
