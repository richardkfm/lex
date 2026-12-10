package remote

import (
	"bufio"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// ConfigHosts returns the hosts ~/.ssh/config names, and the files it
// includes, in their order: those of Host lines without a pattern, for
// the app to suggest.
func ConfigHosts() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	var hosts []string
	seen := map[string]bool{}
	readConfig(filepath.Join(home, ".ssh", "config"), filepath.Join(home, ".ssh"), &hosts, seen, 0)
	return hosts
}

// readConfig adds the hosts of one config file; depth bounds Includes
// that include each other.
func readConfig(path, sshDir string, hosts *[]string, seen map[string]bool, depth int) {
	if depth > 8 {
		return
	}
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		key, args := configLine(sc.Text())
		switch key {
		case "host":
			for _, h := range args {
				if !strings.ContainsAny(h, "*?!") && !seen[h] {
					seen[h] = true
					*hosts = append(*hosts, h)
				}
			}
		case "include":
			for _, pat := range args {
				if strings.HasPrefix(pat, "~/") {
					pat = filepath.Join(filepath.Dir(sshDir), pat[2:])
				} else if !filepath.IsAbs(pat) {
					pat = filepath.Join(sshDir, pat)
				}
				matches, _ := filepath.Glob(pat)
				slices.Sort(matches)
				for _, m := range matches {
					readConfig(m, sshDir, hosts, seen, depth+1)
				}
			}
		}
	}
}

// configLine splits a line of ssh_config into its keyword, lower case,
// and its arguments: "Host a b", "Host=a", quoted arguments.
func configLine(line string) (string, []string) {
	line = strings.TrimSpace(line)
	if line == "" || line[0] == '#' {
		return "", nil
	}
	key, rest := line, ""
	if k, r, ok := strings.Cut(line, "="); ok && !strings.ContainsAny(strings.TrimSpace(k), " \t") {
		key, rest = strings.TrimSpace(k), r
	} else if i := strings.IndexAny(line, " \t"); i >= 0 {
		key, rest = line[:i], strings.TrimLeft(strings.TrimSpace(line[i:]), "=")
	}
	var args []string
	for rest = strings.TrimSpace(rest); rest != ""; rest = strings.TrimSpace(rest) {
		if rest[0] == '"' {
			end := strings.IndexByte(rest[1:], '"')
			if end < 0 {
				args = append(args, rest[1:])
				break
			}
			args = append(args, rest[1:end+1])
			rest = rest[end+2:]
			continue
		}
		i := strings.IndexAny(rest, " \t")
		if i < 0 {
			args = append(args, rest)
			break
		}
		args = append(args, rest[:i])
		rest = rest[i:]
	}
	return strings.ToLower(key), args
}
