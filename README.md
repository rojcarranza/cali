# Cali

Cali installs agent skills from git repos into Claude Code and GitHub Copilot, pins each one to a commit in `cali.lock`, and updates them later without losing your local edits. Install it first: [SETUP.md](SETUP.md).

Skills land where the IDEs look for them, so once installed you can run them in Claude Code or Copilot:

| Scope | Claude Code | Copilot | `cali.yaml` / `cali.lock` |
|---|---|---|---|
| Project (default) | `.claude/skills/<name>` | `.github/skills/<name>` | project root |
| Global (`-g`) | `~/.claude/skills/<name>` | `~/.copilot/skills/<name>` | `~/.config/cali/` |

## Add skills

```sh
cali add github:rojcarranza/agent-skills-work                           # every skill in the repo
cali add github:rojcarranza/agent-skills-work --skill roj-explain-logic # one skill
cali add github.com/addyosmani/agent-skills --skill code-simplification # someone else's repo
cali add -g github:rojcarranza/agent-skills-work                        # global: every project
```

A source is `github:<owner>/<repo>`, `github.com/<owner>/<repo>` or an `https://` URL, including a Bitbucket Data Center clone address such as `https://bitbucket.example.com/scm/PROJ/repo.git` (or `scm/~user/repo` for a personal repository). You can also add `//<folder>` to name one skill folder, and `@<ref>` to pin a branch, tag or commit: `github:obra/superpowers//skills/brainstorming@v1.2.0`.

If the repository is a Claude plugin or marketplace (it has `.claude-plugin/plugin.json` or `marketplace.json`), Cali installs only the skills the plugin names, so a repo that keeps a second copy of each skill still installs cleanly.

`--target claude` or `--target copilot` installs for one IDE only.

## Update skills

```sh
cali update                                              # dry run for every skill
cali update github:rojcarranza/agent-skills-work --apply # every skill from that repo
cali update github:rojcarranza/agent-skills-work --skill roj-explain-logic --apply
```

Without `--apply`, `update` shows only what would change. If you edited a skill, Cali merges upstream into your edit. When both sides changed the same lines, it stops and asks. Pick `--keep-mine` or `--take-upstream`, or decide per file with `--resolve SKILL.md=ours|theirs|merge`.

## See what you have

```sh
cali list                  # project skills
cali list -g               # global skills
cali list -a               # both, with a SCOPE column
cali find acquire          # search the source repos of project and global skills
cali show roj-explain-logic  # source, commit and install paths (falls back to global)
cali status                # ok, modified (you edited it), behind (no edits, older version), ref-changed or source-changed (cali.yaml no longer matches cali.lock), or a newer upstream commit
```

## Import the skills your Claude uses

```bash
cali import claude                                   # list skills of your installed, switched-on Claude plugins
cali import claude --manifest ~/agent-skills-work/cali.yaml -g --skill brainstorming
cali import claude --all
```

Writes each skill to `cali.yaml` pinned to the commit Claude installed, and installs nothing; run `cali sync` after, on this or another computer. Skills already in `cali.yaml` are kept. Without `--skill` or `--all` it asks on a terminal and otherwise only lists.

## Remove a skill

```sh
cali remove acquire-codebase-knowledge
```

The skill is backed up, deleted, and dropped from `cali.yaml`. Cali prints the backup path and the `cali add …` command that restores it. Add `--force` if you edited the skill.

## Sync from `cali.yaml`

Commit `cali.yaml` and `cali.lock`. On another machine or a fresh clone:

```sh
cali sync          # install everything in cali.yaml at the commits in cali.lock; an unedited older folder is backed up and replaced
cali sync -g       # install this project's cali.yaml into your home folder, for every project
cali sync --frozen # CI: fail instead of changing cali.lock
cali sync --prune  # also delete installed skills you just dropped from cali.yaml (unmodified only, backed up first); plain sync forgets them, so prune on the same run
```

`cali sync -g` in a project is short for `cali sync -g --manifest cali.yaml`. Only `sync` makes that switch, so pass `--manifest cali.yaml` to later `-g` commands on those skills, for example `cali update -g --manifest cali.yaml --apply`.

**Load any skill from your skills repos.** Run `cali setup github:owner/skills` once per computer. Then `cali load <name>` from any folder finds the skill in that repo (its skill folders first, then the list in its own `cali.yaml`), records it as `load: on-demand` with a lock pin in your global `cali.yaml` and `cali.lock`, and copies it in. A project whose `cali.yaml` names the skill keeps using the project. A name in two repos stops and asks for `--from <repo>`; a name in none exits 1 and suggests `cali find`. In WSL, `setup` saves your Windows home and `load`, `unload`, `sync`, `update`, `status`, `list` and `remove` with `-g` cover both homes, with a `home` field on JSON rows (ADR 0013).

**On-demand skills.** Add `load: on-demand` to a skill in `cali.yaml` and `sync` pins it and stores its pristine copy but does not copy it into the skills folders, so its description stays out of every chat. `update` still moves its pin, and `status` shows it as `on-demand` until it is loaded. `cali catalog` lists what is available, `cali load <name>` copies the pinned skill into the skills folders and prints the paths, and `cali unload <name>` removes it again unless you edited it (ADR 0011). The `cali` skill in `skills/cali` ties these together as `/cali <what you want to do>`: the agent reads the catalog, loads the skills that fit, and uses them. Keep `cali` itself always installed.

