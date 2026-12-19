# Vision

`cali` exists so that one person can manage every agent skill they use, personal and work, on every machine: see what is available, learn how a skill is used, load it, and keep all of them up to date, with their own edits intact.
It serves a person who keeps skills in git repos, takes skills from other people's repos, and uses them in Claude Code and GitHub Copilot on a Mac, Windows (Git Bash) and WSL, and it turns a manifest into installed, pinned skill folders.
It owns exactly one thing: the life of a skill on the machine, from a git source to a folder an agent reads, and the record of where that folder came from.

## Local edits are never lost

`cali update` merges upstream into the user's edit with a three-way merge, and a conflict stops the update (PR #1, PR #4).
Every folder that held an edit is backed up before it is replaced, and a failed swap restores what was already swapped (PR #1).
`cali sync` never deletes or overwrites a folder, and `--prune` removes only unmodified skills and backs them up first (PR #1, 587db14).
A feature that can discard an edit without a backup and a stop is refused, however convenient.

## The lock is the truth

Every skill is pinned to a commit, or to a tree for a same-repo source, in `cali.lock`, and the same lock gives the same folders on every OS (brief, ADR 0007).
A lock entry is trusted only when it matches `cali.yaml`, so a committed lock cannot redirect a fetch (PR #1).
Writes to `cali.yaml` change only the lines they own and leave every other byte alone, because manifest diffs are reviewed (issue #47, PR #48).
Keeping every skill up to date is core work: `status` and `list` show which are behind, and `update` brings them forward without losing an edit.
A pin changes only through `update`, so two machines on one lock stay identical.

## The same behavior on every machine

Mac, WSL and Windows share one global manifest with no environment variable (ADR 0009), and WSL can install into the Windows home when asked (ADR 0010).
Cali shells out to system `git` so credential helpers, SSH config and proxies behave as they do in the user's terminal (ADR 0001).
A source works over HTTPS with a token from the environment or `gh auth token`; no token reaches a command line, a manifest or a log.
A platform quirk is fixed in cali, never left as a manual step on one OS.

## See, search and learn

A user can find a skill and read what it does and how it is used before installing it (`find`, `show`, issue #27).
Any git repo is a valid source, the user's own or someone else's, and a source can name one skill, a folder or a whole repo (PR #28, README).
Personal and work skills sit side by side in the same manifests and are treated alike (brief).

## The orchestrator of agent skills

The direction, built in steps under ADR 0011, is that cali orchestrates the user's agent skills and the user talks only to cali about them.
The user describes a use case, cali recommends the skills that fit it, and cali loads them.
The CLI and the `/cali` skill are the base path, so it works where an employer blocks MCP; `cali mcp` is an addition for apps that speak MCP.
Cali manages the skills from then on, and the user does not manage them by hand.
A change toward this keeps every other principle here: the user's edits, pins and manifests stay theirs.

## Small, quiet and explicit

Cali is one static Go binary and adds a dependency, datastore or service only through an ADR (ADR 0002 to 0004).
Commands do what the everyday usage asks, and a dry run is the default for `update` (brief, issue #27).
Output is a styled table on a terminal and plain text or `--json` when piped, and a skipped skill is reported and exits 1, never hidden (PR #12, PR #46).
Slow work shows a loader, and a command that fetches says so (issue #37, PR #38, PR #46).

## Scope

Cali is not an AI agent today: it calls no model, and its update recommendations are rules (PR #1).
It is not a registry, a website or a public catalog, and it has no team, sharing or publishing features (brief).
It does not write, lint or evaluate skill content, and it does not resolve dependencies; `doctor` and `status` warn about unmet needs and install nothing (brief, ADR 0006).
It does not manage other tools' MCP servers or agent instruction files. It copies a skill into the folders an agent reads on request (ADR 0011), and `cali mcp` serves the same catalog and loading over MCP (ADR 0012), but it does not stream skills into context or run skill scripts.
It supports Claude Code and GitHub Copilot today because those are the subscriptions in use, and no design choice limits it to them; a new agent is added as a target through an ADR.
The repo holds itself to the same standard: gates run through `baseline gate`, each behavior has a test, and every decision with a cost has an ADR.

A change aligns when it moves cali toward orchestrating skills from the user's use case, or helps the user find, learn about, load or update skills from a git source into the folders an agent reads.
It must also keep every local edit and pin, behave the same on all three platforms, and add no dependency or service without an ADR.
A change should be resisted when it can lose an edit, makes cali a hosted catalog or registry for others, resolves or installs dependencies, or works on one OS only.
