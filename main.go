package main

import (
	"bufio"
	"encoding/json"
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
  install <path> [--agent claude|copilot|codex] [--scope user|project]
                       Install a skill directory as a live link (editable mode)
  list                 List all installed skills across all scopes and agents
  uninstall <name> [--agent <agent>] [--scope user|project]
                       Remove an installed skill or link

Options:
  --agent   Target agent: claude, copilot, codex (default: agent-neutral ~/.agents/skills)
  --scope   Installation scope: project (default) | user
  --help    Show help for a command

Examples:
  gh editable-skills install .
  gh editable-skills install ./my-skill --agent claude --scope project
  gh editable-skills list
  gh editable-skills uninstall my-skill
  gh editable-skills uninstall my-skill --agent claude

Run 'gh editable-skills <command> --help' for command-specific help.
`)
}

func usageInstall() {
	fmt.Print(`Usage: gh editable-skills install <path> [skill-name] [options]

Install a skill directory as a live editable link (symlink or NTFS junction).
The agent always reads through the link, so local edits take effect immediately.

Arguments:
  <path>         Path to a skill directory or a repo containing multiple skills
  [skill-name]   (optional) Name of a specific skill to install from the repo;
                 if omitted, all skills found in <path> are installed

Options:
  --agent   Target agent: claude, copilot, codex (default: agent-neutral ~/.agents/skills)
  --scope   Installation scope: project (default) | user
  --help    Show this help message

Examples:
  gh editable-skills install .
  gh editable-skills install ./my-skill
  gh editable-skills install ./my-repo create-docs
  gh editable-skills install ./my-skill --agent claude
  gh editable-skills install ./my-skill --agent copilot --scope user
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
// Manifest — persists metadata about installed skills per skills directory.
// Stored as .skills-manifest.json in each skills dir.
// ---------------------------------------------------------------------------

const manifestFileName = ".skills-manifest.json"

// ManifestEntry records provenance metadata for an installed skill.
type ManifestEntry struct {
	Name   string `json:"name"`
	Owner  string `json:"owner,omitempty"`
	Repo   string `json:"repo,omitempty"`
	Source string `json:"source"`
}

// Manifest is the top-level manifest structure.
type Manifest struct {
	Skills map[string]ManifestEntry `json:"skills"`
}

// loadManifest reads the manifest for skillsDir; returns empty manifest on any error.
func loadManifest(skillsDir string) Manifest {
	p := filepath.Join(skillsDir, manifestFileName)
	data, err := os.ReadFile(p)
	if err != nil {
		return Manifest{Skills: make(map[string]ManifestEntry)}
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil || m.Skills == nil {
		return Manifest{Skills: make(map[string]ManifestEntry)}
	}
	return m
}

// saveManifest writes the manifest for skillsDir.
func saveManifest(skillsDir string, m Manifest) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(skillsDir, manifestFileName), data, 0644)
}

