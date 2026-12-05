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
| **presage** (Rust Signal client library) with a daemon of our own | Yes | Yes | Higher today: open session bugs that reach contacts, no releases, untested on Windows | Not now; see [9](#9-engine-signal-cli-or-presage) for what would change that |
| A Signal client of our own (Go or Rust, on libsignal) | Yes | Yes | Highest: we would own every protocol bug and every server change | Never: a bug would reach the owner's contacts |

### How linked devices get messages without taking them from the phone

This is how Signal Desktop works, and signal-cli as a linked device works the same way.

- **Every device has its own copy.** Signal end-to-end encrypts each message separately for every device of the recipient: the phone and each linked device. Each device has its own session keys and its own queue on Signal's server (this is Signal's multi-device design, the Sesame protocol, see signal.org/docs). The server deletes a copy once *that* device has fetched it. Fetching on a linked device therefore never removes the phone's copy (unverified: this is Signal's published multi-device design, not re-read for this document; signal-cli implements the same protocol).
- **Messages from before linking are not there.** A device can only decrypt what was encrypted for it, so history only exists on a new device if the phone transfers it. Signal Desktop offers that when linking; signal-cli does not (unverified: nothing in signal-cli's changelog or issues mentions history transfer).
- **What the phone notices.** Signal Desktop sends a *read sync* to the phone when you read a message there, so it is marked read on the phone too, and *read receipts* to the sender if they are on. signal-cli only does that when told to (`sendReceipt`, `--send-read-receipts`). signal-mcp never does: what Claude reads stays unread on the phone, and senders see nothing.
- **What the phone does not notice.** Messages you send from the phone reach linked devices as *sync messages*, so the archive can show both sides of a conversation.
- **The one way to lose messages for a device** is for that device to fetch and acknowledge them without storing them, which is what signal-cli's default receive mode does when nothing is listening. That loses them for signal-mcp only, never for the phone, and the always-on collector below avoids it.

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
Claude ──stdio──► signal-mcp (MCP server) ──reads──► local archive (JSON Lines, owner's app data folder)
                        │                                   ▲
                        │                                   │ appends raw lines, flushed before parsing
                        │                      signal-mcp collect (always on, Task Scheduler)
                        │                                   │
                        └──JSON-RPC over TCP, 127.0.0.1:7583──► signal-cli daemon ──► Signal servers
                                                                 (linked device)
```

- **signal-mcp** is the same kind of program as proton-mail-mcp: one Go binary, stdio MCP, started by Claude. It holds no keys. It reads messages from the archive. It asks the daemon only for contacts and groups, and (in 0.3) to send.
- **signal-mcp collect** is the same binary in a second mode. It runs all the time and does one thing: it receives from the daemon and appends each notification, **unparsed**, to the archive. Each line is flushed to disk before anything else happens. Parsing happens later, when a tool reads. A parsing bug can then never lose a message: the raw line is still there, and a fixed parser reads it again.
- **signal-cli** runs as a long-lived daemon, like Proton Mail Bridge does for the mail server. It holds the keys and talks to Signal.
- **The archive** exists because signal-cli does **not** keep a message history. It stores keys, contacts, groups and a 24-hour resend log in SQLite, but no messages. That no history exists is verified only as "nothing documents one"; it is not proven absent.

### Receive mode: the one design decision that matters for reading

The daemon's `--receive-mode` decides when messages are fetched from Signal (verified, signal-cli-jsonrpc(5)):

| Mode | Behaviour | Consequence |
|---|---|---|
| `on-start` (default) | The daemon fetches and acknowledges messages as soon as it starts | Messages that arrive while no client is connected are **lost for this device** (the phone still has them) |
| `on-connection` | Fetches while a client is connected | Messages wait on Signal's server while nothing is connected |
| `manual` | Fetches only after `subscribeReceive` | Same, with explicit control. Another project reports that this mode broke receiving (daanrongen/signal-mcp issues #2 and #11; unverified for 0.14.10) |

**Plan:**

- Run the daemon with `--receive-mode manual`.
- `signal-mcp collect` stays connected all the time and is the **only** connection that calls `subscribeReceive`.
- The MCP server opens a short connection per call and never subscribes.
- While the collector runs, messages are captured as they arrive. If it stops, they wait on Signal's server instead of being lost.

**Why manual and not `on-connection`:** this is based on signal-cli's source (`SignalJsonRpcDispatcherHandler.handleConnection`, master, November 2026). Every new TCP connection is subscribed to receiving unless the mode is `manual`, and each subscribed connection gets the notifications itself.

- In any other mode, every short call from the MCP server is a subscribed connection.
- If such a call happens while the collector is down, signal-cli can fetch and acknowledge messages for that connection, which then closes without storing them. Those messages are lost for this device.
- In `manual` mode, only the collector receives.
- Status: **hypotes**, from reading the code, not from running it. It is the first thing to confirm in [testing step 1](#5-testing-without-risk). daanrongen's reports that manual mode "broke receiving" concern clients that never called `subscribeReceive`.

**Earlier plan, dropped:** receive only while a Claude session runs. This was dropped after looking at other Signal MCP servers ([8](#8-lessons-from-other-signal-mcp-servers)). The ones that work keep an always-on receiver that writes to a persistent store. The ones that receive on demand lose messages or conflict with the daemon.

- **To check (unverified):** how long Signal's server queues messages for a device that isn't fetching.

## 3. Tools, by milestone

| Tool | Level | Milestone |
|---|---|---|
| `about` | Read: version, send switch, daemon version and reachability | 0.1 (exists, daemon part pending) |
| `list_contacts`, `list_groups` | Read: names and IDs only | 0.1 |
| (`signal-mcp collect`, `signal-mcp doctor`) | Not tools: the always-on receiver, and a setup check | 0.2 (built) |
| `list_conversations` | Read: from the archive, newest first, unread counts | 0.2 (built) |
| `read_conversation` | Read: messages in one conversation, untrusted-content block, capped | 0.2 (built) |
| `search_messages` | Read: text search in the archive | 0.2 (built) |
| `send_message` | Send: one existing contact or group, text only, gated | 0.3 |

Attachments, reactions and read receipts come later. The owner wants them, so they are planned in [ROADMAP.md](../ROADMAP.md) 0.4–0.5: reading first, then sending behind the same gate as messages. Group management (0.6) is gated separately: the owner said yes in November 2026, but bans, admin rights and invite links stay forbidden. No tools for typing, stories, calls or the account.

## 4. Setup (done once by the owner)

These steps are done by the owner, by hand. Claude must not run `link` or anything that touches the account.

1. **Install signal-mcp, signal-cli and its own Java:** run the signed installer from the latest release ([10](#10-packaging-one-signed-installer)). It puts the same files in the same folder as the script below, already verified when the installer was built. Without the installer, use `./tools/install-signal-cli.ps1`:
   - The script installs into `%LOCALAPPDATA%\Programs\signal-mcp`, needs no admin rights, and puts nothing on PATH.
   - It downloads the newest signal-cli and verifies its GPG signature against AsamK's pinned key `FA10 826A 7490 7F9E C6BB B7FC 2BA2 CD21 B5B0 9570`. The release signature and the key on github.com/AsamK.gpg were checked against each other on 2026-12-02 (verified).
   - It downloads a Temurin 25 JRE and checks its SHA-256 from Adoptium's API. signal-cli 0.14 requires Java 25 or newer (verified, changelog).
   - It writes `signal-cli.cmd`, which starts Java directly with an @argfile. signal-cli's own `.bat` can pass cmd's line-length limit (verified on a long path, 2026-12-02).
   - It needs `gpg`/`gpgv`, which come with Git for Windows. The signed installer ([10](#10-packaging-one-signed-installer)) removes that need.
2. *(Step merged into 1.)*
3. **Link it as a secondary device:**

   ```powershell
   & "$env:LOCALAPPDATA\Programs\signal-mcp\signal-cli.cmd" link -n "signal-mcp (laptop)"
   ```

   It prints an `sgnl://linkdevice?...` URI. Turn the URI into a QR code locally, not on a website. Then on the phone: *Settings → Linked devices → +* and scan the code. After that, run `signal-cli -a +46XXXXXXXXX receive` once to sync contacts and groups.
4. **Start the daemon on loopback only:**

   ```powershell
   signal-cli -a +46XXXXXXXXX daemon --tcp 127.0.0.1:7583 --receive-mode manual --ignore-attachments
   ```

   Later, run it from Task Scheduler at log-on (hidden, restart on failure).
5. **Configure signal-mcp.** Copy `.env.example` to `.env` next to the binary, set `SIGNAL_ACCOUNT`, and leave `SIGNAL_ALLOW_SEND=0`.
6. **Start the collector** (0.2). `signal-mcp.exe collect` is the only connection that receives. It stores each message in `%LOCALAPPDATA%\signal-mcp\archive` (or `SIGNAL_ARCHIVE_DIR`) before it reads the next one. If the daemon goes away it retries every minute at most, forever. If it cannot store a message it stops, so that the message waits on Signal's server instead of being lost. Run it from Task Scheduler at log-on, after the daemon:

   ```powershell
   $dir = "$env:LOCALAPPDATA\Programs\signal-mcp"
   $action = New-ScheduledTaskAction -Execute "$dir\signal-mcp.exe" -Argument collect -WorkingDirectory $dir
   $trigger = New-ScheduledTaskTrigger -AtLogOn -User $env:USERNAME
   $trigger.Delay = 'PT1M'
   $settings = New-ScheduledTaskSettingsSet -StartWhenAvailable -ExecutionTimeLimit ([TimeSpan]::Zero) -RestartCount 999 -RestartInterval (New-TimeSpan -Minutes 1)
   Register-ScheduledTask -TaskName 'signal-mcp collector' -Action $action -Trigger $trigger -Settings $settings
   ```

   - It runs in a console window of its own. Starting it hidden comes with the installer's autostart ([10](#10-packaging-one-signed-installer)).
   - Whether Task Scheduler restarts it after an exit with an error is a hypotes. Check it with `doctor`.
   - `signal-mcp.exe doctor` checks the settings, the daemon and its version, when a message was last stored, and whether the collector is receiving. The collector writes its state to `collector.json` in the archive folder every five minutes. Neither prints a message or the account number.
7. **Register the server in Claude Code / Claude Desktop** (see README). For `send_message`, set the client to ask every time.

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

- **Update signal-cli every month**, by running `./tools/install-signal-cli.ps1` again. Also update right away when a release note mentions a server-side change. Releases older than about three months "may not work correctly" (verified, README), and in 2026 old clients were unregistered. The previous version stays as `signal-cli.old` and `jre.old` until the next update.
- **signal-cli's temp DLLs.** signal-cli unpacks `signal_jni_amd64.dll` into a new `libsignal*` folder on every start and never cleans up (verified, issue #2012). The launcher points Java's temp folder at the install folder's `tmp\` and clears copies that are not in use on each start. That the native library actually lands there has not been seen yet: `--version` does not load it.
- **`about` will report the daemon's version.** A later version can warn when signal-cli is older than 60 days.

## 7. Open questions

| # | Question | How to settle it |
|---|---|---|
| 1 | Does a connection that never calls `subscribeReceive` in manual mode really receive nothing, and how long does the server queue messages for a device that isn't fetching? | Connect with a plain TCP client during step 1 and watch for notifications; stop the collector for a day during step 2 and see what arrives |
| 2 | Where should the archive live, and in what format? JSON Lines (no new dependency) or SQLite (needs an approved driver)? | Start with JSON Lines in `%LOCALAPPDATA%\signal-mcp`. Measure before changing |
| 3 | Should the archive be encrypted at rest (DPAPI)? signal-cli's own key folder is not | Owner's decision. The archive is no more sensitive than signal-cli's folder next to it |
| 4 | Import older history from Signal Desktop's database (read-only, as `signal-export` does)? | Later, and only if the owner wants it. It reads everything Desktop has |
| 5 | Exact JSON parameter names for `send` to a username, and for `sendReceipt` | Read the JSON schemas in the signal-cli release before 0.3 |
| 6 | Do Signal's limits (5 linked devices, 30/45-day inactivity) match what the support pages say today? | The support pages could not be fetched (403). Check by hand on signal.org |
| 7 | Run signal-cli on this machine or on an always-on home server? | This laptop first: the keys stay on one personal machine. While the laptop is off, messages wait on Signal's server. A server only if those gaps become a problem |
| 8 | Build signal-mcp, or use an existing server? | Settled for now: build it. See [8](#8-lessons-from-other-signal-mcp-servers) |
| 9 | Does the phone send a read sync for every message read, or only the newest per conversation? `unread` counts messages after the newest one read on another device or answered (hypotes) | Read a few messages on the phone while the collector runs, then compare `list_conversations` |

## 8. Lessons from other Signal MCP servers

About 20 open-source Signal MCP servers were surveyed in November 2026. The facts below come from their READMEs, code and issues, as reported by that survey. They have not each been re-checked.

### What they look like

- **Almost all use signal-cli,** in one of three ways:
  - a subprocess per call, which starts a JVM every time (older projects);
  - the JSON-RPC daemon (newer ones);
  - signal-cli-rest-api in Docker.
- **The newer ones link as a secondary device.** The oldest, rymurr/signal-mcp, tells users to register as primary.
- **A separate family reads Signal Desktop's database,** read-only. Examples: stefanstranger, NathanDai5287 (with Windows DPAPI) and colinmcglynn. None of them can send, and changes to Desktop's schema or key format break them (googlarz/signal-mcp issue #8: `Unknown encryptedKey format`).
- **The most complete is googlarz/signal-mcp** (Python, active). It has:
  - 80+ tools, covering nearly everything signal-cli can do;
  - a SQLite store with full-text search;
  - an optional background receiver;
  - import of Signal Desktop history;
  - a read-only mode.

### What goes wrong

| Failure | Seen in | What signal-mcp does |
|---|---|---|
| Messages are acknowledged on the server, then a parse error or crash loses them | daanrongen/signal-mcp #24 (every message lost after signal-cli 0.14 changed its JSON); rymurr keeps one message per batch | The collector stores each raw line before parsing. Parsing has a fuzz test |
| `receive` conflicts with the daemon's own receiving | joshuawowk; hypernormal, which went send-only because of it | Never call `receive` against the daemon. Only the collector listens |
| Messages lost on restart (in-memory buffer) or delivered twice | joestump; jeremyschlatter/signal-mcpl #4 | The archive is on disk. Messages are deduplicated on (sender, timestamp) |
| A long send times out and is reported as failed, although it was delivered | jeremyschlatter/signal-mcpl #5 | A send timeout is reported as **unknown**, never retried automatically |
| signal-cli updates break things or get accounts unregistered | 0.14 JSON changes; SPQR unregistration in 2026 (signal-cli #1993, #1997) | The fake daemon is built from the release's JSON schemas. `about` reports the daemon's version. signal-cli is updated monthly |
| Register and link tools exposed to the AI | BarbellDwarf/signal-api-mcp #7, which added a way to switch them off | These tools never exist here (lint and test) |
| Exposed to the internet (nginx, OIDC) | retog, mbay-ODW | Loopback only |

**No account bans were found** for anyone using these servers. The real account risks come from Signal itself:

- rate limits and captchas on registration and sending (signal-cli #965, #1202, #1631; signal-cli-rest-api #905);
- registering a PIN-protected number (signal-cli #1417);
- outdated clients being unregistered.

Linking avoids the registration risks, which is probably why all the newer projects link.

### Ideas borrowed

- **An always-on receiver writing to a persistent store** (googlarz, mbay-ODW). This is the collector above.
- **A recipient allowlist for sending** (joestump). `SIGNAL_SEND_TO` is a list of contact or group names. Sending to anyone not on it is refused, even with `SIGNAL_ALLOW_SEND=1` (0.3).
- **Trusted senders, against prompt injection** (joestump). Messages from numbers that are not in the owner's contacts are marked as such in tool output, on top of the untrusted-content block.
- **A `doctor` check** (googlarz). `signal-mcp doctor` checks the daemon, its version and age, the collector's last write and the archive, without touching the account.

**Not borrowed:**

- out-of-band approval GUIs (jiridudekusy; it needs a 900 s tool timeout);
- time-limited grants for unattended sending (craft-agent);
- file sending;
- everything in googlarz's tool list that changes devices, groups or the profile.

### Why build it instead of using googlarz/signal-mcp

googlarz/signal-mcp is the closest to what the owner wants, and it is actively maintained. But it works against this project's first rule:

- **What it exposes:** almost every signal-cli capability, including devices, groups, profile and webhooks, behind a read-only switch.
- **What this project exposes:** six tools, and account-level calls are impossible.
- **Language:** it is written in Python, outside the owner's Go tooling.

**googlarz/signal-mcp is the reference to compare against.** If signal-mcp stalls, the fallback is to run googlarz in read-only mode.

### What none of them do well, and this project aims to

- **Capture every message at least once,** by storing it before parsing.
- **Work on Windows first.** None of them verifies signal-cli on Windows; only the Desktop-database readers support Windows.
- **Stop on rate limits and captchas** instead of retrying.
- **Track the signal-cli version** against Signal's server changes.
- **Combine all the send guards in one server:** send approval, a recipient allowlist, a send cap, and untrusted-content marking.

## 9. Engine: signal-cli or presage

signal-cli needs Java, and Signal itself is not one language: the Android app and the server are Java/Kotlin, Desktop is TypeScript, iOS is Swift, and libsignal (the cryptography) is Rust with bindings. signal-cli is Java because it began in 2015 by reusing the Android app's Java service library. So the owner asked whether a non-Java engine would be better. This section records the answer, checked against the projects' repositories, releases, issues and the crates.io API on 2026-12-02.

### The candidates

- **signal-cli** (github.com/AsamK/signal-cli): Java, GPL-3.0. Not made by Signal; built on Signal's libsignal. A GraalVM native build exists, but only for Linux and marked experimental.
- **presage** (github.com/whisperfish/presage): a Rust library on libsignal, AGPL-3.0, used by the Flare and Whisperfish clients. Its `presage-cli` calls itself "a basic signal CLI to try things out" and the README calls it a demo CLI.
- **Not considered further:** signald (Java, discontinued), signalmeow from mautrix-signal (Go, but needs cgo and libsignal built in Rust, and is a library inside a Matrix bridge), and writing a client ourselves ([1](#1-options-considered)).

### Comparison

| | presage | signal-cli |
|---|---|---|
| Daemon a Go program can talk to | **None.** No daemon, socket or RPC mode; we would write it in Rust | JSON-RPC over a socket. Since 0.14.0 `daemon` needs an explicit channel such as `--tcp` or `--socket` |
| Releases | No binaries. Last tag 0.7.0 (2025-05-14); main is 0.8.0-dev, used as a git dependency pinned to a commit. Not on crates.io | About one a month in 2026 (0.13.23 in January to 0.14.10 on 2026-11-07), with binaries |
| Windows | CI runs on Ubuntu only. A Windows build is untested and likely needs cmake, nasm and clang (unverified) | Native library bundled for Windows. Minor issues: temp DLLs (#2012), emoji and Cyrillic in the console (#1627, #1770) |
| 2026 SPQR change | Fixed in git on 2026-03-08 (presage #386), two days after Signal began enforcing it; users had to move to the new commit | Fixed in 0.14.1 on 2026-03-08; older versions were unregistered (signal-cli #1993, #1997) |
| Groups, reactions, receipts | Delivery receipts sent since 2026-11-26. Group creation and changes are unmerged PRs (#448, #313, #493); storing reactions is open (#123) | Complete |
| Open bugs that reach **other people** | Concurrent encrypt/decrypt overwrites sessions, so messages are dropped or decrypted twice (#524). A peer's decryption-error report doesn't reset the session, so the peer stays stuck (#399). First messages to the phone-number identity fail (#394). Messages can be lost between decryption and storage (PRs #476, #499) | None of this kind found among open issues |
| Safety numbers | Trusts new identities by default (#206); reporting only real changes is an unmerged PR (#449) | `on-first-use` by default; changed keys must be verified |
| Encryption at rest | SQLCipher, built in | Plain files (unverified) |
| Maintainers | About 2–3 active (gferon, Schmiddiii, boxdot), about 40 commits from mid-October to late November 2026 | Essentially one: AsamK wrote 68 of about 90 commits since June 2026 |

### Decision

**signal-cli, for now.** The deciding row is the one about bugs that reach other people. presage's open session bugs are the kind that make the owner's contacts see "couldn't decrypt" or safety-number warnings, which is exactly "risking someone's account" in this project's terms. On top of that, presage would mean writing and maintaining a Rust daemon, building on Windows without CI, and tracking git commits instead of releases.

What presage does better, and we lose by choosing signal-cli:

- Encryption at rest. signal-cli's data folder must be protected by the Windows account alone ([STANDARDS.md](../STANDARDS.md#keys-and-personal-data)).
- More than one maintainer. signal-cli's single maintainer is its biggest risk: if updates stop, Signal's server changes will break it within months. `about` and `doctor` warning about an old signal-cli are the early signal ([ROADMAP.md](../ROADMAP.md)).

### What would make us switch

Re-check presage when any of these happens, and switch when most of them have:

1. Tagged releases with changelogs, ideally on crates.io.
2. Windows in CI.
3. #524, #399 and #476/#499 fixed.
4. Group management (#448) and reactions merged.
5. A maintained daemon or RPC front end, so we don't own one.
6. A record of following Signal's server changes as fast as signal-cli.

Or: signal-cli goes three months without a release while Signal changes something.

Switching is cheap on our side: signal-mcp only talks to `internal/signalcli` over a small JSON-RPC surface (the allow-list), so another engine means one new client package behind the same tools.

## 10. Packaging: one signed installer

The owner's goal is one signed file that installs everything, with nothing to install by hand beforehand: no Java, no Git, no signal-cli. Built: `installer/signal-mcp.nsi`, an NSIS installer for Windows x64, the same tool as proton-mail-mcp's installer.

### What goes in it

| Part | Source | Checked at build time by |
|---|---|---|
| `signal-mcp.exe` | This repository, built and signed in the release workflow | The build and its Authenticode check |
| signal-cli | AsamK's GitHub release, version pinned in `tools/installer-inputs.json` | GPG signature against AsamK's pinned fingerprint (`install-signal-cli.ps1 -Stage`) |
| Java runtime | Temurin 25 JRE, URL and SHA-256 pinned in `tools/installer-inputs.json` | SHA-256 |
| `signal-cli.cmd` and `signal-cli.args` | Written as the install script writes them. The args come from a template whose `@@HOME@@` the installer fills in, one jar per line, because NSIS reads 1024 characters a line | `signal-cli --version` from the filled-in template, when staging, and again in the CI smoke test |
| Licences and source links | `THIRD-PARTY-NOTICES.txt` with signal-cli (GPL-3.0), libsignal (AGPL-3.0) and Temurin (GPL-2.0 with Classpath Exception), plus `installer/licenses/` | Review, and a check that the pinned libsignal version is the one inside signal-cli |

Verification moves from the user's machine to the build: the user needs no gpg, and every input is pinned in the repository, so each installer can be rebuilt and checked.

### How it behaves

- **Per user.** It needs no admin rights and installs into `%LOCALAPPDATA%\Programs\signal-mcp`, the folder the install script uses, with an uninstall entry in HKCU.
- **x64 only.** libsignal 0.106.1 inside signal-cli 0.14.10 ships `signal_jni_amd64.dll` and no Windows ARM64 library (verified with `unzip -l`, 2026-12-02). The installer refuses other hosts.
- **Updates.** Running a newer installer replaces signal-cli and Java whole. It stops with "Retry" if signal-cli is running (silently: it fails with exit 2 and changes nothing). `signal-mcp.exe` is renamed aside if Claude runs it.
- **No account access.** It never runs `link` or anything else that touches the account, and offers no shortcut to it. The finish page links to [section 4](#4-setup-done-once-by-the-owner).
- **Uninstalling** removes what it installed. signal-cli's account data (`%USERPROFILE%\.local\share\signal-cli`) and an owner-written `.env` stay. The finish page names the kill switch on the phone.

### Signing

The installer is signed in the release workflow's `sign-windows` job, together with the exes, with Code By AB's Azure Artifact Signing. The job runs in the `release-signing` environment, which waits for the owner's approval and logs in by OIDC with no client secret. So a release is still approved once. The job then smoke-tests the signed installer: a silent install into a folder with spaces, `--version` for both programs, and a silent uninstall that must leave nothing behind. The release also has GitHub artifact attestations, which anyone can check with `gh attestation verify`.

### Still to do

- **Keeping it current.** signal-cli must be updated monthly. A scheduled workflow should check AsamK's releases weekly and open a PR that bumps the pin and verifies the signature. Merging it then produces a new installer through release-please. Until that exists, the pin is bumped by hand.
- **A smaller Java.** The full JRE is shipped. It could be trimmed with `jlink` to the modules signal-cli needs (found with `jdeps`).
- **Size.** signal-cli's release carries libsignal for every platform, and the installer is about 165 MB. Shipping signal-cli unchanged keeps its signature meaningful, so this stays as it is for now.
- **After linking.** Daemon autostart in Task Scheduler, writing `.env` and registering in Claude are still done by hand (section 4).

### Before publishing

- **"Signal" is a trademark.** Check Signal's trademark guidelines before the installer is published under the name signal-mcp.
- **GPL and AGPL obligations.** Distributing signal-cli (GPL-3.0), libsignal (AGPL-3.0) and Temurin (GPL-2.0 with the Classpath Exception) makes this project a distributor. How the source is offered (not legal advice):
  - **signal-cli and libsignal:** the release workflow attaches their source at the pinned tags to every release, next to the installer: the same place, as GPLv3 section 6(d) asks. A link upstream alone would leave us dependent on the tag staying there.
  - **Temurin:** the JDK source is too large to attach to every release, so THIRD-PARTY-NOTICES gives a written offer (GPLv2 section 3(b)), valid three years, asked for through a GitHub issue.
  - **signal-mcp stays MIT:** it talks to signal-cli as a separate process over JSON-RPC, which is mere aggregation in the FSF's reading. AGPL's network clause applies only to a modified version offered as a service; nothing is modified.