**MCP.** `cali mcp` runs an MCP server on stdio with two tools, `search_skills` and `load_skill`, over the same catalog and load code (ADR 0012). Register the command `cali mcp` (add `-g` for global skills) in your agent app's MCP settings; each app has its own. Where an employer blocks MCP, `/cali` and the CLI do the same job.

**Default global manifest.** To make plain `-g` commands (`list -g`, `find`, `show`, `status -g`, `update -g`, `remove -g`) use that manifest, set its absolute path once in your shell profile:

```sh
export CALI_MANIFEST="$HOME/path/to/agent-skills-work/cali.yaml"   # your clone
```

`--manifest` still wins over `CALI_MANIFEST`, and `sync -g` in a project still uses that project's `cali.yaml`. Project scope ignores `CALI_MANIFEST`.

**First run.** If there is no `cali.yaml` yet, `sync` offers to install a default skill repo. Set it once in your shell profile:

```sh
export CALI_DEFAULT_SOURCE=github:rojcarranza/agent-skills-work
```

`cali sync -g` then asks `Install every skill from github:rojcarranza/agent-skills-work?`. Without a terminal it only prints the `cali add` command to run.

## Commands

| Command | Does | Flags |
|---|---|---|
| `cali add <source>` | Install skills and record them | `--skill`, `--target`, `--adopt` |
| `cali update [source\|names]` | Dry run; `--apply` writes | `--skill`, `--keep-mine`, `--take-upstream`, `--resolve`, `--json`, `--target` |
| `cali list` | Installed skills, and whether each is at its latest upstream version | `-a`, `--json`, `--offline`, `--target` |
| `cali catalog` | Every skill in `cali.yaml` with its description, `load` mode and whether it is loaded now; reads only the lock and pristine store | `-a`, `--json` |
| `cali mcp` | Serve `search_skills` and `load_skill` to an agent over MCP on stdio | `--target` |
| `cali setup <repo>` | Add a skills repo to `sources`, install the `cali` skill, save the Windows home in WSL; safe to rerun | |
| `cali load <name>...` | Copy skills into the skills folders and print the paths, looking a new name up in your skills repos and recording it; a folder that differs is kept | `--target`, `--from` |
| `cali unload <name>...` | Remove loaded `load: on-demand` skills; an edited folder is kept | `--target` |
| `cali import claude` | Write Claude plugin skills into `cali.yaml`, pinned | `--skill`, `--all`, `--claude-dir` |
| `cali find <query>` | Search source repos | `--offline`, `--json` |
| `cali show <name>` | One skill's source, commit, paths | `--json` |
| `cali status` | Edits, folders behind the lock, newer commits, missing skills | `--exit-code`, `--offline`, `--json`, `--target` |
| `cali remove <name>` | Back up and remove | `--force`, `--target` |
| `cali doctor` | Folders each app reads; duplicates, leftovers, folders a stopped run left (`interrupted`), skipped names, Claude-only skills, unmet `cali-env` and `cali-tools` needs (`cali-tools: python3|python` accepts either) | `--exit-code`, `--json` |
| `cali sync` | Install from `cali.yaml` / `cali.lock` | `--frozen`, `--prune`, `--target` |
| `cali init` | Create an empty `cali.yaml` | |

`--target claude|copilot` on sync, update, status, list and remove acts on that target only (`cali sync -g --target copilot` installs for Copilot only). `remove --target` keeps the skill in `cali.yaml` for its other targets.

`--windows-home` (with `-g`, in WSL) installs into your Windows home, where Windows editors read skills: `cali sync -g --windows-home --target copilot`. Cali asks Windows which profile is yours and falls back to the `Users` folders; `CALI_WINDOWS_HOME` overrides both. Git Bash already uses the Windows home (`docs/adr/0010-wsl-installs-into-windows-home.md`).

Every command takes `-g` (global scope) and `--manifest <path>` (use that `cali.yaml`; the lock sits next to it). In global scope, `$CALI_MANIFEST` is the default for `--manifest`.

## Agent mode

For AI agents that run cali in a terminal (Copilot Chat, Claude Code). Pass `--agent` or set `CALI_AGENT=1`:

- Cali never prompts. `cali sync` with no `cali.yaml` prints the `cali add` command instead of asking.
- A usage error (unknown flag or command, wrong arguments) exits 2; other failures exit 1.
- `cali list` and `cali status` open with a total (`27 skills: 25 ok, 2 outdated`, or `0 skills`) and end with a `next:` line naming the command to run.

The repo ships a skill that teaches an agent this: `cali add github:rojcarranza/cali --skill cali -g`.

## Good to know

- `sync` installs whatever a repo's `cali.yaml` names. Sync only repos you trust.
- A skill in the same repo as `cali.yaml` is written `.//skills/<name>`. It is read at the checked-out commit and never fetched.
- Private repos need `gh auth login` or `GITHUB_TOKEN`. See [SETUP.md](SETUP.md).
- `find` shows a one-line ASCII loader on any terminal of known width except `TERM=dumb`. `export CALI_LOADER=princess` brings back the walking ice princess on a color terminal; elsewhere the plain loader stands in.
- Copilot paths for JetBrains are unverified (`docs/adr/0006-copilot-targets.md`). Run `cali doctor` to see the folders each app reads and any duplicate, leftover, interrupted swap, skipped or Claude-only skill.
