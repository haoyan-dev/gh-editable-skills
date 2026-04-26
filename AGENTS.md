# AGENTS.md

This file provides guidance to AI coding agents when working with code in this repository.

## Project Overview

`gh-editable-skills` is a GitHub CLI extension for developing agent skills in "editable" mode — analogous to `pip install --editable`. Instead of copying a skill directory into an agent's skills folder, it creates a symlink (or NTFS junction on Windows) so the agent always reads the live local files.

## Architecture

The extension is a single Go binary (`main.go`) that manages symlinks between a local skill repository and agent skill directories.

**Core concept:**

- A skill is a directory containing a `SKILL.md` file (plus optional `scripts/`, `references/`, `assets/`)
- `SKILL.md` frontmatter must include `name:` and `description:` fields (agentskills spec)
- `gh editable-skills install -e <path>` symlinks the whole skill directory into the target skills directory
- The agent reads through the symlink, so edits to the skill take effect immediately
- On Windows, NTFS junctions are used as a fallback when symlinks require Developer Mode

**Skills directories:**

| Scope   | Agent   | Path                 |
| ------- | ------- | -------------------- |
| user    | default | `~/.agents/skills/`  |
| user    | claude  | `~/.claude/skills/`  |
| user    | copilot | `~/.copilot/skills/` |
| user    | codex   | `~/.agents/skills/`  |
| project | default | `.agents/skills/`    |
| project | claude  | `.claude/skills/`    |
| project | copilot | `.github/skills/`    |
| project | codex   | `.agents/skills/`    |

**Commands:**

- `install -e <path> [--agent claude|copilot|codex] [--scope user|project]` — symlink skill directory
- `list` — show all installed skills across all scopes/agents; `[E]` = editable, `[S]` = static
- `uninstall <name> --agent <agent> [--scope user|project]` — remove skill or symlink

**`check` gate:** runs automatically before every `install`; validates `SKILL.md` exists with `name:` and `description:` frontmatter.

## Development

The implementation lives in `main.go`. No external dependencies — pure Go stdlib.

Build the binary:

```bash
# Windows
go build -o gh-editable-skills.exe .

# Linux/macOS
go build -o gh-editable-skills .
```

To test locally as a gh extension:

```bash
# Linux/macOS
mkdir -p ~/.local/share/gh/extensions/gh-editable-skills
ln -s "$(pwd)/gh-editable-skills" ~/.local/share/gh/extensions/gh-editable-skills/gh-editable-skills
```

Then invoke with `gh editable-skills <command>`.
