---
name: cali
description: Pick and load the right agent skills for a task with the cali CLI, then use them. Use when the user types /cali or asks which skill fits a task, or to install, sync, update or remove skills.
argument-hint: "<what you want to do>"
---

# /cali: the one skill you talk to

Cali keeps the user's agent skills pinned in `cali.yaml`. Most are `load: on-demand`: stored, but not installed, so they cost no context until you load them. You pick the ones that fit the user's request, load them, and use them.

The user's request: $ARGUMENTS

If that is empty, ask the user what they want to do.

Always run cali in agent mode, so it never waits for input:

```sh
export CALI_AGENT=1        # or pass --agent on every command
```

## 1. Read the catalog

Claude Code runs this line when the skill starts and puts the result here:

!`cali catalog -a`

If no catalog appears above (Copilot does not run it), run `cali catalog -a --json` yourself. Each skill has a `name`, a `description`, `load` (`always` or `on-demand`), `loaded` (installed now), `requires` (other skills it needs) and a `scope` (`project` or `global`).

## 2. Pick the skills

- Match the user's request to the descriptions. Pick the fewest skills that cover it; do not load a skill "just in case".
- A skill already `loaded` needs no `cali load`.
- If a picked skill lists `requires`, pick those too. Cali does not resolve them for you.
- If nothing fits, say so and offer `cali find <query>`; do not guess.

## 3. Load them

```sh
cali load <name> [<name>...]        # add -g for skills whose scope is global
```

If a skill is not in the catalog but the user's skills repo has it, `cali load <name>` finds it there (set up once with `cali setup <repo>`), records it and loads it. A name in several repos exits 1 and asks for `--from <repo>`; a name in none exits 1: offer `cali find <name>`.

Cali copies each skill into the skills folders and prints a line per folder with its path, such as `loaded x (claude): /path/to/x`. If it exits 1 with `kept ... modified`, the user edited that folder: tell them, and use the folder as it is. Do not delete it.

## 4. Use them

Claude Code picks up a new skill folder without a restart. In Copilot a chat that is already open may not list it, so read `<path>/SKILL.md` from the printed path and follow it, including the other files it names. Then do the user's task with those skills, and tell the user which ones you loaded.

## 5. Unload

A loaded skill stays loaded until it is unloaded. When the task is done, offer to run `cali unload <name>` (add `-g` for global). Cali keeps any folder the user edited and says so. Never unload a skill the user did not ask you to, and never unload a skill whose `load` is `always`.

## Managing skills

| Task | Command |
|---|---|
| See what is installed and its state | `cali status -g` (home folder) or `cali status` (project) |
| Install every skill in a repo | `cali add github:<owner>/<repo> [-g]` |
| Install one skill | `cali add github:<owner>/<repo> --skill <name> [-g]` |
| Install what `cali.yaml` lists | `cali sync [-g]` |
| Preview updates | `cali update [-g]` |
| Apply updates | `cali update --apply [-g]` |
| Remove a skill | `cali remove <name> [-g]` |

Add `--json` for machine-readable output. Add `-g` to use the home folder instead of the project.

In agent mode a usage error (unknown flag, unknown command, wrong arguments) exits 2 and any other failure exits 1. `cali list` and `cali status` start with a total, such as `27 skills: 25 ok, 2 outdated`, and a `next:` line at the end names the command to run next. Run it, or tell the user why not.

## Rules

- Run `cali status` before and after a change, and report the totals line.
- `cali update` is a dry run; only `--apply` writes. If it reports a conflict, stop and ask the user which side to keep (`--keep-mine` or `--take-upstream`).
- Do not use `--force` or `--adopt` unless the user asked for it.
- Do not edit installed skill folders by hand; change the source and run `cali update`.
