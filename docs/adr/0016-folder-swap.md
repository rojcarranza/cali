# ADR 0016: One folder swap, with a recorded step

Status: accepted (2026-11-16). Extends ADR 0005 and ADR 0014.

## Context

Replacing a skill folder (stage a new tree, set the old folder aside, check it, swap, record, clean) was written by hand five times: `add`, `update`, `remove`, `sync` (install, replace a folder that is behind, prune) and `load` (load, unload). Each had its own undo and three had their own test hook. An `update` that stopped between the swap and the lock write left a `.cali-old-*` folder; the next run moved the lock but the leftover stayed. With a leftover present `status`, `list`, `doctor` and `sync` said nothing; only `update` warned.

## Decision

1. `internal/swap` holds one type, `Swap`, with named steps: `Stage` writes the new tree beside the folder, `Aside` moves the old folder to `.cali-old-*` and checks its bytes (it moves it back and returns `ErrChanged` when they differ), `Place` renames the staged tree in (`ErrAppeared` when the name is taken), `Finish` removes the old folder unless it changed after `Aside`. A caller skips the steps it has no use for: `add` has no old folder, `remove` no new tree.
2. One `Undo` puts the folder back from whichever step the swap reached. It removes the staged tree and a tree it placed, and moves the old folder back. It never touches a folder it did not create or move.
3. One test hook, `swap.Hook`, runs before each step (`stage`, `aside`, `place`, `finish`, and `commit` for `update`, once every folder is placed and before the lock is written). A hook that returns `swap.ErrCrash` stops the swap where it stands, as a killed process would. It replaces the three package-level hooks. `Deps.Rename` stays: it injects a failing rename into any step.
4. Recording. Each swap writes `<data>/swaps/<id>.json` (`name`, `final`, `staging`, `old`, `step`) as it reaches a step and deletes it when it is done or undone. A record that cannot be written is ignored, like `bases.json` (ADR 0014): the swap still runs and `doctor` still finds the folders by name.
5. Recovery. `add`, `sync`, `update --apply`, `remove`, `load` and `unload` call `swap.Recover` first. A swap recorded at `stage` has its staged tree removed. A swap recorded at `aside` has the old folder moved back, unless the folder's name is taken again: then both are named and left. A swap recorded at `place` has the old folder backed up (`<data>/backups`) and removed, which finishes it; the new folder was already in place. Recovery says what it did.
6. `cali doctor` lists every `.cali-old-*` and `.cali-staging-*` folder in the skill folders it reads as `interrupted`, with the recorded step when there is one. A folder with no record, such as one an older Cali left, is listed and never deleted.

## Consequences

- Fixed: a stopped `update` is finished by the next run, and `doctor` lists what a stopped run left.
- `swap.Hook` is the one place tests stop a swap. Adding a swap site means calling the same type.
- `status` and `list` still do not list leftovers; `doctor` is the command for them.
- New directory `<data>/swaps`. No new dependency or service.
