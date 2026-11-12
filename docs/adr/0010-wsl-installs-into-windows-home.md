# ADR 0010: WSL can install into the Windows home

Status: accepted (2026-11-01); home detection amended 2026-11-12 (CALI-14). Reverses the **WSL** decision in design spec section 6 ("never writes to the Windows profile").

## Context

Design spec section 6 kept the Linux binary in WSL away from the Windows profile. The reason was to avoid `/mnt/c` and `\\wsl$` translation. ADR 0009 already reads the global manifest from the Windows home in WSL. The remaining gap: at work the editors that read skills (VS Code, JetBrains) run on Windows and read `%USERPROFILE%\.copilot\skills`, while cali is often run from WSL, whose `~/.copilot/skills` they never see (SCR-14 piece 4).

## Decision

- `--windows-home` (persistent flag, needs `-g`) makes global installs, status, list, update and remove use the Windows home instead of the WSL home. It is opt-in; without it nothing changes, so the spec's default stays.
- The Windows home is the first of these that resolves: `$CALI_WINDOWS_HOME`; Windows' `%USERPROFILE%`, asked through `cmd.exe` interop and mapped to a WSL path; the one `Users` folder that PATH points into (WSL appends the Windows PATH); the one directory under `/mnt/*/Users/*` or `/*/Users/*` named like `$USER` (or `$LOGNAME` when `$USER` is unset); the only such directory. Only directories count, never files such as `desktop.ini`, and Public, Default, Default User and All Users are skipped. Unresolved, cali stops, lists the directories it found and names `CALI_WINDOWS_HOME`. The flag outside WSL, without the variable, is an error.
- On Windows (`cali.exe` in Git Bash or PowerShell) the home is already the Windows one, so the flag does nothing there.
- Combine with `--target copilot` (SCR-14 piece 1) to skip the Claude folder.
- `<data>` and `<cache>` (pristine copies, backups) stay in the WSL home, as in ADR 0009; only the install folders move. No new dependency, datastore or service.

## Consequences

- `cali sync -g --windows-home --target copilot` in WSL fills the folders Windows editors read.
- Writes go through the DrvFs mount, which is slower than the WSL filesystem.
- On shared Windows machines (VDI) the `Users` folder holds other people's profiles, so a plain glob picked wrongly or stopped; asking Windows first fixes that. Without interop, other automount roots may still need `CALI_WINDOWS_HOME`.
