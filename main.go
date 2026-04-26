package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"text/tabwriter"
)

func usage() {
	fmt.Print(`Usage: gh editable-skills <command> [options]

Commands:
  install -e <path> [--agent claude|copilot|codex] [--scope user|project]
                       Install a skill directory as a live link (editable mode)
  list                 List all installed skills across all scopes and agents
  uninstall <name> [--agent <agent>] [--scope user|project]
                       Remove an installed skill or link

Options:
  --agent   Target agent: claude, copilot, codex (default: agent-neutral ~/.agents/skills)
  --scope   Installation scope: project (default) | user
  --help    Show help for a command

Examples:
  gh editable-skills install -e .
  gh editable-skills install -e ./my-skill --agent claude --scope project
  gh editable-skills list
  gh editable-skills uninstall my-skill
  gh editable-skills uninstall my-skill --agent claude

Run 'gh editable-skills <command> --help' for command-specific help.
`)
}

func usageInstall() {
	fmt.Print(`Usage: gh editable-skills install -e <path> [options]

Install a skill directory as a live editable link (symlink or NTFS junction).
The agent always reads through the link, so local edits take effect immediately.

Arguments:
  <path>    Path to the skill directory (must contain a valid SKILL.md)

Options:
  --agent   Target agent: claude, copilot, codex (default: agent-neutral ~/.agents/skills)
  --scope   Installation scope: project (default) | user
  --help    Show this help message

Examples:
  gh editable-skills install -e .
  gh editable-skills install -e ./my-skill
  gh editable-skills install -e ./my-skill --agent claude
  gh editable-skills install -e ./my-skill --agent copilot --scope user
`)
}

func usageList() {
	fmt.Print(`Usage: gh editable-skills list

List all installed skills across all scopes and agents.

  [E]  Editable install (symlink or NTFS junction)
  [S]  Static install (copied directory)

Options:
  --help    Show this help message
`)
}

func usageUninstall() {
	fmt.Print(`Usage: gh editable-skills uninstall <name> [options]

Remove an installed skill or editable link.

Arguments:
  <name>    Name of the skill to remove

Options:
  --agent   Target agent: claude, copilot, codex (default: agent-neutral ~/.agents/skills)
  --scope   Installation scope: project (default) | user
  --help    Show this help message

Examples:
  gh editable-skills uninstall my-skill
  gh editable-skills uninstall my-skill --agent claude
  gh editable-skills uninstall my-skill --agent copilot --scope user
`)
}

// ---------------------------------------------------------------------------
// getSkillsDir maps agent + scope to the skills directory path.
// ---------------------------------------------------------------------------
func getSkillsDir(agent, scope string) string {
	home, _ := os.UserHomeDir()
	if scope == "project" {
		switch agent {
		case "claude":
			return filepath.Join(".claude", "skills")
		case "copilot":
			return filepath.Join(".github", "skills")
		default:
			return filepath.Join(".agents", "skills")
		}
	}
	switch agent {
	case "claude":
		return filepath.Join(home, ".claude", "skills")
	case "copilot":
		return filepath.Join(home, ".copilot", "skills")
	default:
		return filepath.Join(home, ".agents", "skills")
	}
}

// ---------------------------------------------------------------------------
// checkSkill validates SKILL.md frontmatter and returns the skill name.
// ---------------------------------------------------------------------------
func checkSkill(skillDir string) (string, error) {
	skillFile := filepath.Join(skillDir, "SKILL.md")
	f, err := os.Open(skillFile)
	if err != nil {
		return "", fmt.Errorf("no SKILL.md found in %s", skillDir)
	}
	defer f.Close()

	nameRe := regexp.MustCompile(`^name:\s*"?([^\s"]+)"?`)
	var name string
	hasDesc := false

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		if name == "" {
			if m := nameRe.FindStringSubmatch(line); m != nil {
				name = m[1]
			}
		}
		if strings.HasPrefix(line, "description:") {
			hasDesc = true
		}
	}
	if name == "" {
		return "", fmt.Errorf("SKILL.md missing required 'name:' field in frontmatter")
	}
	if !hasDesc {
		return "", fmt.Errorf("SKILL.md missing required 'description:' field in frontmatter")
	}
	return name, nil
}

