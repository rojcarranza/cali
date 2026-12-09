# Setup

## Install

You need `go` (1.27+) and `git` on PATH.

```sh
go install github.com/rojcarranza/cali/cmd/cali@latest   # puts cali in $(go env GOPATH)/bin
cali --version                                           # prints the commit
```

Or build from a clone; `make install` copies `cali` to a folder on PATH:

```sh
git clone https://github.com/rojcarranza/cali.git ~/Dev/projects/cali
cd ~/Dev/projects/cali
make install        # Git Bash without make: sh scripts/install.sh
cali --version
```

`make install` copies `cali` to `~/.local/bin` (`~/bin` on Git Bash) and adds that folder to PATH if needed. Use `BINDIR=/some/dir make install` for another folder. `make uninstall` removes only the binary.

## Log in to GitHub

Private repos need a token. Cali reads `GITHUB_TOKEN` or `GH_TOKEN`, then falls back to your gh login for github.com (`gh auth token --hostname github.com`):

```sh
gh auth login
```

The token goes only to `github.com`, through git's environment.
When GitHub rejects it, such as an expired token or one for a GitHub Enterprise host, Cali fetches once more without it, so public repos still install.
Cali fetches over HTTPS only, even when your git config sends GitHub to ssh with `url."git@github.com:".insteadOf https://github.com/`, so a private repo needs the token even if your ssh key reaches it.

## Set up your skills repo

```sh
cali setup github:rojcarranza/agent-skills-work # once per computer: no clone needed
cali load roj-one-slide                         # from any folder
```

`cali setup` adds the repo to `sources` in your global `cali.yaml` and installs the `cali` skill. `cali load <name>` then finds the skill in that repo, pins it, records it as `load: on-demand` and copies it in. In WSL, setup also saves your Windows home, and `load`, `unload`, `sync`, `update`, `status`, `list` and `remove` with `-g` cover both it (VS Code, JetBrains) and the WSL home (Copilot CLI, Claude Code); see [ADR 0013](docs/adr/0013-load-from-skills-repos.md).

## First run without setup

```sh
export CALI_DEFAULT_SOURCE=github:rojcarranza/agent-skills-work # add to ~/.zshrc or ~/.bashrc
cali sync -g                                                    # answers yes: installs every skill globally
cali list -g
```

Then see [README.md](README.md) for adding, updating and removing skills.

## Where Cali keeps its files

| Dir | macOS / Linux / WSL | Windows | Holds |
|---|---|---|---|
| config | `~/.config/cali` | `%USERPROFILE%\.config\cali` | global `cali.yaml`, `cali.lock` |
| data | `~/.local/share/cali` | `%LOCALAPPDATA%\cali\data` | pristine copies and backups. Do not delete |
| cache | `~/.cache/cali` | `%LOCALAPPDATA%\cali\cache` | git mirrors, safe to delete |

`CALI_CONFIG_DIR`, `CALI_DATA_DIR` and `CALI_CACHE_DIR` override them. So do the `XDG_*` variables, except on Windows.

Git Bash and WSL can share one global `cali.yaml` ([ADR 0009](docs/adr/0009-home-relative-config-dir.md)):

- **Git Bash and PowerShell** run `cali.exe`, whose `~` is `C:\Users\<you>`. Create the global manifest from there first.
- **WSL** uses `/mnt/c/Users/<you>/.config/cali/` (any drive, or `/c/...` with automount `root = /`) when its own `~/.config/cali/cali.yaml` does not exist. If several Windows users have one, Cali uses none of them, and global commands warn you to set `CALI_CONFIG_DIR`.
- Skills are still installed in each home. After `cali update -g` on one side, run `cali sync -g` on the other.
- An older `%APPDATA%\cali\cali.yaml` keeps working until `%USERPROFILE%\.config\cali` exists.

## Work on the code

```sh
go build -o bin/cali ./cmd/cali     # build
go test -v ./...                    # test
go vet ./... && golangci-lint run   # lint (golangci-lint v2.15.0 or later, the one on PATH is what the no-mistakes gate runs)
go run ./scripts/sizecheck .        # size check, part of `make lint`
make quick                          # before a push: size check, build, vet and lint
make nightly                        # full suite with the race detector and no cache
```

The size check fails when a code file passes 1,000 lines and is not on `.baseline-long-files`, or when a listed file grows past its listed count. A listed file may shrink: lower its count, or remove its line once it is under the limit. Split a long file rather than adding it to the list.

Try a build without touching your real skills. Point `HOME` and the Cali dirs at a scratch folder:

```sh
(
  export GITHUB_TOKEN="$(gh auth token --hostname github.com)"
  export HOME="$PWD/tmp/home" CALI_CONFIG_DIR="$PWD/tmp/config" CALI_DATA_DIR="$PWD/tmp/data" CALI_CACHE_DIR="$PWD/tmp/cache"
  mkdir -p "$HOME"
  ./bin/cali add -g github:rojcarranza/agent-skills-work --skill roj-grill-plan
  ./bin/cali list -g
)
```

Read first: `docs/brief.md`, `docs/superpowers/specs/2026-10-16-cali-design.md`, and `docs/adr/`. A new dependency needs an ADR first. Tests come first; commits follow Conventional Commits with a scope. `graphify-out/` is a committed code graph: run `graphify update .` after code changes.
