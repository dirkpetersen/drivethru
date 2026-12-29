# Ransomware warning

Ransomware encrypts your files and asks for money. DriveThru looks at every changed file before it goes to the server. When **5 files within an hour** suddenly look encrypted, it stops all changes to your servers, turns the icon red and warns you.

## What to do when you see the warning

The warning lists the files and asks whether this is what you intended.

=== "I did not do this, or I am not sure"

    Choose **Cancel**.

    1. Disconnect the computer from the network.
    2. Call your IT support.

    DriveThru now changes, renames and deletes nothing on the server, also after a restart. You can still read files.

=== "I encrypted these files myself"

    Type the word **yes** (upper or lower case) and choose **OK**. A click alone is not enough.

    The changes go to the server, and DriveThru does not ask again for an hour.

## Afterwards

While changes are stopped, the menu has two more entries:

- **Review encrypted files…** shows the warning again, so you can still answer *yes*.
- **Discard waiting changes…** drops everything that has not reached the server, so the server keeps its files. Use it only when the ransomware is gone from the computer. A copy of the discarded changes stays in the `set-aside` folder of the [cache](cache.md#where-things-are) until you delete it.

## What counts as encrypted

A file counts when its content looks like random data although

- its type says otherwise (`.docx`, `.pdf`, `.txt`, `.csv` and many more, also with something added, such as `report.docx.locked`), or
- the file on the server was readable before.

DriveThru also notices when an encrypted copy is written next to a file and the original is then deleted. Password-protected Office and PDF files do not count, and neither do ZIP files.

Encrypting several files on purpose, for example with `gpg`, raises the warning too.

## Limits

!!! warning "This limits the damage. It does not replace backups."
    - Up to 4 files can be changed before the warning.
    - Encryption that leaves the start of a file readable is not noticed, nor are files under 256 bytes.
    - Malware that runs under your account can get around DriveThru, for example by using your SSH keys itself.

    Keep snapshots or backups on the server.
