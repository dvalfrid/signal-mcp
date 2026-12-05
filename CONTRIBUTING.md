# Contributing

This is a small personal project, but it is run like a real one: issues, branches, pull requests, CI and releases. This guide is the short version; the rules are in [STANDARDS.md](STANDARDS.md).

## Setting up a development machine

Do this once per machine — also when you move between your own computers. Git carries the code, not the machine setup.

### 1. Install the tools

| Tool | Why | Windows |
|---|---|---|
| **Git** | | `winget install Git.Git` |
| **Go** — the `toolchain` version in [`go.mod`](go.mod) | Build and test. Go downloads that exact toolchain itself if yours is older | `winget install GoLang.Go` |
| **PowerShell 7** (`pwsh`) | The task runner `tools/task.ps1` | `winget install Microsoft.PowerShell` |
| **GitHub CLI** (`gh`) | Issues and pull requests from the terminal | `winget install GitHub.cli`, then `gh auth login` |

Nothing else: `golangci-lint`, `govulncheck` and `lefthook` are pinned in [`tools/go.mod`](tools/go.mod) and run through `go tool`, so every machine and CI use the same versions.

macOS and Linux work too (Go, Git, `pwsh` and `gh` from your package manager); the commands below are the same.

### 2. Clone, install the git hooks, verify

```powershell
git clone git@github.com:dvalfrid/signal-mcp.git   # contributors: clone your fork
cd signal-mcp
./tools/task.ps1 setup     # git hooks: signing, fmt + lint before commit, commit-message check
./tools/task.ps1 verify    # everything should pass
```

The git hooks live in `.git/hooks`, which is not part of the repository: run `setup` on every new clone.

### 3. Sign your commits

Commits on `main` must be signed, and the ruleset checks every commit in a pull request: one unsigned commit in your branch blocks the merge, even though pull requests are squash-merged. The pre-commit hook and `setup` refuse until signing is configured, so set it up before your first commit on a new machine, with a separate SSH key per machine:

```powershell
ssh-keygen -t ed25519 -C "git signing" -f "$HOME\.ssh\id_ed25519_signing"
gh auth refresh -h github.com -s admin:ssh_signing_key
gh ssh-key add "$HOME\.ssh\id_ed25519_signing.pub" --type signing --title "Git signing (<machine name>)"
git config --global gpg.format ssh
git config --global user.signingkey "$HOME/.ssh/id_ed25519_signing.pub"
git config --global commit.gpgsign true
git config --global tag.gpgsign true
```

If the key has a passphrase, the SSH agent must hold it, or commits (also those an AI assistant makes for you) fail. On Windows, in an elevated PowerShell: `Set-Service ssh-agent -StartupType Automatic; Start-Service ssh-agent`; then `ssh-add "$HOME\.ssh\id_ed25519_signing"` and `git config --global gpg.ssh.program "C:/Windows/System32/OpenSSH/ssh-keygen.exe"`.

Check with `git log --show-signature -1` after your next commit. Recommended: GitHub → Settings → SSH and GPG keys → **Flag unsigned commits as unverified** (vigilant mode).

### 4. Optional: a real signal-cli

