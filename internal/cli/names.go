package cli

import (
	"path"
	"strings"
)

// programNames are the names the app shows programs by (programs.go in
// Lex), by the names of their processes: the command line takes and
// prints the same in lex-server, which has no app. A test of the app's
// keeps the two the same.
var programNames = map[string]string{
	"btop":      "Activity",
	"bun":       "Bun",
	"cargo":     "Cargo",
	"claude":    "Claude Code",
	"codex":     "Codex",
	"deno":      "Deno",
	"docker":    "Docker",
	"emacs":     "Emacs",
	"git":       "Git",
	"go":        "Go",
	"htop":      "Activity",
	"hx":        "Helix",
	"ipython":   "Python",
	"irb":       "Ruby",
	"kotlin":    "Kotlin",
	"lazygit":   "Git Changes",
	"less":      "Pager",
	"lua":       "Lua",
	"make":      "Make",
	"man":       "Pager",
	"mosh":      "Mosh",
	"mysql":     "MySQL",
	"node":      "Node",
	"npm":       "npm",
	"nvim":      "Neovim",
	"php":       "PHP",
	"pnpm":      "pnpm",
	"psql":      "PostgreSQL",
	"python":    "Python",
	"python3":   "Python",
	"redis-cli": "Redis",
	"ruby":      "Ruby",
	"rustc":     "Rust",
	"ssh":       "SSH",
	"swift":     "Swift",
	"tig":       "Git Log",
	"tmux":      "tmux",
	"top":       "Activity",
	"vi":        "Vim",
	"view":      "Vim",
	"vim":       "Vim",
	"yarn":      "Yarn",
}

// ProgramName is the name a pane's program goes by, as the app shows it:
// "Claude Code" for claude, and any other program by its own name.
func ProgramName(program string) string {
	if program == "" {
		return "" // of a pane whose program exited
	}
	name := strings.TrimPrefix(path.Base(program), "-")
	if n, ok := programNames[strings.ToLower(name)]; ok {
		return n
	}
	return name
}
