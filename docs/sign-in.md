# Sign-in

DriveThru has its own SSH client. It does not need an `ssh` program.

## What it tries, in order

1. **Key files:** those named by `IdentityFile` in your SSH config, then `id_ed25519`, `id_ecdsa` and `id_rsa` in `~/.ssh`.
2. **Your SSH agent:** the Windows OpenSSH agent, or `ssh-agent` on macOS and Linux.
3. **Password, then two-factor:** DriveThru chooses Duo Push and shows a small window until you approve the request on your phone.

You sign in once per server. All files go through that one connection.

## Passwords

DriveThru **never writes a password to disk**. While it is running, it keeps a password that a server has accepted in its memory, so it can sign in again after sleep or a network change without asking you. It is forgotten when you quit DriveThru, log off or restart.

- A password is used again only for the same service and the same server.
- When a server refuses it, for example because you changed it, DriveThru forgets it and asks you.
- A two-factor request can still come each time DriveThru signs in again. If you approve too late or refuse, DriveThru does not send another one until you choose **Connect again**.

With SSH keys there is no password at all, so we recommend them.

## Server fingerprints

At the first contact DriveThru shows the fingerprint of the server and asks you to confirm it. It is then remembered in `~/.ssh/known_hosts`.

## Bastion hosts

If a server can only be reached through another one, enter that one as the **bastion (jump) host**, for example `me@bastion.example.edu`. The Enterprise edition uses the same user name there as on the server.

You type your password once: DriveThru uses it for the bastion host and for the server behind it, if the user name is the same. If the server does not accept it, DriveThru asks for its password. A two-factor request can still come from each of the two.

## Your SSH config

DriveThru writes its entries to `~/.ssh/config.d/drivethru` and includes that file from `~/.ssh/config`, after making a backup. So `ssh drivethru-<service>` works in a terminal too.

If you already have a `Host` entry for a server, DriveThru uses it and does not change it. You can also enter the name of the entry as the server. If your entry has another user name, DriveThru makes its own entry with the same bastion, port and keys.
