# mt — MobyTok CLI

Run **Claude Code**, **Codex**, **OpenCode**, and **Pi** on MobyTok with one command — without modifying any of your existing agent configs.

## Install

macOS / Linux / WSL:
```bash
curl -fsSL https://raw.githubusercontent.com/Mobytok/mobytok-cli/main/install.sh | bash
```

Windows (PowerShell):
```powershell
irm https://raw.githubusercontent.com/Mobytok/mobytok-cli/main/install.ps1 | iex
```

## Quick start

```bash
mt claude
mt codex
mt opencode
mt pi
```

On first run, `mt` opens your browser to sign in to MobyTok and automatically creates (or replaces) a device API key via PKCE OAuth. No copying or pasting keys required.

## Model shorthand

```bash
mt claude -m boost   # code-boost
mt codex -m core     # code-core (default)
mt opencode -m lite  # code-lite
mt pi -m boost       # code-boost
```

## Commands

- `mt <agent> [-m <alias>] [args...]` — launch an agent ephemerally on MobyTok
- `mt login [--no-browser] [--token <key>] [--base-url <url>]` — sign in (or store an existing key)
- `mt status` — show account, key, membership expiry, and available models
- `mt logout` — revoke the CLI key on MobyTok and remove local credentials
- `mt update` — update `mt` to the latest GitHub Release

## How configs stay untouched

- **Claude Code**: injects `ANTHROPIC_*` env vars per process only.
- **Codex**: writes a temporary `CODEX_HOME/config.toml` (`0600`) and removes it on exit.
- **OpenCode**: writes a temporary `OPENCODE_CONFIG` JSON file (`0600`) and removes it on exit.
- **Pi**: writes a temporary `PI_CODING_AGENT_DIR/models.json` (`0600`) and removes it on exit.
