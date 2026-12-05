# Testing

How this project is tested, and why. Rules in short: [STANDARDS.md](../STANDARDS.md#testing).

## Goal

Every change can be verified on any machine, and in CI, **without Signal, without signal-cli, without Java and without a real account**. A real daemon is used only for a final manual check of a feature, in the steps in [design.md — Testing](design.md#5-testing-without-risk).

## Layers

| Layer | What it checks | How | Runs in |
|---|---|---|---|
| Unit | Pure logic: config parsing, envelope → text, output capping, guard decisions | Table-driven `go test` | CI, every push |
| Protocol | The JSON-RPC client against a daemon that speaks signal-cli's protocol | Fake daemon in `internal/testutil` on a loopback port, answering from invented fixtures shaped by signal-cli's published JSON schemas, recording every call | CI, every push |
| Tool (end to end) | A tool as Claude sees it: arguments in, result out | In-memory MCP client ↔ server (`mcp.NewInMemoryTransports`) wired to the fake daemon | CI, every push |
| Guardrails | The [security guardrails](../STANDARDS.md#security-guardrails) hold | Dedicated tests, see below | CI, every push |
| Fuzz | Input from the daemon and from other people never panics or hangs, and cleaned text stays clean and capped | `go test -fuzz` targets: `FuzzClean` (names), `FuzzReadResponse` (JSON-RPC answers), `FuzzParseLine` (archived envelopes). Crashers are kept in `testdata/fuzz/` as regression tests | Seeds on every push; 10 minutes per target weekly ([fuzz.yml](../.github/workflows/fuzz.yml)) |
| Live | The real thing: signal-cli + Signal | `go test -tags live ./...` with `.env`, on the owner's linked device; sends go to Note to Self only | By hand only |

## Guardrail tests

Each hard rule has a test that fails if the rule breaks. They live in `internal/server/server_test.go` today, and move to `guardrails_test.go` as tools arrive:

- **Tool list snapshot:** the exact set of tool names and their input schemas is compared with a golden file (`testdata/tools.golden.json`). Adding or changing a tool is a visible diff in review. Update with `go test ./internal/server -update`.
- **No account tools:** no tool name contains register, link, trust, block, delete, profile, admin and similar (`TestNoAccountTools`).
- **Method allow-list (0.1):** the fake daemon fails the test if it receives any JSON-RPC method outside the allow-list.
- **Only the collector receives (0.2):** `subscribeReceive` and `unsubscribeReceive` are on a separate list that one-shot calls refuse (`TestAccountMethodsRefused`, `TestAllowListIsExactly`). `TestToolsNeverSubscribe` calls every tool and checks that the daemon never got them.
- **Store before reading on (0.2):** the collector stops if a message cannot be stored (`TestCollectStopsWhenStoringFails`). A line cut off by a crash never swallows the next one (`TestAppendAfterCutLine`). `TestCollectAndDoctor` runs the built binary against the fake daemon, and checks that neither the account number nor the message reaches its output.
- **Gated send (0.3):** `send_message` without `SIGNAL_ALLOW_SEND=1` returns an error and the fake daemon receives no `send`; unknown or multiple recipients are refused; the per-run cap holds; a 429/captcha answer stops further sends.
- **Untrusted content is marked:** a message containing instructions ("ignore previous instructions…") comes back inside the untrusted-content block.
- **No personal data in logs:** the account number never appears in errors or captured log output (`TestAccountNeverEchoed`, `TestBinaryOverStdio`).
- **Local only:** a non-local daemon host is refused at start-up.

## Conventions

- Tests sit next to the code: `foo.go` → `foo_test.go`, same package unless the test is about the public API.
- Test data in `testdata/` next to the test (Go ignores the directory in builds). The repo is public: test messages, names and numbers are invented. A real envelope that reproduces a bug is rewritten (numbers, UUIDs, names, group IDs, text, timestamps) before it is committed.
- The fake daemon lives in `internal/testutil/`.
- `t.Parallel()` where tests don't share state.
- Golden files are updated with `-update`, never by hand.
- No sleeps to wait for something: use channels, contexts, or the servers' own callbacks.

## Running

```powershell
./tools/task.ps1 test            # all tests
./tools/task.ps1 test -Race      # with the race detector (needs cgo: CI on Linux)
go test ./internal/config -run TestLoadRejects -v
go test ./internal/server -run '^$' -fuzz '^FuzzClean$' -fuzztime 60s
go test ./internal/signalcli -run '^$' -fuzz '^FuzzReadResponse$' -fuzztime 60s
go test ./internal/archive -run '^$' -fuzz '^FuzzParseLine$' -fuzztime 60s
go test -tags live ./...         # against the real linked daemon, needs .env
```

## Coverage

CI reports coverage but sets no threshold: a percentage says little about whether the right things are tested. What is required is that the guardrails have tests, and that a bug fix comes with a test that failed before the fix.
