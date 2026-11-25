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

- `signal-mcp collect`: an always-on receiver, run by Task Scheduler, against a daemon in `--receive-mode manual`; it is the only connection that calls `subscribeReceive`. It appends each raw notification to the archive and flushes it to disk **before** parsing.
- Local archive: JSON Lines in the user's app data folder, deduplicated on (sender, timestamp). See open question 2 in the design doc.
- `signal-mcp doctor`: checks that the daemon is reachable, reports its version and age, and shows when the collector last wrote.
- Tools: `list_conversations`, `read_conversation`, `search_messages`.
  - Output marks content as untrusted and is capped.
  - Senders who are not in the owner's contacts are flagged.
  - Attachments are listed only.
- Fuzz test for envelope parsing.
- Use reading for a while with sending off before 0.3.

## 0.3 — Send on command

- Tool: `send_message`. It sends text only, to one recipient looked up in the contacts or groups.
  - It is refused unless `SIGNAL_ALLOW_SEND=1` and the recipient is in `SIGNAL_SEND_TO`.
  - It sends at most `SIGNAL_MAX_SENDS` per run, with a minimum interval between sends.
  - It stops on a captcha or HTTP 413/429.
  - A timeout is reported as "unknown" and never retried.
- README: client configured to ask every time.
- Guardrail tests: refused without the flag, refused for unknown recipients and multiple recipients, the cap holds, nothing but `send_message` reaches `send`, a rate-limit answer stops further sends.
- The first real send goes to "Note to Self".

## 0.4 — Attachments, reactions and receipts: reading

The owner wants these. Reading first, because reading adds nothing other people can see.

- **Attachments:**
  - The daemon stops running with `--ignore-attachments`, and signal-cli downloads attachments into its own folder.
  - The tools list attachments (name, type, size).
  - `save_attachment` copies one, on the owner's request, into an attachments folder. It is never opened or executed, as in proton-mail-mcp.
  - Images can be shown with an image tool. What an image shows is untrusted, like message text.
- **Reactions and receipts:** shown in `read_conversation` ("Alice reacted 👍", "read by 3 of 5"). Received receipts and reactions are just data.
- **Edits and remote deletes by others:** shown as such. The archive keeps what arrived.

## 0.5 — Attachments, reactions and receipts: sending

Each of these is visible to other people, so each goes through the same gate as `send_message`:

- `SIGNAL_ALLOW_SEND=1` and `SIGNAL_SEND_TO`;
- the per-run cap;
- the client asks every time.

The tools:

- **`react`:** one emoji reaction to one message, or removing it. It counts toward the cap.
- **`mark_read`:** sends read receipts for chosen messages, and a read sync, so they show as read on the phone too. It only runs when the owner asks; reading in Claude never marks anything read.
- **Sending attachments:** `send_message` takes files from an outbox folder only (as in proton-mail-mcp). No other path, and no executables or key files.

## 0.6 — Group management (gated)

The owner decided in November 2026 that Claude may manage groups, behind its own gate. Reading group messages and sending to an existing group already come in 0.2–0.3.

- **Tools:**
  - `create_group`: a name and members from the contacts.
  - `rename_group`.
  - `add_group_member` and `remove_group_member`: one member per call.
  - `leave_group`.
- **The gate:**
  - every tool is refused unless `SIGNAL_ALLOW_GROUP_ADMIN=1`, which is separate from `SIGNAL_ALLOW_SEND`;
  - the client asks every time;
  - one change per call, never in bulk;
  - members only from the owner's contacts;
  - group changes count toward the per-run cap.
- **Never under any flag:** banning members, changing admin rights or group permissions, resetting or enabling invite links, and deleting or terminating a group.
- **Guardrails that change in this milestone, each deliberately and with a test:**
  - `updateGroup` and `quitGroup` join the signalcli allow-list, through a group-specific wrapper that refuses the never-fields above;
  - the `forbidigo` rule for `UpdateGroup` and `QuitGroup` is scoped to `internal/signalcli`;
  - `TestNoAccountTools` stops banning the group tool names listed here.

## Later (ideas, not commitments)

- Warn in `about` when signal-cli is older than 60 days.
- Read-only import of older history from Signal Desktop's database.
- Typing indicators, stories, polls: not planned.
