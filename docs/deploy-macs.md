# Deploy on Macs

You can install DriveThru on many Macs with Jamf Pro, Microsoft Intune or another management system. One script does it. It downloads DriveThru, checks the file, installs it for the user who is logged in, and sets up your server.

## Before you start

**The Mac must be managed.** The downloads are the Enterprise edition, which refuses to run on a personal Mac. Managed means enrolled in mobile device management (MDM), the system an organization uses to manage its computers remotely. Jamf and Intune are such systems, so a Mac enrolled in one of them qualifies, and DriveThru needs no other setup for this. Apple's Platform SSO and Microsoft Defender for Endpoint count too ([all rules](editions.md#what-counts-as-managed)). To check the enrollment of a Mac, run this in Terminal:

```bash
profiles status -type enrollment
```

DriveThru accepts the Mac if the answer has `MDM enrollment: Yes`.

**User names.** On a Mac with Apple's Platform SSO, DriveThru signs in to the server with the name of the user's account on the Mac. On other Macs it asks the user once for the name at your organization. See [User names](editions.md#user-names).

**DriveThru is not signed by Apple yet.** macOS blocks such a program when it was downloaded with a browser. Files that a script downloads with `curl` do not normally have this problem. Security software that allows only signed programs can still block DriveThru.

**Shared Macs need care.** Without macFUSE, other people who are logged in to the same Mac could reach the drive. Read [the warning about shared Macs](how-it-works.md#shared-macs).

## The script

Change `SERVER` and `SERVICE`. Add other [options](unattended.md#options), such as `--bastion-host`, to the last line.

```sh
#!/bin/sh
SERVER="login.example.edu"
SERVICE="hpc"
VERSION="v1.3.0"
SHA256="88068d4bf58e74ffdac78ff083a1445b535954a4097a1ed33d42a95010da4ba8"

set -e
cd /
# DriveThru is installed per user. Jamf runs scripts as root, so find out who
# is logged in and run the setup as that user.
if [ "$(id -u)" -eq 0 ]; then
  user=$(echo "show State:/Users/ConsoleUser" | scutil | awk '/Name :/ && ! /loginwindow/ { print $3 }')
  case "$user" in
    "" | root | _mbsetupuser) echo "Nobody is logged in. Try again later."; exit 1 ;;
  esac
  uid=$(id -u "$user")
  as_user() { launchctl asuser "$uid" sudo -H -u "$user" "$@"; }
else
  as_user() { "$@"; }
fi

dir=$(mktemp -d /private/tmp/drivethru.XXXXXX)
trap 'rm -rf "$dir"' EXIT
curl -fsSL -o "$dir/drivethru-macos" \
  "https://github.com/dirkpetersen/drivethru/releases/download/$VERSION/drivethru-macos"
echo "$SHA256  $dir/drivethru-macos" | shasum -a 256 -c -
chmod 755 "$dir" "$dir/drivethru-macos"

as_user "$dir/drivethru-macos" --unattended --no-mac-fuse \
  --ssh-server "$SERVER" --service-name "$SERVICE"
```

For another version, change `VERSION` and take `SHA256` from the file `SHA256SUMS` of that [release](https://github.com/dirkpetersen/drivethru/releases).

`--no-mac-fuse` makes all Macs use NFS. Leave it out if you also deploy [macFUSE](how-it-works.md#macfuse) and allow its kernel extension.

## Set it up

=== "Jamf Pro"

    1. Add the script under **Settings**, **Scripts**.
    2. Create a policy with this script.
    3. As the trigger, choose **Recurring Check-in**. You can also offer the policy in Self Service.
    4. As the execution frequency, choose **Once per computer**, and turn on the automatic retry after a failure. The script fails when nobody is logged in, and then has to run again.
    5. Set the scope to a few test Macs first.

    Jamf runs scripts as root. The script switches to the user who is logged in.

    **Once per computer** sets up only the user who is logged in at that time. If a Mac has several users, choose **Once per user per computer** with the **Login** trigger, and mind the warning about shared Macs.

=== "Microsoft Intune"

    1. Go to **Devices**, **macOS**, **Shell scripts** and add the script.
    2. Set **Run script as signed-in user** to **Yes**.
    3. Leave **Script frequency** at **Not configured**: the script then runs once.
    4. Set **Max number of times to retry if script fails** to 3.
    5. Assign it to a group with a few test users first.

    Intune looks for new scripts about every 8 hours. The Macs need a direct connection to the Internet: Intune does not support a proxy for scripts. See [Microsoft's documentation](https://learn.microsoft.com/en-us/intune/device-management/tools/run-shell-scripts-macos).

DriveThru is a single program file, not an installer package or an app. So it cannot be uploaded as a package or an app in Jamf or Intune as it is.

## What users see

- DriveThru appears in the menu bar, and starts at each login.
- macOS can show a notice that a background item was added. A **Managed Login Items** profile approves it in advance (macOS 13 or later): use the rule type **Label** with the value `io.github.dirkpetersen.drivethru`.
- At the first connection, DriveThru shows the fingerprint of the server. On Macs without Platform SSO it first asks for the user name. Users without an SSH key are then asked for their password and the two-factor approval.

## Updates and problems

- **Updates:** DriveThru tells users about a new version and offers to [upgrade](install.md#upgrade). Or run the script again with the new version. A DriveThru that is running stays at the old version until the user quits it or logs in again.
- **Exit code:** `0` is success. With `1`, the output of the script has the reason, and so does the [log](cache.md#where-things-are) of the user if DriveThru itself failed.
- **"This is the Enterprise edition…":** DriveThru found [no sign](editions.md#what-counts-as-managed) that the Mac is managed.
