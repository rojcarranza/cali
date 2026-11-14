# ADR 0015: One state per skill, one table for every command

Status: accepted (2026-11-14). Extends ADR 0014.

## Context

Seven places derived what state a skill is in, each from its own reading of the lock, the manifest and the folder. They disagreed. A ref changed only in `cali.yaml` showed `ok` in `status`, "ref changed: run cali update" in `sync` (which `update` then called up to date), and made `sync --frozen` fail. A source changed in `cali.yaml` made `sync` drop the lock entry and exit 0 when the folder differed, after which `status`, `sync` and `update` each pointed at another. A differing folder that was there before the entry reached the same loop. `catalog` said loaded for a folder `load` refused as modified.

## Decision

1. `internal/skillstate` holds one function, `Of`, that returns one named state from four facts: the lock entry against the manifest (none, matches, ref changed, source changed), whether the stored copy of the locked tree exists, the folder against it (none, present, same, behind, edited) and whether the skill is on-demand. The folder is read by one function, `Inspect`.
2. `Table` says, per state: the label and detail `status` prints, what `sync`, `update`, `remove` and `load` do (pass, fix, force, keep or refuse), the one command the agent hint names, and the words a command uses when it keeps or refuses. `status`, `sync`, `update`, `remove`, `load`, `catalog` and the agent hint read the labels, details, hint and words, and `remove` branches on its act; none repeats the words. The other acts document what each command does, and the CLI tests run each named way out end to end.
3. A test fails when a state has no way out: the hint must name a command that fixes or forces that state, and every combination of facts must reach a state in the table.
4. Two new states follow from the table. `ref-changed` names `cali update --apply`. `source-changed` keeps the lock entry, makes `sync` and `update` skip that skill (exit 1) and names `cali remove <skill>`, then `cali add`; `load` refuses it. A differing folder with no lock entry stays unmanaged in `sync` and names `cali remove --force <skill>`, then `cali add` (a backup is kept).
5. `remove` no longer needs `--force` for a folder that is behind with no edits. `catalog` gains a `state` field and column.

## Consequences

- `sync` no longer re-resolves a skill whose source or path changed in `cali.yaml`; before, it relocked from the new source. It never trusted the lock's source, and still does not fetch it.
- `status` can show `ref-changed` and `source-changed`; `--exit-code` counts both.
- Adding a state means adding a row; the test then says which command must leave it.
- No new dependency or service.