// ---------------------------------------------------------------------------
// isEditableLink returns true if path is a symlink or NTFS junction.
// Go 1.20+ reports junctions as ModeSymlink|ModeDir on Windows via os.Lstat.
// The fsutil fallback covers older Go runtimes.
// ---------------------------------------------------------------------------
func isEditableLink(path string) bool {
	fi, err := os.Lstat(path)
	if err != nil {
		return false
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return true
	}
	if runtime.GOOS == "windows" && (fi.IsDir() || fi.Mode()&os.ModeIrregular != 0) {
		out, err := exec.Command("cmd", "/c", "fsutil", "reparsepoint", "query", path).Output()
		return err == nil && strings.Contains(string(out), "Reparse Tag Value")
	}
	return false
}

// ---------------------------------------------------------------------------
// getLinkTarget returns the resolved target of a symlink or junction.
// ---------------------------------------------------------------------------
func getLinkTarget(path string) string {
	target, err := os.Readlink(path)
	if err == nil {
		return target
	}
	return path
}

// ---------------------------------------------------------------------------
// createLink creates a directory symlink; falls back to NTFS junction on Windows.
// Junctions do not require Developer Mode or admin privileges.
// ---------------------------------------------------------------------------
func createLink(src, dst string) error {
	if err := os.Symlink(src, dst); err == nil {
		return nil
	}
	if runtime.GOOS != "windows" {
		return fmt.Errorf("failed to create symlink: %s -> %s", dst, src)
	}
	out, err := exec.Command("cmd", "/c", "mklink", "/J", dst, src).CombinedOutput()
	if err != nil {
		return fmt.Errorf("failed to create link (symlink and junction both failed): %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// ---------------------------------------------------------------------------
// installEditable implements: install -e <path> [--agent ...] [--scope ...]
// ---------------------------------------------------------------------------
func installEditable(args []string) error {
	var path, agent, scope string
	scope = "project"

	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--agent":
			if i+1 >= len(args) {
				return fmt.Errorf("--agent requires a value")
			}
			agent = args[i+1]
			i++
		case "--scope":
			if i+1 >= len(args) {
				return fmt.Errorf("--scope requires a value")
			}
			scope = args[i+1]
			i++
		default:
			if strings.HasPrefix(args[i], "-") {
				return fmt.Errorf("unknown option '%s'", args[i])
			}
			path = args[i]
		}
	}

	if path == "" {
		path = "."
	}
	if scope != "user" && scope != "project" {
		return fmt.Errorf("--scope must be 'user' or 'project'")
	}
	if agent != "" && agent != "claude" && agent != "copilot" && agent != "codex" {
		return fmt.Errorf("--agent must be claude, copilot, or codex")
	}

	absPath, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("cannot resolve path: %w", err)
	}

	fi, err := os.Stat(absPath)
	if err != nil || !fi.IsDir() {
		return fmt.Errorf("path does not exist or is not a directory: %s", absPath)
	}

	skillName, err := checkSkill(absPath)
	if err != nil {
		return err
	}

	skillsDir := getSkillsDir(agent, scope)
	target := filepath.Join(skillsDir, skillName)

	if err := os.MkdirAll(skillsDir, 0755); err != nil {
		return fmt.Errorf("cannot create skills directory %s: %w", skillsDir, err)
	}

	if isEditableLink(target) {
		fmt.Printf("Replacing existing editable install at %s\n", target)
		if err := os.Remove(target); err != nil {
			return fmt.Errorf("failed to remove existing link: %w", err)
		}
	} else if fi2, err := os.Stat(target); err == nil && fi2.IsDir() {
		return fmt.Errorf("'%s' is already installed as a static skill at %s\n       To remove it, run: gh skill uninstall %s",
			skillName, target, skillName)
	}

	if err := createLink(absPath, target); err != nil {
		return err
	}

	agentLabel := agent
	if agentLabel == "" {
		agentLabel = "agents"
	}
	fmt.Printf("Installed '%s' in editable mode.\n", skillName)
	fmt.Printf("  Scope : %s/%s\n", scope, agentLabel)
	fmt.Printf("  Link  : %s -> %s\n", target, absPath)
	return nil
}

