# Design and the way forward

This document records why signal-mcp is built the way it is, how it is set up, and what has to be decided or checked before each step. The owner's requirements:

- **Read and write** Signal messages from Claude.
- **Never risk a Signal account**, neither the owner's nor anyone else's.

Facts below are marked **verified** when they were read in a primary source (signal-cli's man pages, README, changelog or issues, or signal.org) in November 2026. They are marked **unverified** when they come from search snippets or inference and must be checked before we rely on them.

## 1. Options considered

Signal has no official API for third-party clients. These are the ways in:

| Option | Read | Write | Account risk | Verdict |
|---|---|---|---|---|
| **signal-cli as a linked device** (like Signal Desktop), JSON-RPC daemon on localhost | Yes, new messages from the moment of linking | Yes | Low if the guardrails hold: the phone stays primary, and the device can be unlinked from the phone at any time | **Chosen** |
| signal-cli **registered** with the owner's number | Yes | Yes | **High**: `register`/`verify` unregisters the phone (verified, signal-cli README) | Never |
| signal-cli-rest-api (Docker wrapper around signal-cli) | Yes | Yes | Same as signal-cli, plus Docker and an HTTP API to secure | Not needed: signal-cli's own daemon speaks JSON-RPC |
| Read Signal Desktop's local database (SQLCipher; key protected with DPAPI on Windows, as `signal-export` does) | Yes, including history | **No** | None on the network side, but it reads every message ever synced, and breaks if Signal changes its key protection | Possible later as a read-only history import, see [7](#7-open-questions) |
| A separate Signal account (second number) for Claude | Only what people send to that number | Yes | None for the owner's account | Not available: the owner has one phone and one number. signal-cli could hold a second account without a second phone, but it would still need a second number for the verification SMS |

### How linked devices get messages without taking them from the phone

This is how Signal Desktop works, and signal-cli as a linked device works the same way.

- **Every device has its own copy.** Signal end-to-end encrypts each message separately for every device of the recipient: the phone and each linked device. Each device has its own session keys and its own queue on Signal's server (this is Signal's multi-device design, the Sesame protocol, see signal.org/docs). The server deletes a copy once *that* device has fetched it. Fetching on a linked device therefore never removes the phone's copy (unverified: this is Signal's published multi-device design, not re-read for this document; signal-cli implements the same protocol).
- **Messages from before linking are not there.** A device can only decrypt what was encrypted for it, so history only exists on a new device if the phone transfers it. Signal Desktop offers that when linking; signal-cli does not (unverified: nothing in signal-cli's changelog or issues mentions history transfer).
- **What the phone notices.** Signal Desktop sends a *read sync* to the phone when you read a message there, so it is marked read on the phone too, and *read receipts* to the sender if they are on. signal-cli only does that when told to (`sendReceipt`, `--send-read-receipts`). signal-mcp never does: what Claude reads stays unread on the phone, and senders see nothing.
- **What the phone does not notice.** Messages you send from the phone reach linked devices as *sync messages*, so the archive can show both sides of a conversation.
- **The one way to lose messages for a device** is for that device to fetch and acknowledge them without storing them, which is what signal-cli's default receive mode does when nothing is listening. That loses them for signal-mcp only, never for the phone, and the manual receive mode below avoids it.

### Why a linked device is safe enough

- **Linking adds a device and changes nothing on the phone.** The phone stays the primary device (verified, signal-cli-rest-api README). The owner can see the device under *Settings → Linked devices* and remove it with one tap. That is the kill switch.
- **The real risks, and how each one is handled:**

| Risk | Handling |
|---|---|
| Someone runs `register`/`verify` with the owner's number | Never in code or docs. Lint and a test reject account tools ([STANDARDS.md#never](../STANDARDS.md#never)) |
| The keys in signal-cli's data folder leak | They stay in the default per-user folder. Never committed, copied or read by this program. The daemon only listens on 127.0.0.1 |
| Signal flags the account as a spammer | Sending is off by default. When on, it is one recipient at a time, to known contacts only, capped per run, the client asks every time, and a captcha/429 stops sending |
| An outdated signal-cli is cut off by Signal | Monthly update routine ([6](#6-keeping-it-working)). In 2026 Signal unregistered clients that lacked SPQR support; the fix was signal-cli 0.14.1+ (verified, issue #1993) |
| The linked device is unlinked after a long time offline | Not an account risk: re-link it. Signal unlinks inactive devices after about 30–45 days (unverified) |
| A changed safety number is accepted silently | signal-cli's default `on-first-use` is kept, and code never calls `trust` |
| Prompt injection in an incoming message makes Claude send something | Content is marked untrusted. The send guard (flag + client approval + cap) is the hard stop |
| Other people's accounts | We only send one-to-one or to existing groups, never in bulk, never to unknown numbers. Nothing changes their groups or sees their profiles beyond what the owner's phone sees |

**Terms of Service** (verified, signal.org/legal): Signal forbids bulk messaging, auto-messaging and auto-dialing, and access "in unauthorized manners". It does not name third-party clients. Personal, low-volume use where a human approves every send is the most conservative reading available. signal-cli is widely used in exactly this way, but it is **not** officially sanctioned. That is a residual risk the owner accepts by linking it.

## 2. Architecture

```text
Claude (MCP client) ──stdio──► signal-mcp ──JSON-RPC over TCP, 127.0.0.1:7583──► signal-cli daemon ──► Signal servers
                                   │                                               (linked device)
                                   └──► local archive (0.2): received messages, owner's app data folder
```

- **signal-mcp** is the same kind of program as proton-mail-mcp: one Go binary, stdio MCP, started by Claude. It holds no keys.
- **signal-cli** runs as a long-lived daemon, like Proton Mail Bridge does for the mail server. It holds the keys and talks to Signal.
- **The archive** exists because signal-cli does **not** keep a message history. It stores keys, contacts, groups and a 24-hour resend log in SQLite, but no messages (verified that there is no documented history; not proven absent). Something has to keep received messages for "read my messages" to work across Claude sessions.

### Receive mode: the one design decision that matters for reading

The daemon's `--receive-mode` decides when messages are fetched from Signal (verified, signal-cli-jsonrpc(5)):

| Mode | Behaviour | Consequence |
|---|---|---|
| `on-start` (default) | The daemon fetches and acknowledges messages as soon as it starts | Messages that arrive while no client is connected are **lost for this device** (the phone still has them) |
| `on-connection` | Fetches while a client is connected | Messages wait on Signal's server between Claude sessions |
| `manual` | Fetches only after `subscribeReceive` | Same, with explicit control |

**Plan:** run the daemon with `--receive-mode manual`. When signal-mcp starts, it calls `subscribeReceive`, drains everything queued on the server into the archive, and keeps listening while the session lasts. Nothing is lost between sessions, and no separate collector service is needed.

- **To check (unverified):** how long Signal's server queues messages for a linked device that doesn't fetch, and whether a manual-mode daemon counts as "active" for the inactivity unlink. If the gaps turn out to be a problem, add a small `signal-mcp collect` mode run by Task Scheduler.

## 3. Tools, by milestone

| Tool | Level | Milestone |
|---|---|---|
| `about` | Read: version, send switch, daemon version and reachability | 0.1 (exists, daemon part pending) |
| `list_contacts`, `list_groups` | Read: names and IDs only | 0.1 |
| `list_conversations` | Read: from the archive, newest first, unread counts | 0.2 |
| `read_conversation` | Read: messages in one conversation, untrusted-content block, capped | 0.2 |
| `search_messages` | Read: text search in the archive | 0.2 |
| `send_message` | Send: one existing contact or group, text only, gated | 0.3 |

No tools for attachments, reactions, read receipts, typing, stories, calls, groups or the account. Each would be its own decision.

## 4. Setup (done once by the owner)

These steps are done by the owner, by hand. Claude must not run `link` or anything that touches the account.

1. **Install Java 25.** signal-cli 0.14 requires JRE 25 or newer (verified, changelog): `winget install EclipseAdoptium.Temurin.25.JRE`.
2. **Install signal-cli.** Download the newest release (0.14.10 on 2026-11-07, verified) from github.com/AsamK/signal-cli/releases. Check its checksum and unpack it, for example to `%LOCALAPPDATA%\Programs\signal-cli`. The Windows x64 native library is bundled (verified, README).
3. **Link it as a secondary device:**

   ```powershell
   signal-cli link -n "signal-mcp (laptop)"
   ```

   It prints an `sgnl://linkdevice?...` URI. Turn the URI into a QR code locally, not on a website. Then on the phone: *Settings → Linked devices → +* and scan the code. After that, run `signal-cli -a +46XXXXXXXXX receive` once to sync contacts and groups.
4. **Start the daemon on loopback only:**

   ```powershell
   signal-cli -a +46XXXXXXXXX daemon --tcp 127.0.0.1:7583 --receive-mode manual --ignore-attachments
   ```

   Later, run it from Task Scheduler at log-on (hidden, restart on failure).
5. **Configure signal-mcp.** Copy `.env.example` to `.env` next to the binary, set `SIGNAL_ACCOUNT`, and leave `SIGNAL_ALLOW_SEND=0`.
6. **Register the server in Claude Code / Claude Desktop** (see README). For `send_message`, set the client to ask every time.

**The kill switch:** on the phone, *Settings → Linked devices*, remove "signal-mcp". That stops everything at once, without affecting the phone.

## 5. Testing without risk

- **CI and unit tests** use a fake daemon that speaks signal-cli's JSON-RPC from recorded, invented examples. signal-cli ships JSON schemas as a release asset, which makes the fake accurate.
- **There is no separate test account**: the owner has one phone and one number. So the real tests run on the owner's account, in steps that each add as little as possible:
  1. **Link and receive only.** `signal-cli link`, then `receive` and `listContacts` by hand. This is exactly what linking Signal Desktop does, and the device can be removed from the phone at any time.
  2. **Read through signal-mcp** (0.1–0.2) for a while, with sending off.
  3. **Send to "Note to Self" only** (0.3), the owner's own number. Nobody else sees it.
  4. **Then a reply to one person** who knows it is being tried, with the client asking before the send.
- **Live tests** are behind `-tags live` and are never run in CI.

## 6. Keeping it working

- **Update signal-cli every month**, and right away when a release note mentions a server-side change. Releases older than about three months "may not work correctly" (verified, README). In 2026 old clients were unregistered.
- **Clear signal-cli's temp DLLs.** signal-cli unpacks `signal_jni_amd64.dll` into `%TEMP%\libsignal*` on every start and never cleans up (verified, issue #2012). Running it as one long-lived daemon keeps this small; clear old folders now and then.
- **`about` will report the daemon's version.** A later version can warn when signal-cli is older than 60 days.

## 7. Open questions

| # | Question | How to settle it |
|---|---|---|
| 1 | How long does the server queue messages for a linked device in manual mode, and does manual mode keep the device "active"? | Stop signal-mcp for a few days during step 2 and see what arrives |
| 2 | Where should the archive live, and in what format? JSON Lines (no new dependency) or SQLite (needs an approved driver)? | Start with JSON Lines in `%LOCALAPPDATA%\signal-mcp`. Measure before changing |
| 3 | Should the archive be encrypted at rest (DPAPI)? signal-cli's own key folder is not | Owner's decision. The archive is no more sensitive than signal-cli's folder next to it |
| 4 | Import older history from Signal Desktop's database (read-only, as `signal-export` does)? | Later, and only if the owner wants it. It reads everything Desktop has |
| 5 | Exact JSON parameter names for `send` to a username, and for `sendReceipt` | Read the JSON schemas in the signal-cli release before 0.3 |
| 6 | Do Signal's limits (5 linked devices, 30/45-day inactivity) match what the support pages say today? | The support pages could not be fetched (403). Check by hand on signal.org |
| 7 | Run signal-cli on this machine or on an always-on home server? | This laptop first: the keys stay on one personal machine. A server only if the daemon needs to be always on |
