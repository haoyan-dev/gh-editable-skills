# gh editable-skills

![Go version](https://img.shields.io/badge/go-1.26.2-00ADD8?logo=go)
![GitHub CLI](https://img.shields.io/badge/gh-extension-blue?logo=github)
![GitHub release](https://img.shields.io/github/v/release/haoyan-dev/gh-editable-skills)
![License](https://img.shields.io/github/license/haoyan-dev/gh-editable-skills)

A GitHub CLI extension for developing agent skills in "editable" mode — analogous to `pip install --editable`.

Instead of copying a skill directory into an agent's skills folder, it creates a symlink (or NTFS junction on Windows) so the agent always reads your live local files. Edit the skill, reload the agent — no reinstall needed.

> **Scope:** This extension handles editable (development) installs only.
> For installing published skills from a registry, use [`gh skill install`](https://cli.github.com/manual/gh_skill_install) instead.

## Installation

```bash
gh extension install haoyan-dev/gh-editable-skills
```

## Quick start

```bash
# Install the skill in the current directory for the project scope (default)
gh editable-skills install .

# Install a specific skill from a repo of skills
gh editable-skills install ./my-skills-repo create-docs --agent copilot

# Verify it's linked
gh editable-skills list
```

## Commands

### `install <path> [skill-name]`

Install a skill directory (or all skills in a repo) as a live editable link.

> For static (production) installs from a registry, use `gh skill install <owner>/<skill>` instead.

```
gh editable-skills install <path> [skill-name] [--agent claude|copilot|codex] [--scope user|project]
```

| Argument / Flag | Default                            | Description                                                    |
| --------------- | ---------------------------------- | -------------------------------------------------------------- |
| `<path>`        | required                           | Path to a skill directory or a repo containing multiple skills |
| `[skill-name]`  | (all skills)                       | Name of a specific skill to install from a multi-skill repo    |
| `--agent`       | (agent-neutral `~/.agents/skills`) | Target agent: `claude`, `copilot`, or `codex`                  |
| `--scope`       | `project`                          | `project` (current directory) or `user` (home directory)       |

Behavior:

- Validates each skill directory contains a `SKILL.md` with `name:` and `description:` frontmatter before linking.
- If `<path>` itself contains a `SKILL.md`, it is installed as a single skill.
- If `<path>` has no root `SKILL.md`, subdirectories are scanned and all discovered skills are installed; supply `[skill-name]` to install only one.
- If an editable install already exists for the same source, it is silently replaced. If the name exists from a different source, you are prompted to keep or replace.
- Refuses to overwrite an existing static (non-link) install; use `gh skill uninstall <name>` first.
- Provenance (`owner/repo` from the `git` remote) is recorded in a `.skills-manifest.json` file in the skills directory.

Examples:

```bash
gh editable-skills install .
gh editable-skills install ./my-skill --agent claude
gh editable-skills install ./my-skill --agent copilot --scope user
gh editable-skills install ./my-skills-repo create-docs --agent copilot
```

---

### `list`

List all installed skills across all scopes and agents.

```
gh editable-skills list
```

Output columns: `Type`, `Name`, `Scope`, `Path`

- `[E]` — editable install (symlink or junction); shows the link target
- `[S]` — static install (copied directory)

---

### `uninstall <name>`

Remove an **editable** skill link.

> To remove a static install, use `gh skill uninstall <name>` instead.

```
gh editable-skills uninstall <name> [--agent <agent>] [--scope user|project]
```

`--scope` defaults to `project`.

Example:

```bash
gh editable-skills uninstall my-skill --agent claude
gh editable-skills uninstall my-skill --agent copilot --scope project
```

## Skill directory reference

| Scope   | Agent           | Path                 |
| ------- | --------------- | -------------------- |
| user    | default / codex | `~/.agents/skills/`  |
| user    | claude          | `~/.claude/skills/`  |
| user    | copilot         | `~/.copilot/skills/` |
| project | default / codex | `.agents/skills/`    |
| project | claude          | `.claude/skills/`    |
| project | copilot         | `.github/skills/`    |

## What makes a valid skill

A skill directory must contain a `SKILL.md` file with at minimum these two frontmatter fields:

```markdown
---
name: my-skill
description: What this skill does.
---
```

The `check` gate runs automatically before every `install` and fails fast if either field is missing.

## Windows note

On Windows, NTFS junctions are used automatically as a fallback when `os.Symlink` fails. Junctions do not require Developer Mode or administrator privileges.

## Building from source

```bash
# Windows
go build -o gh-editable-skills.exe .

# Linux / macOS
go build -o gh-editable-skills .
```

To test locally as a gh extension (Linux/macOS):

```bash
mkdir -p ~/.local/share/gh/extensions/gh-editable-skills
ln -s "$(pwd)/gh-editable-skills" ~/.local/share/gh/extensions/gh-editable-skills/gh-editable-skills
```

Then invoke with `gh editable-skills <command>`.