// detectGitRemote extracts (owner, repo) from the git origin remote URL at path.
// Returns ("", "") on any error or if the remote is not a github.com URL.
func detectGitRemote(path string) (owner, repo string) {
	out, err := exec.Command("git", "-C", path, "remote", "get-url", "origin").Output()
	if err != nil {
		return "", ""
	}
	url := strings.TrimSpace(string(out))
	// Match HTTPS:              https://github.com/owner/repo(.git)?
	// Match SSH:                git@github.com:owner/repo(.git)?
	// Match SSH alias (user@):  git@github-ts:owner/repo(.git)?  (any host alias)
	// Match SSH config alias:   github-dev:owner/repo(.git)?     (bare alias, no user@)
	reHTTPS := regexp.MustCompile(`github\.com/([^/]+)/([^/\s]+?)(?:\.git)?$`)
	reSSH := regexp.MustCompile(`github\.com:([^/]+)/([^/\s]+?)(?:\.git)?$`)
	reSSHAlias := regexp.MustCompile(`[^@\s]+@[^:]+:([^/\s]+)/([^/\s]+?)(?:\.git)?$`)
	// Bare SSH config alias: at least 2 chars before the colon (excludes Windows drive letters).
	reBareAlias := regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]+:([^/\s]+)/([^/\s]+?)(?:\.git)?$`)
	for _, re := range []*regexp.Regexp{reHTTPS, reSSH, reSSHAlias, reBareAlias} {
		if m := re.FindStringSubmatch(url); m != nil {
			return m[1], m[2]
		}
	}
	return "", ""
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
// scanSkillDirs walks root and returns paths of subdirectories that contain
// a SKILL.md file.  It skips .git, node_modules, and hidden directories.
// The root itself is never returned even if it contains SKILL.md (the caller
// handles that case separately).
// ---------------------------------------------------------------------------
func scanSkillDirs(root string) ([]string, error) {
	var found []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil // skip unreadable entries
		}
		if !d.IsDir() {
			return nil
		}
		name := d.Name()
		// Skip the root itself.
		if path == root {
			return nil
		}
		// Skip hidden dirs, .git, and node_modules.
		if strings.HasPrefix(name, ".") || name == "node_modules" {
			return filepath.SkipDir
		}
		// Check for SKILL.md.
		if _, statErr := os.Stat(filepath.Join(path, "SKILL.md")); statErr == nil {
			found = append(found, path)
			return filepath.SkipDir // don't descend into a skill dir
		}
		return nil
	})
	return found, err
}

// ---------------------------------------------------------------------------
// promptKeepOrReplace asks the user whether to keep the existing install or
// replace it.  Returns true if the user chooses replace.
// ---------------------------------------------------------------------------
func promptKeepOrReplace(skillName, existingSource string) bool {
	fmt.Printf("Skill '%s' is already installed (source: %s).\n", skillName, existingSource)
	fmt.Print("  [k]eep / [r]eplace? ")
	scanner := bufio.NewScanner(os.Stdin)
	if scanner.Scan() {
		answer := strings.TrimSpace(strings.ToLower(scanner.Text()))
		return answer == "r" || answer == "replace"
	}
	return false
}

// ---------------------------------------------------------------------------
// installSingleSkill links one skill directory into skillsDir and updates the
// manifest.  owner/repo may be empty if the git remote could not be detected.
// ---------------------------------------------------------------------------
func installSingleSkill(absPath, skillsDir, owner, repo string) error {
	skillName, err := checkSkill(absPath)
	if err != nil {
		return err
	}

	target := filepath.Join(skillsDir, skillName)

	// --- Duplicate detection via manifest ---
	manifest := loadManifest(skillsDir)
	if existing, ok := manifest.Skills[skillName]; ok {
		if existing.Source != absPath {
			if !promptKeepOrReplace(skillName, existing.Source) {
				fmt.Printf("Keeping existing install of '%s'.\n", skillName)
				return nil
			}
		}
		// Same source or user chose replace — remove current link/dir below.
	}

	// --- Filesystem state ---
	if isEditableLink(target) {
		fmt.Printf("Replacing existing editable install at %s\n", target)
		if err := os.Remove(target); err != nil {
			return fmt.Errorf("failed to remove existing link: %w", err)
		}
	} else if fi2, err2 := os.Stat(target); err2 == nil && fi2.IsDir() {
		return fmt.Errorf("'%s' is already installed as a static skill at %s\n       To remove it, run: gh skill uninstall %s",
			skillName, target, skillName)
	}

	if err := createLink(absPath, target); err != nil {
		return err
	}

	// --- Update manifest ---
	manifest.Skills[skillName] = ManifestEntry{
		Name:   skillName,
		Owner:  owner,
		Repo:   repo,
		Source: absPath,
	}
	_ = saveManifest(skillsDir, manifest) // non-fatal

	return nil
}

// ---------------------------------------------------------------------------
// installEditable implements: install -e <path> [--agent ...] [--scope ...]
// ---------------------------------------------------------------------------
func installEditable(args []string) error {
	var path, skillName, agent, scope string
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
			if path == "" {
				path = args[i]
			} else if skillName == "" {
				skillName = args[i]
			} else {
				return fmt.Errorf("unexpected argument '%s'", args[i])
			}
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

	skillsDir := getSkillsDir(agent, scope)
	if err := os.MkdirAll(skillsDir, 0755); err != nil {
		return fmt.Errorf("cannot create skills directory %s: %w", skillsDir, err)
	}

	agentLabel := agent
	if agentLabel == "" {
		agentLabel = "agents"
	}

	owner, repo := detectGitRemote(absPath)

	// Single-skill path: SKILL.md exists at the root of absPath.
	if _, statErr := os.Stat(filepath.Join(absPath, "SKILL.md")); statErr == nil {
		skillName, err := checkSkill(absPath)
		if err != nil {
			return err
		}
		if err := installSingleSkill(absPath, skillsDir, owner, repo); err != nil {
			return err
		}
		target := filepath.Join(skillsDir, skillName)
		fmt.Printf("Installed '%s' in editable mode.\n", skillName)
		fmt.Printf("  Scope : %s/%s\n", scope, agentLabel)
		fmt.Printf("  Link  : %s -> %s\n", target, absPath)
		if owner != "" && repo != "" {
			fmt.Printf("  Source: %s/%s\n", owner, repo)
		}
		return nil
	}

	// Repo-scan path: no SKILL.md at root — scan for skill subdirectories.
	skillDirs, err := scanSkillDirs(absPath)
	if err != nil {
		return fmt.Errorf("error scanning %s: %w", absPath, err)
	}
	if len(skillDirs) == 0 {
		return fmt.Errorf("no skills found in %s (no subdirectory contains a SKILL.md)", absPath)
	}

	// If a specific skill name was requested, filter to that one.
	if skillName != "" {
		var matched string
		for _, dir := range skillDirs {
			if filepath.Base(dir) == skillName {
				matched = dir
				break
			}
			// Also try matching by SKILL.md name field.
			if n, err2 := checkSkill(dir); err2 == nil && n == skillName {
				matched = dir
				break
			}
		}
		if matched == "" {
			return fmt.Errorf("skill '%s' not found in %s", skillName, absPath)
		}
		name, err := checkSkill(matched)
		if err != nil {
			return err
		}
		if err := installSingleSkill(matched, skillsDir, owner, repo); err != nil {
			return err
		}
		target := filepath.Join(skillsDir, name)
		fmt.Printf("Installed '%s' in editable mode.\n", name)
		fmt.Printf("  Scope : %s/%s\n", scope, agentLabel)
		fmt.Printf("  Link  : %s -> %s\n", target, matched)
		if owner != "" && repo != "" {
			fmt.Printf("  Source: %s/%s\n", owner, repo)
		}
		return nil
	}

	fmt.Printf("Found %d skill(s) in %s\n\n", len(skillDirs), absPath)
	installed := 0
	for _, dir := range skillDirs {
		name, checkErr := checkSkill(dir)
		if checkErr != nil {
			fmt.Fprintf(os.Stderr, "  Skipping %s: %v\n", dir, checkErr)
			continue
		}
		if err := installSingleSkill(dir, skillsDir, owner, repo); err != nil {
			fmt.Fprintf(os.Stderr, "  Error installing '%s': %v\n", name, err)
			continue
		}
		target := filepath.Join(skillsDir, name)
		fmt.Printf("  Installed '%s'\n", name)
		fmt.Printf("    Link: %s -> %s\n", target, dir)
		installed++
	}

	fmt.Printf("\n%d/%d skill(s) installed.\n", installed, len(skillDirs))
	fmt.Printf("  Scope : %s/%s\n", scope, agentLabel)
	if owner != "" && repo != "" {
		fmt.Printf("  Source: %s/%s\n", owner, repo)
	}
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
	fmt.Fprintf(w, "Type\tName\tScope\tSource\tPath\n")
	fmt.Fprintf(w, "----\t------------------------\t------------------\t-----------------------\t----\n")

	found := false
	for _, e := range entries {
		manifest := loadManifest(e.dir)
		items, err := os.ReadDir(e.dir)
		if err != nil {
			continue
		}
		for _, item := range items {
			if item.Name() == manifestFileName {
				continue // skip the manifest file itself
			}
			itemPath := filepath.Join(e.dir, item.Name())
			found = true
			sourceLabel := ""
			if entry, ok := manifest.Skills[item.Name()]; ok && entry.Owner != "" && entry.Repo != "" {
				sourceLabel = entry.Owner + "/" + entry.Repo
			}
			if isEditableLink(itemPath) {
				target := getLinkTarget(itemPath)
				fmt.Fprintf(w, "[E]\t%s\t%s\t%s\t%s -> %s\n", item.Name(), e.label, sourceLabel, itemPath, target)
			} else if item.IsDir() {
				fmt.Fprintf(w, "[S]\t%s\t%s\t%s\t%s\n", item.Name(), e.label, sourceLabel, itemPath)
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
		// Remove from manifest.
		manifest := loadManifest(skillsDir)
		delete(manifest.Skills, name)
		_ = saveManifest(skillsDir, manifest)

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
		if err := installEditable(args); err != nil {
			fmt.Fprintln(os.Stderr, "Error:", err)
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
