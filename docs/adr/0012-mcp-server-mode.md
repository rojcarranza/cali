# ADR 0012: MCP server mode

Status: accepted (2026-11-12). Extends ADR 0011. Supersedes the "does not manage MCP servers" part of VISION.md's scope for cali's own server only.

## Context

ADR 0011 lets an agent search the catalog and load skills through the CLI and the `/cali` skill. Agent apps that speak MCP (Claude Code, and GitHub Copilot in VS Code, JetBrains, Visual Studio and the CLI) can call typed tools instead of reading terminal output, and a few tool definitions replace many always-loaded skill descriptions. An employer can switch MCP off: on Copilot Business and Enterprise the MCP policy is off by default and admins can allow only a registry or a list. Whether MCP works on the author's work computer is unknown.

## Decision

Add `cali mcp`, an MCP server over stdio, in the same binary.

- Two tools: `search_skills` (words describing a use case, returns catalog rows ranked by matching words) and `load_skill` (names, returns each folder's path and its `SKILL.md` path, or `kept` for an edited folder).
- Both call the code behind `cali catalog` and `cali load`. The server holds no state, adds no port and no network access, and the process runs as the user who starts it.
- `/cali` and the CLI stay the base path and keep working where MCP is blocked. MCP is an addition, never a requirement.
- The server reads the manifest and lock for each call, honors `-g`, `--manifest` and `--target`, and writes nothing to stdout except protocol messages.
- Cali still calls no model and runs no skill script. It does not edit any app's MCP settings file; the user adds `cali mcp` to each app by hand.
- Add the dependency `github.com/modelcontextprotocol/go-sdk` v1.8.0, the official Go SDK (verified: latest release listed by `go list -m -versions`). Alternative considered: hand-written JSON-RPC over stdio, rejected because the protocol (initialize, schemas, versioning) is the SDK's job and drifts.

## Consequences

- The binary grows by the SDK and its six indirect dependencies (jsonschema-go, oauth2, segmentio encoding and asm, uritemplate, x/time).
- A skill returned by `load_skill` is a folder path; the agent reads `SKILL.md` and its other files by path, as with the CLI.
- Each app keeps its own MCP settings; README shows the command to register.
