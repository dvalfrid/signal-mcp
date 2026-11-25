# Roadmap

Each milestone is one release. Later milestones widen what Claude may do, so each one starts only when the previous one is in daily use and trusted. Reasoning and open questions: [docs/design.md](docs/design.md).

## 0.0 — Foundation (this commit)

- ✅ Repository, tooling, CI and lint guardrails copied from proton-mail-mcp.
- ✅ `internal/config`: `.env` / environment, `SIGNAL_ACCOUNT` (E.164, never logged), local host only, send switch and send cap.
- ✅ `internal/server`: MCP server with the `about` tool.
- ✅ Guardrail tests: tool snapshot, all tools read-only, no account tools, account number not in logs.

## 0.1 — Connect and look up (read-only)

Before starting: the owner has done steps 1–4 of [design.md — Setup](docs/design.md#4-setup-done-once-by-the-owner): signal-cli linked to the owner's account, receive-only, as in [design.md — Testing](docs/design.md#5-testing-without-risk).

- `internal/signalcli`: JSON-RPC 2.0 client over TCP to the daemon. Newline-delimited JSON, request IDs, notifications on a channel, per-call timeout, reconnect.
- `internal/testutil`: fake daemon that answers from invented fixtures and records every method called.
- `about` also reports the daemon's version and whether it is reachable.
- Tools: `list_contacts`, `list_groups`.
- Guardrail tests: the fake daemon never receives a method outside an allow-list (`version`, `listContacts`, `listGroups`, `subscribeReceive`, `unsubscribeReceive`, later `send`).

## 0.2 — Read messages

- `--receive-mode manual`: subscribe at start, drain the queue, keep listening while the session lasts.
- Local archive (JSON Lines in the user's app data folder, see open question 2 in the design doc).
- Tools: `list_conversations`, `read_conversation`, `search_messages`. Output marks content as untrusted and is capped. Attachments are listed only.
- Fuzz test for envelope parsing.
- Use reading for a while with sending off before 0.3.

## 0.3 — Send on command

- Tool: `send_message`: text only, one recipient resolved from contacts or groups, refused unless `SIGNAL_ALLOW_SEND=1`, at most `SIGNAL_MAX_SENDS` per run, a minimum interval between sends, and a stop on captcha/413/429.
- README: client configured to ask every time.
- Guardrail tests: refused without the flag, refused for unknown recipients and multiple recipients, the cap holds, nothing but `send_message` reaches `send`, a rate-limit answer stops further sends.
- The first real send goes to "Note to Self".

## Later (ideas, not commitments)

- `signal-mcp collect` run by Task Scheduler, if messages are lost between sessions.
- Warn in `about` when signal-cli is older than 60 days.
- Read-only import of older history from Signal Desktop's database.
- Read receipts, reactions: each needs its own risk assessment.