// ---------------------------------------------------------------------------
// listSkills shows all installed skills across all scopes and agents.
// ---------------------------------------------------------------------------
func listSkills() error {
	home, _ := os.UserHomeDir()

	type entry struct{ dir, label string }
	entries := []entry{
		{filepath.Join(home, ".agents", "skills"), "user/agents"},
		{filepath.Join(home, ".claude", "skills"), "user/claude"},
		{filepath.Join(home, ".copilot", "skills"), "user/copilot"},
		{filepath.Join(".agents", "skills"), "project/agents"},
		{filepath.Join(".claude", "skills"), "project/claude"},
		{filepath.Join(".github", "skills"), "project/copilot"},
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintf(w, "Type\tName\tScope\tPath\n")
	fmt.Fprintf(w, "----\t------------------------\t------------------\t----\n")

	found := false
	for _, e := range entries {
		items, err := os.ReadDir(e.dir)
		if err != nil {
			continue
		}
		for _, item := range items {
			itemPath := filepath.Join(e.dir, item.Name())
			found = true
			if isEditableLink(itemPath) {
				target := getLinkTarget(itemPath)
				fmt.Fprintf(w, "[E]\t%s\t%s\t%s -> %s\n", item.Name(), e.label, itemPath, target)
			} else if item.IsDir() {
				fmt.Fprintf(w, "[S]\t%s\t%s\t%s\n", item.Name(), e.label, itemPath)
			}
		}
	}
	w.Flush()

	if !found {
		fmt.Println("No skills installed.")
	} else {
		fmt.Println()
		fmt.Println("[E] Editable (symlink/junction)   [S] Static (copied)")
	}
	return nil
}

// ---------------------------------------------------------------------------
// uninstallSkill removes a named skill from the given agent + scope.
// ---------------------------------------------------------------------------
func uninstallSkill(args []string) error {
	var name, agent, scope string
	scope = "project"

	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--agent":
			if i+1 >= len(args) {
				return fmt.Errorf("--agent requires a value")
			}
			agent = args[i+1]
			i++
		case "--scope":
			if i+1 >= len(args) {
				return fmt.Errorf("--scope requires a value")
			}
			scope = args[i+1]
			i++
		default:
			if strings.HasPrefix(args[i], "-") {
				return fmt.Errorf("unknown option '%s'", args[i])
			}
			name = args[i]
		}
	}

	if name == "" {
		return fmt.Errorf("skill name is required")
	}
	if agent != "" && agent != "claude" && agent != "copilot" && agent != "codex" {
		return fmt.Errorf("--agent must be claude, copilot, or codex")
	}

	skillsDir := getSkillsDir(agent, scope)
	target := filepath.Join(skillsDir, name)

	fi, err := os.Lstat(target)
	if err != nil {
		return fmt.Errorf("skill '%s' not found at %s", name, target)
	}

	if isEditableLink(target) {
		if err := os.Remove(target); err != nil {
			return fmt.Errorf("failed to remove link: %w", err)
		}
		agentLabel := agent
		if agentLabel == "" {
			agentLabel = "agents"
		}
		fmt.Printf("Uninstalled editable skill '%s' from %s/%s.\n", name, scope, agentLabel)
	} else if fi.IsDir() {
		return fmt.Errorf("'%s' is a static install — remove it manually at %s", name, target)
	} else {
		return fmt.Errorf("unexpected entry at %s: not a link or directory", target)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Entry point
// ---------------------------------------------------------------------------
func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(1)
	}

	switch os.Args[1] {
	case "install":
		args := os.Args[2:]
		if len(args) > 0 && (args[0] == "--help" || args[0] == "-h") {
			usageInstall()
			return
		}
		if len(args) > 0 && (args[0] == "-e" || args[0] == "--editable") {
			if err := installEditable(args[1:]); err != nil {
				fmt.Fprintln(os.Stderr, "Error:", err)
				os.Exit(1)
			}
		} else {
			fmt.Fprintln(os.Stderr, "This extension handles editable (dev) installs only.")
			fmt.Fprintln(os.Stderr, "For static installs, use: gh skill install <owner>/<skill>")
			os.Exit(1)
		}
	case "list":
		if len(os.Args) > 2 && (os.Args[2] == "--help" || os.Args[2] == "-h") {
			usageList()
			return
		}
		if err := listSkills(); err != nil {
			fmt.Fprintln(os.Stderr, "Error:", err)
			os.Exit(1)
		}
	case "uninstall":
		if len(os.Args) > 2 && (os.Args[2] == "--help" || os.Args[2] == "-h") {
			usageUninstall()
			return
		}
		if err := uninstallSkill(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "Error:", err)
			os.Exit(1)
		}
	case "help", "--help", "-h":
		usage()
	default:
		usage()
		os.Exit(1)
	}
}
