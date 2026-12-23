---
name: install-shared-cli
description: Install or update the `shared` CLI — the deploy tool for the self-hosted shared static-site platform (github.com/sdelcore/shared) — picking the right method for the current OS. Use when the user asks to install, update, or set up the shared CLI, or when a `shared` command fails because the binary is missing.
---

# Install the shared CLI

Install `shared`, the CLI for a Shared server's HTTP API (`shared deploy`,
`list`, `open`, `rm`, and other commands). The server (`sharedd`) runs elsewhere
on the network and supports Linux only. This skill does not install or start the
server. The CLI needs only permission to write to a user-writable `PATH`
directory.

## Steps

1. **Check if already installed**: if `shared --help` succeeds, skip to
   step 3. If the user asked for an update, reinstall with the same method.

2. **Install using the first matching method**:

   - **Nix** (`nix --version` works):

     ```sh
     nix profile install github:sdelcore/shared
     ```

     On NixOS with a flake-managed system config, offer to add it to the
     system flake instead if the user prefers declarative installs.

   - **Go 1.24+** (`go version` shows go1.24 or newer):

     ```sh
     CGO_ENABLED=0 go install github.com/sdelcore/shared/cmd/shared@latest
     ```

     Verify `$(go env GOPATH)/bin` is on `PATH`; add it to the shell profile
     if not.

   - **Release binary** (Linux and Windows only; macOS must use Go or Nix):
     find the latest version tag:

     ```sh
     curl -s https://api.github.com/repos/sdelcore/shared/releases/latest
     ```

     Download the asset for the OS/arch (note: no `v` prefix in filenames;
     `VERSION` is the tag minus `v`):

     | OS      | Asset                                  | Contains           |
     |---------|----------------------------------------|--------------------|
     | Linux   | `shared_VERSION_linux_{amd64,arm64}.tar.gz` | `sharedd` + `shared` (install only `shared`) |
     | Windows | `shared_VERSION_windows_{amd64,arm64}.zip`  | `shared.exe`       |

     Linux: extract and `install -m 0755 shared ~/.local/bin/` (or
     `/usr/local/bin` if the user prefers and has sudo). Windows: unzip
     `shared.exe` into a directory on `PATH`, e.g.
     `%LOCALAPPDATA%\Programs\shared\`, creating it and appending it to the
     user `PATH` if needed.

3. **Set the server URL**: `shared` defaults to
   `http://localhost:8787`. On a CLI-only machine, `localhost` points to that
   machine, not the server. Ask the user for the server URL if it is unknown
   (for example, `http://shared.example` or `http://<host>:8787`), then save it:

   - Unix shells: `export SHARED_SERVER=<url>` in the shell profile
   - Windows: `setx SHARED_SERVER <url>` (takes effect in new terminals)

4. **Verify the connection**: in a fresh environment with `SHARED_SERVER` set,
   run `shared list`. The command prints deployed sites or an empty list. If it
   reports a connection error, troubleshoot the URL or server reachability
   instead of reinstalling.
