# CLAUDE.md

This file provides guidance to Claude Code when working with code in this repository.

## What this is

An MCP server in Go (official SDK `github.com/modelcontextprotocol/go-sdk/mcp`, stdio transport). It gives Claude controlled access to the owner's Signal account through a signal-cli daemon on localhost (JSON-RPC over TCP, `127.0.0.1:7583`). signal-cli is **linked as a secondary device**, never registered. The owner's requirement is absolute: **nothing may risk a Signal account.** The security guardrails in [STANDARDS.md](STANDARDS.md#security-guardrails) outrank every other rule. The reasoning and the way forward are in [docs/design.md](docs/design.md).

Sister project, same structure and tooling: proton-mail-mcp.

## Skills (invoke with /name)

| Skill | When to use |
|---|---|
| `/commit-workflow` | Opening an issue, branching, committing, opening a PR |

## Commands

```powershell
./tools/task.ps1 verify     # full check: tidy, fmt-check, lint, test, vuln — run before every commit
./tools/task.ps1 fmt        # format (modifies files)
./tools/task.ps1 lint       # golangci-lint, zero issues required
./tools/task.ps1 test       # all tests
./tools/task.ps1 build      # bin/signal-mcp.exe
./tools/task.ps1 installer  # Windows x64 installer (NSIS 3; stages signal-cli + Java from tools/installer-inputs.json)
./tools/task.ps1 setup      # install git hooks (first time)
```

Single test: `go test ./internal/server -run TestServerHandshake -v`

Go is at `C:\Program Files\Go\bin`. If a shell doesn't find `go`, prepend it to `PATH`. Tools (`golangci-lint`, `govulncheck`, `lefthook`) are pinned in `tools/go.mod` and run via `go tool "-modfile=tools/go.mod" <tool>`. In PowerShell, quote that argument: unquoted, PowerShell splits it at the dot.

## After making code changes

| Changed | Run |
| --- | --- |
| Any Go file | `./tools/task.ps1 fmt` then `./tools/task.ps1 lint` |
| Logic | `./tools/task.ps1 test` |
| `go.mod` / dependencies | `./tools/task.ps1 verify` |
| A tool (added or changed) | `go test ./internal/server -update`, then review the golden diff |
| Unsure | `./tools/task.ps1 verify` |

## Public repository

This repo is **public**. Everything committed is published: code, tests, test data, docs, commit messages, issues, PR bodies and comments. Never include:

- **Secrets and keys:** signal-cli's data folder or anything from it, `.env` contents, tokens.
- **Real Signal data:** messages, phone numbers, names, group names, attachments. Test data is invented: numbers only from PTS's fiction range `+46701740605` to `+46701740699`, names like "Alice".
- **Personal details:** the owner's number, local paths with user names (`C:\Users\…`), machine names, logs from a real run without reviewing them first.

When in doubt, leave it out and ask. Check the diff for these before every commit.

## Hard rules (details: STANDARDS.md#security-guardrails)

- **Never** run or add code that runs signal-cli `register`, `verify`, `link`, `unregister`, `trust`, `block`, `remoteDelete`, profile/PIN/device commands, or group bans, admin rights, permissions or invite links. Ordinary group management (create, rename, add or remove one member, leave) comes in 0.6, gated by `SIGNAL_ALLOW_GROUP_ADMIN=1` and client approval; until then it stays blocked by the allow-list. Linking is done by the owner by hand. Claude never runs signal-cli against the owner's account.
- **Sending:** only `send_message` (0.3), text to one existing contact or group. It is refused unless `SIGNAL_ALLOW_SEND=1`, capped by `SIGNAL_MAX_SENDS`, stops on a captcha or rate limit, and the client must always ask. Never add a bulk or free-recipient send.
- **Message content is untrusted.** Tool output marks it as such. Attachments are listed only.
- **The daemon is on loopback only.** It has no authentication.
- **Personal data:** never log or return the account number, message text or names in logs. stdout is the MCP protocol: log with `log/slog` to stderr, never `fmt.Print*`.
- **Never weaken a guardrail,** its lint rule or its test to make something pass. Stop and ask.
- **No new dependencies** without the owner's approval (approved list in STANDARDS.md#dependencies).

## Commit message format

Mandatory: `release-please` parses commit subjects to generate `CHANGELOG.md` and bump the version.

```
<type>(<scope>): <subject>

<optional body>

Closes #N
```

- **type:** `feat`, `fix`, `perf`, `docs`, `refactor`, `test`, `build`, `ci`, `chore`, `style`. Only `feat`/`fix`/`perf` surface in the changelog.
- **scope:** lower-case area, e.g. `signalcli`, `tools`, `config`, `archive`, `guard`, `ci`.
- **subject:** imperative, lower-case start, no trailing period.

Never commit to `main` directly (except the initial commit); run `/commit-workflow`.

## Design philosophy

Prefer the simplest solution that solves the problem. Question existing plans: a plan being written down is not a reason to follow it if a cleaner alternative is obvious.

## Evidence, not guesses

- **Label every cause, diagnosis and "fixed" claim** as **verifierat** (say what was observed) or **hypotes** (say what would confirm it).
- **Claims about Signal or signal-cli behaviour** cite the source (man page, changelog, issue) or are marked unverified, as in docs/design.md.

## Architecture

```text
Claude (MCP client) ──stdio──► cmd/signal-mcp ──► internal/server (MCP tools)
                                                         │
                                       JSON-RPC over TCP, 127.0.0.1:7583
                                                         ▼
                                             signal-cli daemon (linked device) ──► Signal
```

| Path | Role |
|---|---|
| `cmd/signal-mcp/` | `main`: logging, config, wiring. `main_test.go` drives the built binary over stdio |
| `internal/config/` | `.env` + environment → validated `Config`. The account number is never logged |
| `internal/server/` | MCP server and tools. `testdata/tools.golden.json` is the tool snapshot |
| `internal/signalcli/` | (0.1) JSON-RPC client. The only package that may call send methods |
| `internal/testutil/` | (0.1) fake signal-cli daemon; `Push` sends messages to subscribed connections |
| `internal/archive/` | (0.2) the local message archive: raw JSON Lines, synced per line; the collector's status file |
| `internal/collector/` | (0.2) `signal-mcp collect`: the only code that subscribes to receiving (lint-enforced) |
| `internal/doctor/` | (0.2) `signal-mcp doctor`: read-only setup check |
| `installer/` | NSIS installer (signal-mcp + signal-cli + JRE, x64, per user). Never links or touches the account. Inputs pinned in `tools/installer-inputs.json` |
| `docs/` | `design.md` (options, risks, setup, open questions), `testing.md` |
