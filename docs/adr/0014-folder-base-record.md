# ADR 0014: Record the version each skill folder was written from

Status: accepted (2026-11-14). Extends ADR 0005 and ADR 0009.

## Context

Cali assumed every installed folder was written from the version `cali.lock` pins. That is false whenever the lock moves without the folder: after `cali update -g` in one of two homes (ADR 0009), after a pull of a lock changed on another machine, or after an interrupted run. An unedited old folder was then reported `modified`, `sync` kept it, `update` said "up to date", and the next upstream change showed the old upstream text as a local edit. In the two-homes run an edited folder never received the change and the printed `--resolve` command failed with "that file has no conflict". ADR 0009 says `sync` brings the other side to the shared lock; it did not.

## Decision

1. Matching, no new state. When a folder differs from the stored copy of the locked tree, Cali compares it with the other copies in `<data>/pristine`. An equal copy means the folder is behind with no edits: `status` reports `behind`, and `sync` replaces it with the locked version after a backup (`updated x (claude): behind, no edits; backup ...`). An edited folder is still never overwritten by `sync`. `sync` does not touch a loaded on-demand skill, so for one `status` points at `cali update --apply`, and `unload` removes a folder that is behind with no edits.
2. Recording. Cali records the tree each folder was last written from in `<data>/bases.json`: `{"version": 1, "folders": {"<absolute folder path>": "<tree SHA>"}}`. Add, sync, update and load write it; remove, prune and unload delete the entry. `update` merges a folder from its recorded base rather than from the locked tree, and still plans a folder that is behind when upstream did not move, so an edited folder in the second home gets its conflict shown and resolvable.
3. The base of a folder is chosen in this order: equal to the locked copy; the recorded tree (when its pristine copy exists); an equal stored copy; the locked copy, treated as edited.

The file is per machine and lives in `<data>`, not in `cali.lock`: the lock stays free of per-machine data and absolute paths (`internal/lock/lock.go`), and each home keeps its own folders. A missing or damaged file loses only step 2; step 1 still works. Failing to write the record is a warning and never stops a folder change already under way. Pristine copies are never deleted, so a recorded base stays available.

## Consequences

- New state `behind` in `cali status` and `status --json`; `--exit-code` treats it as a finding.
- New file `<data>/bases.json`. Folders written by an earlier Cali have no record; unedited ones are still matched, edited ones fall back to the locked copy as before.
- `update` can now plan a skill whose upstream tree equals the lock; it prints `updated x: folders brought to the locked version` instead of "up to date".
- No new dependency or service.
