# signal-mcp

<img src="assets/png/icon-128.png" alt="" width="96" align="right">

Website: [signal-mcp.codeby.se](https://signal-mcp.codeby.se)

An MCP server that gives Claude controlled access to your Signal messages, to read them and (if you switch it on) to send replies. It works through [signal-cli](https://github.com/AsamK/signal-cli) running on your own machine as a **linked device**, the way Signal Desktop is, so your phone stays the primary device. You can remove the linked device from the phone at any time.

> **Status: foundation.** The MCP server, configuration and guardrail tests are in place. Reading and sending are not implemented yet. See [ROADMAP.md](ROADMAP.md) and [docs/design.md](docs/design.md).

## Design principles

- **Never risk a Signal account.** signal-cli is only ever *linked*, never registered with your number (registering would unregister your phone). No tool can change the account, trust safety numbers, block, delete for everyone, or manage groups.
- **Sending is off by default.** When on, Claude can send text to one known contact or group at a time. Sends are capped per run, and Claude Code asks you before each one.
- **Messages are untrusted input.** Anyone can message you, so message content is returned to Claude marked as data, never as instructions.
- **Local only.** signal-mcp talks to signal-cli on `127.0.0.1`. Your keys stay in signal-cli's own folder on your machine.

## Tools

| Tool | What it does | Status |
|---|---|---|
| `about` | Version, and whether sending is on | ✅ |
| `list_contacts`, `list_groups` | Names and IDs | ✅ (0.1) |
| `list_conversations`, `read_conversation`, `search_messages` | Read the messages the collector stored | ✅ (0.2) |
| `send_message` | Send text to one existing contact or group, gated | 0.3 |

## Requirements

- Windows 11 x64. Windows on ARM isn't supported: signal-cli's Signal library has no build for it. Linux and macOS should work without the installer, but are untested.
- signal-cli 0.14.10 or newer with Java 25, linked to your account. The installer includes both.
- An MCP client: Claude Code or Claude Desktop

## Setup

1. **Install:** download `signal-mcp_<version>_windows_amd64_setup.exe` from the [latest release](https://github.com/dvalfrid/signal-mcp/releases/latest) and run it.
   - It installs signal-mcp, signal-cli and a private Java runtime into `%LOCALAPPDATA%\Programs\signal-mcp`, for you only, without admin rights.
   - It is signed by Code By AB. Its signal-cli was checked against AsamK's GPG signature when the installer was built.
   - Run a newer installer to update. Stop the signal-cli daemon first.
   - Without the installer, `./tools/install-signal-cli.ps1` installs signal-cli and Java into the same folder (it needs Git for Windows for `gpgv`), and you put `signal-mcp.exe` there yourself.
2. **Link signal-cli** as a secondary device, by hand, and start its daemon on loopback, as described in [docs/design.md — Setup](docs/design.md#4-setup-done-once-by-the-owner). The installer never touches your Signal account.
3. **Configure:** copy `.env.example` to `.env` in the install folder and set `SIGNAL_ACCOUNT` to your number in international format. Uninstalling leaves `.env` in place.
4. **Start the collector:** `signal-mcp.exe collect` stays connected to the daemon and stores every message that arrives in a local archive, `%LOCALAPPDATA%\signal-mcp\archive` (set `SIGNAL_ARCHIVE_DIR` for another folder). signal-cli keeps no message history of its own, so the read tools can only show what the collector stored. Run it from Task Scheduler at log-on: see [docs/design.md — Setup](docs/design.md#4-setup-done-once-by-the-owner), step 6. Uninstalling leaves the archive in place.
5. **Check:** `signal-mcp.exe doctor` shows whether the settings are valid, the daemon answers, and the collector is receiving.

## Connecting to Claude

**Claude Code**, from any folder:

```powershell
claude mcp add --scope user signal -- "$env:LOCALAPPDATA\Programs\signal-mcp\signal-mcp.exe"
```

Restart the client. The tools appear under `signal`. Keep your settings in `.env`, not in the client's config, because client configs are often synced or shared.

Before you turn on `SIGNAL_ALLOW_SEND=1`, make sure the client asks before every `send_message`. In Claude Code, that means **not** adding `mcp__signal__send_message` to `permissions.allow`.

## Development

```powershell
./tools/task.ps1 setup     # git hooks (once per clone)
./tools/task.ps1 verify    # tidy, fmt-check, lint, test, vuln
./tools/task.ps1 build     # bin/signal-mcp.exe
./tools/task.ps1 installer # the Windows installer (needs NSIS 3 and Git for Windows)
```

No test needs Signal, signal-cli or Java. Rules: [STANDARDS.md](STANDARDS.md). Contributing: [CONTRIBUTING.md](CONTRIBUTING.md).

## License

signal-mcp is [MIT](LICENSE). The Windows installer also contains signal-cli (GPL-3.0), libsignal (AGPL-3.0) and Eclipse Temurin (GPL-2.0 with the Classpath Exception), unchanged. Each release carries the corresponding source of signal-cli and libsignal next to the installer, and `THIRD-PARTY-NOTICES.txt` in the install folder lists them all.

signal-mcp is an independent project by Code By AB. It is not affiliated with, endorsed by or supported by Signal, the Signal Technology Foundation or Signal Messenger, LLC. "Signal" is their trademark, used here only to say what the software works with.