Tests never need Signal or signal-cli. To try the server for real, follow [docs/design.md — Setup](docs/design.md#4-setup-done-once-by-the-owner), in the steps in [docs/design.md — Testing](docs/design.md#5-testing-without-risk): receive-only first, sending last and to Note to Self. signal-cli's data folder holds the account's keys: it stays on that machine and is never copied or committed, and neither is `.env` (the repository is public, see [STANDARDS.md](STANDARDS.md#public-repository)).

### Moving between machines

Before you leave one machine, make sure nothing is only there:

```powershell
git status          # nothing uncommitted
git stash list      # nothing stashed
git status -sb      # first line shows no [ahead N]: everything is pushed
```

On the other machine:

```powershell
git fetch --prune
git switch main; git pull                   # if your pull request has been merged meanwhile
git switch <your-branch>; git pull          # to continue on a branch that is still open
```

Merged branches are deleted on GitHub automatically; delete your local copy with `git branch -d <branch>`.

## Workflow

1. **Open an issue** describing the bug or the feature (small fixes can skip this).
2. **Branch from `main`:** `git switch -c <type>/<short-name>`, e.g. `feat/list-contacts`.
3. **Implement**, with tests (see [docs/testing.md](docs/testing.md)).
4. **Run `./tools/task.ps1 verify`.** Zero lint issues is the bar.
5. **Commit** with a Conventional Commit message that references the issue (`Closes #N`).
6. **Open a pull request.** The **Verify** check must be green.

Never commit to `main` directly. PRs are squash-merged; don't stack a branch on another unmerged one.

## Commit convention

Commit subjects **must** follow [Conventional Commits](https://www.conventionalcommits.org/). [Release Please](https://github.com/googleapis/release-please) reads them to write `CHANGELOG.md` and pick the next version; a commit that doesn't follow the format is silently left out of the changelog.

```
<type>(<scope>): <subject>

<optional body>

Closes #N
```

- **type** — `feat`, `fix`, `perf`, `docs`, `refactor`, `test`, `build`, `ci`, `chore`, `style`. Only `feat`, `fix` and `perf` appear in the changelog.
- **scope** — the area, lower-case: `signalcli`, `tools`, `config`, `archive`, `guard`, `ci`, `readme`.
- **subject** — imperative, lower-case start, no trailing period.
- **breaking change** — `feat!:` or a `BREAKING CHANGE:` footer.

## Versions and releases

- [Semantic Versioning](https://semver.org/). Before 1.0, a breaking change bumps the minor version (0.1 → 0.2) and a feature bumps the minor too.
- Release Please keeps a release PR open. Merging it tags `vX.Y.Z`, creates the GitHub release and builds binaries for Windows, macOS and Linux with `SHA256SUMS.txt`.
- The version is embedded in the binary from the tag (`-X main.version`).
- **Signing happens only for a release or an RC.** `release.yml` is the only workflow that signs. It runs for a tag, and waits for the owner to approve the `release-signing` environment (Actions → the release run → Review deployments) before the Windows binaries are signed with Code By AB's Azure Artifact Signing and anything is published.
- **The installer's inputs** are pinned in `tools/installer-inputs.json`: the signal-cli version and libsignal version inside it, and the Temurin JRE's URL and SHA-256. To bump signal-cli, change the version (and libsignal's, if the build says it differs), then build an RC. The signing key's fingerprint lives in both this file and `install-signal-cli.ps1`, and changing it is a guardrail change.
- **Release candidates** (`vX.Y.Z-rc.N`) are GitHub pre-releases, built and signed like a release but never Latest. Create one with `gh release create … --prerelease --latest=false`, then run `gh workflow run release.yml -f tag=<tag>`. The `/pre-release` skill has the steps.

## Continuous integration

| Workflow | When | What |
|---|---|---|
| `verify.yml` | Every push to `main` and every PR | Full `verify` on Linux with `-race` (**required**), tests and build on Windows |
| `codeql.yml` | Push, PR, weekly | CodeQL for Go and Actions |
| `audit.yml` | Weekly | `govulncheck` against the current `go.sum` |
| `fuzz.yml` | Weekly, by hand | `go test -fuzz` on the code that reads untrusted input, 10 minutes per target; a crasher is kept as an artifact |
| `pages.yml` | Push to `main` that changes `site/` or `assets/` | Publishes the website to GitHub Pages (signal-mcp.codeby.se) |
| `release-please.yml` | Push to `main` | Release PR, tag, then dispatches `release.yml` |
| `release.yml` | Dispatched per tag (release or RC) | Cross-platform build. Windows exes are signed with Azure Artifact Signing in the `release-signing` environment, which waits for the owner's approval and logs in by OIDC with no client secret. The same job builds the x64 installer from the pinned inputs in `tools/installer-inputs.json`, signs it and smoke-tests it (silent install, `--version`, uninstall). Then the corresponding source of signal-cli and libsignal at the pinned tags, checksums, attestation (of our own builds only) and upload to the release |
| Dependabot | Weekly | Grouped updates for actions, Go modules and pinned tools; no majors |

All actions are pinned to a commit SHA, with the version in a comment.

## AI tools

AI tools are welcome, and this project is largely written with Claude. If one wrote a substantial part of a change, say so with a `Co-Authored-By:` line. `CLAUDE.md` is configuration for AI coding tools: a compact map of the code and its rules. AI-written code meets the same standards and review as any other.
