# ADR 0011: On-demand skill loading

Status: accepted (2026-11-12). Supersedes non-goal 2 of the brief (`load`) and the "does not stream skills into context" line of VISION.md.

## Context

Cali installs every skill in the manifest into the skills folders, and an agent loads every installed skill's description into every chat. The author's manifest lists 39 skills with about 15,100 characters of descriptions. Claude Code caps descriptions near 1% of the context window and drops the least used ones past that. VISION.md already names the direction of cali orchestrating skills from the user's use case, but two lines forbade it: VISION.md's scope said cali "does not stream skills into context", and the brief's non-goal 2 said "no `load`".

## Decision

Loading a skill on demand is in scope, in this narrow form:

- A manifest skill may set `load: on-demand` (default `always`). `sync` still resolves, pins and stores its pristine copy, but does not copy it into a skills folder.
- `cali catalog --json` lists every manifest skill with its description and state, so the agent the user is already talking to can pick skills for a use case.
- `cali load <name>...` copies the pinned pristine copy into the skills folders and prints the paths; `cali unload <name>...` removes them. Unload keeps any folder that was edited, and backs up nothing it removes because it removes only a folder identical to the pristine copy (VISION.md: local edits are never lost).
- One skill, `cali`, stays always installed. It tells the agent to read the catalog, load the skills that fit, and read each loaded `SKILL.md` by its path.

Cali still calls no model and does not run skill scripts. "Streaming a skill into context" stays out: cali copies files, and the agent reads them. Cali resolves no dependencies; when a skill needs another, the catalog shows its `requires` and the agent loads both.

## Consequences

- VISION.md scope and the brief's non-goal 2 are reworded to match.
- A loaded skill stays until it is unloaded.
- Loads use the same scope flags as `sync` (`-g` for the home folders).
- A later MCP mode can serve the same catalog and load code; it needs its own ADR and library decision.
