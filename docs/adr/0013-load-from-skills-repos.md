# ADR 0013: Load any skill from your skills repos

Status: accepted (2026-11-12). Builds on ADR 0007 (same-repo sources), 0008 (default global manifest), 0010 (Windows home) and 0011 (on-demand loading).

## Context

Setting cali up on a new computer meant cloning a skills repo, linking its `cali.yaml`, and passing `-g --manifest ... --windows-home` to every load. The skills repo (`agent-skills`) and cali were tied together, and `cali load roj-one-slide` failed unless the skill was already in a manifest.

## Decision

1. **`sources:` is `cali load`'s lookup.** `cali setup <repo>` adds the repo to `sources:` in the global `cali.yaml` (created if missing) and installs cali's own skill. `cali load <name>` for a name the manifest does not list looks, in order: the skill folders of each source, then the list in each source's own `cali.yaml` (an installed copy under `.claude/skills` or `.github/skills` counts only when nothing else has the name). The skill is recorded as `load: on-demand` with a lock pin, stored, and copied in. One match is used; several different places stop the load and ask for `--from <source>`; none exits 1 and suggests `cali find`. A name already recorded loads from the store with no fetch (`--from` only picks among places for a name not recorded yet), and `unload` keeps the record. The record keeps a list entry's source and ref only; targets come from your own `cali.yaml`.
2. **Scope without flags.** A project is used only when its `cali.yaml` names the skill; otherwise the global scope is. `-g`, `--manifest` and `CALI_MANIFEST` behave as before.
3. **A source's list is read leniently.** That `cali.yaml` belongs to someone else and may come from a newer cali, so the reader maps `.//path` to the source repo, skips unknown fields and entries it cannot parse, reads another version with a warning, and prints one warning each. The user's own `cali.yaml` stays strict, but the error names the field, the cali version and the update command.
4. **Per-machine Windows home.** In WSL, `cali setup` saves the Windows home it found (ADR 0010 order) in the data dir (`windows-home`), which is per machine and never shared. After that, `load`, `unload`, `sync`, `update`, `status`, `list` and `remove` with `-g` (and a flag-free `load` that falls to the global scope) run once per home: the WSL home for Copilot CLI and Claude Code, the Windows home for VS Code and JetBrains. Text output gets a heading per home; JSON rows get a `home` field (`wsl` or `windows`). `--windows-home` still means the Windows home alone. Manifest, lock and store are shared: each pass of `sync`, `update` and `remove` starts from the same manifest and lock, and the files end as the first pass left them. One lock cannot hold two pins, so when the passes end differently (an edited folder kept in one home) cali warns and points to `cali status -g`.
5. `cali --version` prints the commit (`make install`) or the module version (`go install`).

## Consequences

- Another computer needs `go install` (or `make install`) and `cali setup <repo>`; no clone.
- A skill loaded on one computer is recorded on-demand, so another computer's `sync` pins it but does not copy it.
- Lookup reads the repo from its host, not a local clone; unpushed edits are tried with `--manifest`.
- A fetch error in one source is a warning while another source answers.
- MCP `load_skill` shares the lookup; it covers the home `cali mcp` runs in, not both.
