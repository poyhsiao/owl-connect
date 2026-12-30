package structure

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestShortcutCommentsCarryUpgradeCondition enforces the ponytail shortcut
// format: "shortcut: <the limit>, <when to upgrade>".
func TestShortcutCommentsCarryUpgradeCondition(t *testing.T) {
	const repoRoot = "../.."
	out, err := exec.Command("git", "-C", repoRoot, "ls-files", "-co", "--exclude-standard", "--", "*.go").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range strings.Fields(string(out)) {
		if strings.HasPrefix(name, ".agents/") || strings.HasPrefix(name, ".claude/") ||
			strings.HasPrefix(name, ".codex/") || strings.HasPrefix(name, ".cursor/") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(repoRoot, name))
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(string(data), "\n")
		for i, line := range lines {
			trimmed := strings.TrimSpace(line)
			idx := strings.Index(trimmed, "shortcut:")
			if idx < 0 || !strings.HasPrefix(trimmed, "//") {
				continue
			}
			block := []string{strings.TrimSpace(strings.TrimPrefix(trimmed, "//"))}
			for j := i + 1; j < len(lines); j++ {
				next := strings.TrimSpace(lines[j])
				if !strings.HasPrefix(next, "//") {
					break
				}
				block = append(block, strings.TrimSpace(strings.TrimPrefix(next, "//")))
			}
			text := strings.Join(block, " ")
			body := strings.TrimSpace(text[strings.Index(text, "shortcut:")+len("shortcut:"):])
			limit, upgrade, ok := strings.Cut(body, ",")
			if !ok || strings.TrimSpace(limit) == "" || strings.TrimSpace(upgrade) == "" {
				t.Errorf("%s:%d: shortcut comment must use 'shortcut: <the limit>, <when to upgrade>'", name, i+1)
			}
		}
	}
}
