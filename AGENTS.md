# Cali

Go CLI for discovering, installing, loading, updating and managing AI agent skills.

## Commands
- Build: `go build -o bin/cali ./cmd/cali`
- Test: `go test -v ./...`
- Lint: `make lint`, which runs the size check `go run ./scripts/sizecheck .`, then `go vet ./... && golangci-lint run`
- Run: `go run ./cmd/cali --version`
- Quick check before a push: `make quick`, which runs the size check, build, vet and lint
- Nightly suite on main: `make nightly`, the full suite with the race detector and no cache

## Rules
- Read `VISION.md` before proposing or accepting a change: it says what Cali accepts and resists.
- Tests first (TDD). A task is done only when its verify command passes.
- Follow the ADRs in `docs/adr/`. No new dependency, datastore or service without a new ADR.
- Small commits with clear messages.
- Ask before deleting, overwriting or renaming any existing file.
- Never touch `.env*` files.

## Pull requests
- No PR without a GitHub issue. Put `Closes #<n>` in the PR body. If none exists, create one before opening the PR.
- Crew pushes run the gate as a check only: `no-mistakes axi run --intent-file <file> --skip pr,document,ci,test,intent,review,push`, then `git push origin <branch>`. Run `no-mistakes init` in your working copy before each gate run (safe to repeat): the gate reads the working copy that last ran it, and once that copy is deleted a run starts nothing and reports `fork/exec .../git: no such file or directory`.
- Right after opening a PR, run `/code-review` on it. The crew gate run skips the gate's Review step, so this is the PR's only review. Fix every confirmed finding on the PR branch, re-run the tests, and push before asking for merge.

## When compacting, keep
- Current task
- Open decisions and anything the user rejected
<!-- baseline:start v2 - kept current by baseline -->
## Working rules
- Find or create the issue first. Name the branch `<type>/<short-topic>`.
- Run the quick check, then push once through the gate: no-mistakes axi run --intent-file <file> --skip pr,document,ci,test,intent,review,push, then git push origin <branch>.
- Secrets live in Infisical. Never commit one or put one on a command line.
- No code file over 1,000 lines.
- Keep the README and documents current in the same pull request.
- Read VISION.md before judging what is worth building, once it exists.
- Write and fix tests by the test rules in `~/.baseline/rules/test-rules.md`.
<!-- baseline:end -->
