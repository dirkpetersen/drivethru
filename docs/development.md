# Development

You need Go (the version is in `go.mod`) and Git. Development works on Windows and on Linux.

=== "Windows"

    ```powershell
    powershell -ExecutionPolicy Bypass -File make.ps1 check     # format, vet, tests
    powershell -ExecutionPolicy Bypass -File make.ps1 windows   # dist\drivethru-windows-*.exe
    powershell -ExecutionPolicy Bypass -File make.ps1 linux
    ```

=== "Linux and macOS"

    ```bash
    make check           # format, vet, tests
    make windows linux   # dist/
    make mac             # on a Mac only: the menu bar needs cgo
    ```

    `make mac` and `make live` on a Mac need the headers of macFUSE: `brew install --cask macfuse`. `MACFUSE=false` builds without macFUSE.

Add `ENTERPRISE=false` (or `-Enterprise false`) for the [standard edition](editions.md).

!!! warning
    Running a built program installs it over `~/.local/bin/drivethru` and starts it. Quit a running DriveThru first.

## Test against a real server

On Linux or macOS, with a key in your SSH agent:

```bash
make live TARGET=you@server.example.edu
```

This signs in, shows the drive, works on files as Word does (with LibreOffice when it is installed), checks the result on the server and removes its test folder.

## Where things are

| Folder | What is in it |
|---|---|
| `cmd/drivethru` | The program: tray, setup, About and upgrade |
| `internal/drive` | Settings, the mount, the cache settings, the ransomware guard |
| `internal/sshx` | SSH client and helper |
| `internal/dialog` | Native dialogs for each system |
| `internal/shutdown` | The question when the computer shuts down during uploads |
| `internal/mail` | Opens an email draft with a report |
| `internal/release` | Finds and downloads GitHub releases |
| `docs` | This site |

`CLAUDE.md` in the repository has the design decisions and the traps.

## This site

It is built with [Zensical](https://zensical.org) and published from `main`:

```bash
pip install zensical
zensical serve
```

## Make a release

Add the changes to `docs/changelog.md`, then push a tag such as `v1.2.0`. GitHub Actions builds all files and publishes the release.

Issues and pull requests are welcome on [GitHub](https://github.com/dirkpetersen/drivethru). For larger changes, open an issue first.
