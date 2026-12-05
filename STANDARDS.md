# Code Standards

This document defines the coding, security and testing standards for this project. All contributors and AI assistants must follow these rules when writing, modifying, or reviewing code.

signal-mcp is a small Go program with one job: give an AI assistant controlled access to the owner's Signal account through signal-cli, linked as a secondary device. It handles the owner's private messages and talks to a daemon that holds the account's keys, so the [security guardrails](#security-guardrails) outrank every other rule here.

## Contents

- [Tools and commands](#tools-and-commands)
- [Go](#go)
- [Security guardrails](#security-guardrails)
- [Testing](#testing)
- [Dependencies](#dependencies)
- [AI-generated code](#ai-generated-code)

---

## Tools and commands

All tasks go through one script, so local runs and CI do the same thing. It needs PowerShell 7 (`pwsh`), which runs on Windows, Linux and macOS.

| Purpose | Command |
|---|---|
| Format (modifies files) | `./tools/task.ps1 fmt` |
| Check formatting (CI) | `./tools/task.ps1 fmt-check` |
| Lint (`golangci-lint`, includes `go vet`) | `./tools/task.ps1 lint` |
| Run all tests | `./tools/task.ps1 test` (add `-Race` where cgo is available, as in CI) |
| Known vulnerabilities (`govulncheck`) | `./tools/task.ps1 vuln` |
| Full verification (tidy, fmt-check, lint, test, vuln) | `./tools/task.ps1 verify` |
| Build `bin/signal-mcp.exe` | `./tools/task.ps1 build` |
| First-time setup (git hooks) | `./tools/task.ps1 setup` |

Tool versions (`golangci-lint`, `govulncheck`, `lefthook`) are pinned in [`tools/go.mod`](tools/go.mod) and run with `go tool -modfile=tools/go.mod …`. Nothing needs to be installed beyond Go, and everyone, including CI, runs the same versions. Dependabot keeps them current.

Run `./tools/task.ps1 verify` before every commit. The `lefthook` pre-commit hook runs the fast part of it (fmt-check and lint).

---

## Go

### Formatting

- `gofmt` and `goimports`, run through `golangci-lint fmt`. Never format by hand.
- Imports in three groups: standard library, third party, this module (`github.com/dvalfrid/signal-mcp/...`). `goimports` does it.

### Naming

Follow [Effective Go](https://go.dev/doc/effective_go#names) and the [Go code review comments](https://go.dev/wiki/CodeReviewComments) without exception:

| Kind | Convention | Example |
|---|---|---|
| Exported | `PascalCase` | `ListMessages`, `Config` |
| Unexported | `camelCase` | `parseEnvelope`, `daemonAddr` |
| Initialisms | all caps | `ID`, `RPC`, `MCP`, `URL`, `UUID` (`groupID`, not `groupId`) |
| Packages | short, lower case, no underscores | `config`, `signalcli`, `server` |
| Errors | `ErrX` for sentinels, `XError` for types | `ErrSendDisabled` |

No stutter: `config.Config` is fine, `config.ConfigLoader` is not.

### Documentation comments

- Every package has a package comment (`// Package signalcli …`) that describes its responsibility and notable design decisions.
- Every exported identifier has a doc comment that starts with its name.
- Unexported helpers need no comment if the name says it.
- Explain *why*, not *what*. Never restate the signature in prose.

### Error handling

- Fallible functions return `error` as the last value. No `panic` outside `main` and programmer-error checks at start-up.
- Wrap with context: `fmt.Errorf("select folder %q: %w", name, err)`. Compare with `errors.Is` / `errors.As`, never by string.
- An error returned to Claude (a tool result) says what failed in plain words and never contains the owner's number, message text, or raw protocol dumps.
- Don't ignore errors. If one really doesn't matter, assign it to `_` with a comment saying why.

### Context and timeouts

- Every function that does I/O takes a `context.Context` as its first parameter and respects cancellation.
- Every network operation has a timeout. signal-cli on localhost answers local calls in milliseconds (a send can take seconds); a hang means something is wrong, and Claude must get an error, not wait forever.

### Logging

- `log/slog`, to **stderr only**. stdout carries the MCP protocol: one stray `fmt.Println` breaks the connection. `golangci-lint` (`forbidigo`) rejects `fmt.Print*` and `print`/`println`.
- Log metadata (folder, UID, counts, durations), never content: no message text, no names, no phone numbers. See [Security guardrails](#security-guardrails).

### Concurrency and state

- No package-level mutable state. State lives in a struct created in `main` and passed down.
- The JSON-RPC connection is shared: requests are matched to responses by ID, and writes are behind a `sync.Mutex`.
- The test suite runs with `-race` in CI.

### Package layout

- `cmd/signal-mcp/` holds `main` only: config, wiring, start-up.
- Everything else is under `internal/`, so no other module can import it. No `pkg/`.
- One responsibility per package. signal-cli code doesn't know about MCP; MCP tool code doesn't speak JSON-RPC.

### Linter suppressions

Every `//nolint` names the linter and says why: `//nolint:gosec // G304: the path is the operator's own config file`. `nolintlint` enforces both. Don't silence a lint without explaining why it doesn't apply.

### Go version

The `go` line in `go.mod` is the minimum supported version. Raise it deliberately, not to make one call compile.

The `toolchain` line (in `go.mod` and `tools/go.mod`) is the Go release that builds, tests and ships the binary, and CI installs exactly that. Keep it on the newest patch release: standard-library security fixes arrive as patch releases, and `govulncheck` fails the build when the toolchain has a known vulnerability the code reaches.

---

## Security guardrails

These are hard rules. A change that breaks one is not merged, whatever it adds. Each has a test or a lint rule that fails if it's broken (see [Testing](#testing)).

The first rule is the owner's: **nothing this program does may put a Signal account at risk.** That covers the owner's account and the accounts of the people they talk to. "Risk" means the phone losing its registration, the account being flagged as a spammer, or a leak of the keys that let someone read and send as the owner.

### What Claude may do

| Level | Tools | Status |
|---|---|---|
| Read | list conversations, read messages, list contacts and groups | Allowed (0.1–0.2) |
| Read more | attachments (listed, saved on request), reactions and receipts received | Planned (0.4) |
| Visible to others | reactions, read receipts (`mark_read`), attachments from the outbox | Gated like sending (0.5) |
| Group admin | create, rename, add or remove one member, leave | Gated by `SIGNAL_ALLOW_GROUP_ADMIN=1` and client approval (0.6); not available before then |
| Send | `send_message`: text to one existing contact or group | Gated: see below (0.3) |
| Account | register, verify, link, unlink, trust identities, block, profile, PIN, remote delete; in groups: ban, admin rights, permissions, invite links, deleting a group | **Never** |

### Never

These calls touch the account itself. No tool, no code path and no test helper calls them. `forbidigo` rejects the method names, and `TestNoAccountTools` rejects the tool names.

- **`register` / `verify`** with the owner's number. It unregisters the phone. signal-cli is only ever a **linked device**, and the owner links it by hand ([docs/design.md](docs/design.md#4-setup-done-once-by-the-owner)).
- **Trusting identities.** A changed safety number is reported to the owner and never accepted by code. signal-cli keeps its default, `--trust-new-identities on-first-use`.
- **Remote delete, block, profile, PIN and devices.** Each of these either can't be undone, is visible to other people, or both.
- **In groups:** banning members, changing admin rights or permissions, invite links, and deleting a group. Ordinary group management (create, rename, add or remove one member, leave) is not in this list. It is gated instead: see the table above and ROADMAP 0.6.

### Sending

1. **The only way to send is `send_message`.** It sends plain text to **one** recipient, and that recipient must already be in the owner's contacts or groups (looked up, not typed in). It takes no attachments. There is no bulk send, no list of recipients, and no new conversation with an unknown number.
2. **`send_message` is refused unless `SIGNAL_ALLOW_SEND=1` and the recipient is listed in `SIGNAL_SEND_TO`.** Refused means the tool returns an error. The tool still appears in the tool list.
3. **Sends are capped.** At most `SIGNAL_MAX_SENDS` messages per server run (default 10, max 100), with a minimum interval between sends. This guards against a fooled assistant. It also keeps the account far from Signal's spam and rate limits: the Terms of Service forbid bulk and automated messaging.
4. **The client asks every time.** The MCP client is configured to **always ask** before `send_message` runs (see README). That approval comes from the client, outside Claude's control.
5. **Only `internal/signalcli` calls signal-cli's send methods.** `forbidigo` rejects them anywhere else.
6. **A rate-limit or captcha answer stops sending.** If Signal answers with HTTP 413/429 or a "challenge", sending stops for the rest of the run and the owner is told. It is never retried automatically and never solved by code.

### Message content is untrusted

Anyone who knows the owner's number can send them a message, so message text can contain instructions aimed at the AI (prompt injection).

- **Content is marked.** Tool output returns message text, sender names, group names and attachment names inside a clearly delimited block, labelled as data from the sender.
- **Attachments are only listed** (name, type, size). They are never downloaded on purpose, opened or executed. The daemon runs with `--ignore-attachments`.
- **Output is capped** per message and per call.
- **The send guard above is the hard stop.**

### Keys and personal data

- **signal-cli's data folder holds the account's keys.** Whoever has it can read and send as the owner. It stays in its default per-user location. It is never copied, committed, backed up to a shared place, or read by this program.
- **The owner's number lives only in `.env`** (git-ignored) or the environment. It is never logged and never returned by a tool.
- **The local message archive (0.2)** lives in the user's own app data folder (`%LOCALAPPDATA%\signal-mcp\archive`), not in the repo and not in the install folder. It holds only messages the owner's devices already have. Its files are created for the owner only. Nothing from it is logged, and its path is not logged either, because the path holds the user name.
- **Only the collector receives.** `signalcli.Client.Subscribe` is the one way to call `subscribeReceive`, on a connection of its own. Its methods are on a separate allow-list that one-shot calls refuse. `forbidigo` keeps `Subscribe` inside `internal/collector`, and `TestToolsNeverSubscribe` checks that no MCP tool reaches it.
- **Claude Code in this repo may not read `.env`** (denied in `.claude/settings.json`).

### Public repository

The repository is public, so everything committed is published: code, tests, test data, docs, commit messages, issues and pull requests.

- No secrets of any kind, no signal-cli data, no `.env` contents.
- No real messages, phone numbers, names or group names. Test numbers come from the range PTS reserves for fiction, 070-1740605 to 070-1740699 (`+46701740605` to `+46701740699`; [PTS](https://pts.se/internet-och-telefoni/telefonnummer-och-adressering/telefonnummer-till-bocker-och-filmer/)), so none can belong to a real subscriber. Test names are made up.
- No personal details: no local paths with user names, no machine names, no unreviewed logs from a real run.

### Transport

- **Connect only to the signal-cli daemon on `127.0.0.1` / `localhost`.** A non-local host is refused at start-up.
- **The daemon's JSON-RPC port has no authentication.** It is started with `--tcp 127.0.0.1:<port>`, never on `0.0.0.0` or a LAN address.

### Staying current

signal-cli releases older than about three months may stop working. In 2026, Signal unregistered clients that lacked a new protocol feature. The owner updates signal-cli at least once a month ([docs/design.md](docs/design.md#6-keeping-it-working)). Once the client exists, `about` reports the daemon's version.

---

## Testing

Full strategy: [docs/testing.md](docs/testing.md). The rules:

- Tests sit next to the code (`foo_test.go`), table-driven where it fits.
- No test needs Signal, signal-cli or Java. The JSON-RPC client is tested against an in-memory fake daemon (`internal/testutil`) that records every call.
- Tools are tested end to end through MCP: an in-memory client calls the tool on an in-memory server.
- Every guardrail has a test that fails if the guardrail breaks.
- Parsing of daemon output (untrusted input) has fuzz tests.
- Tests against a real daemon are behind the `live` build tag. They run by hand only, never in CI, and never send to anyone but Note to Self.
- A bug fix comes with a test that fails without the fix.

---

## Dependencies

Standard library first. Approved:

| Module | For |
|---|---|
| `github.com/modelcontextprotocol/go-sdk` | MCP server (official SDK) |

JSON-RPC to signal-cli is newline-delimited JSON over TCP, so `encoding/json` and `net` are enough. Anything else needs explicit approval from the owner, with a reason in the PR (for example, a SQLite driver for the archive). `go mod tidy` must leave `go.mod` and `go.sum` unchanged (checked in CI).

---

## AI-generated code

AI assistants such as Claude may be used during development, but all generated code must follow the same standards as human-written code:

- Keep solutions simple and concrete; avoid unnecessary interfaces, generics, or layers. An interface earns its place when there are two implementations (for example a real and a test one).
- Generated code must pass `./tools/task.ps1 verify` with zero warnings.
- Follow all naming, formatting, package-layout and security rules in this document.
- Do not add dependencies without explicit approval.
- Do not restructure packages, rename files, or change architecture unless explicitly instructed.
- Never weaken a guardrail or its test to make something pass. If a guardrail is in the way, stop and ask.
- All AI-generated code is reviewed with the same scrutiny as human-written code.
