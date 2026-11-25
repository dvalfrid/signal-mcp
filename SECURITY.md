# Security Policy

## Supported Versions

Only the latest release receives security fixes.

| Version | Supported |
|---|---|
| Latest release | ✅ |
| Older versions | ❌ |

## Reporting a Vulnerability

**Please do not report security vulnerabilities through public GitHub issues.**

Use [GitHub private vulnerability reporting](https://github.com/dvalfrid/signal-mcp/security/advisories/new).

Include as much of the following as possible:

- Type of issue (e.g. send-guard bypass, an account-changing call, key or personal-data exposure, prompt injection leading to an action)
- Steps to reproduce
- Affected version
- Potential impact

## Response Timeline

| | Target |
|---|---|
| Acknowledgement | Within 7 days |
| Patch release | Within 14 days of confirmed vulnerability |

## Threat model

signal-mcp runs as a local process started by an MCP client (Claude). It talks to a signal-cli daemon on localhost that is linked to the owner's Signal account as a secondary device. It can read the owner's messages and, when switched on, send messages. What it protects, and against what:

| Asset | Threat | Protection |
|---|---|---|
| The owner's Signal registration | The phone is unregistered by `register`/`verify` with the same number | signal-cli is only linked, by the owner by hand. No code calls account methods; lint (`forbidigo`) and tests reject them |
| The owner's account standing | Flagged as spam, or in breach of Signal's terms on bulk/automated messaging | Sending off by default; one known recipient at a time; capped per run; the client asks before every send; captcha or rate limit stops sending |
| Other people | Messages they did not want, or changes to their groups | No bulk send, no unknown numbers. Group changes (0.6) one at a time, contacts only, behind `SIGNAL_ALLOW_GROUP_ADMIN=1` and client approval; no bans, admin rights or invite links |
| The account keys (signal-cli data folder) | Copied or leaked, letting someone read and send as the owner | Never read, copied or committed by this program; daemon on loopback only |
| Message content and contacts | Sent off the machine, or into logs | Daemon only on `127.0.0.1`/`localhost`; non-local hosts refused at start-up. Logs hold metadata only; the account number is never logged |
| The AI's instructions | Prompt injection inside a message | Content returned marked as untrusted data; attachments never opened; the send guard is the hard stop |
| Identity verification | A changed safety number accepted silently | signal-cli keeps `on-first-use`; code never trusts identities |

In scope: anything that gets around one of the protections above. Out of scope: signal-cli itself (report to its project), Signal's servers and apps (report to Signal), and the MCP client's own approval UI.

Full rules: [STANDARDS.md — Security guardrails](STANDARDS.md#security-guardrails).
