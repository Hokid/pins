package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/hokid/pins"
)

// sharedSkill is where Codex and Gemini CLI read the pins skill.
func (h *harness) sharedSkill() string {
	return filepath.Join(h.userHome, ".agents", "skills", "pins", "SKILL.md")
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestInstall_WithYesShowsThePlanAndApplies(t *testing.T) {
	h := newHarness(t)

	out := h.ok("install", "--agent", "codex", "--yes")

	for _, want := range []string{
		"pins install for Codex will:",
		"write ~/.agents/skills/pins/SKILL.md",
		"Installed pins for Codex.",
		"Restart Codex to load the rules.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	data, err := os.ReadFile(h.sharedSkill())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "pins check --skill") {
		t.Errorf("installed SKILL.md is not the bundled CLI skill:\n%s", data)
	}
}

func TestInstall_WithoutTerminalOrYesRefusesAndChangesNothing(t *testing.T) {
	h := newHarness(t)

	r := h.run("install", "--agent", "codex")

	if r.code != 1 || !strings.Contains(r.stderr, "--yes") {
		t.Errorf("exit %d, stderr %q, want exit 1 pointing to --yes", r.code, r.stderr)
	}
	if fileExists(h.sharedSkill()) {
		t.Error("install changed files without confirmation")
	}
}

func TestInstall_InTerminalAppliesOnlyOnYes(t *testing.T) {
	h := newHarness(t)
	h.tty = true

	h.stdin = "n\n"
	declined := h.run("install", "--agent", "codex")
	declinedFile := fileExists(h.sharedSkill())
	h.stdin = "y\n"
	accepted := h.run("install", "--agent", "codex")

	if !strings.Contains(declined.stderr, "Apply these changes? [y/N]") || declined.stdout == "" {
		t.Errorf("no plan and prompt: stdout %q, stderr %q", declined.stdout, declined.stderr)
	}
	if declined.code != 0 || !strings.Contains(declined.stdout, "Nothing changed.") || declinedFile {
		t.Errorf("after n: exit %d, stdout %q, skill written: %v", declined.code, declined.stdout, declinedFile)
	}
	if accepted.code != 0 || !fileExists(h.sharedSkill()) {
		t.Errorf("after y: exit %d, skill written: %v", accepted.code, fileExists(h.sharedSkill()))
	}
}

func TestInstall_SecondRunSaysAlreadyInstalled(t *testing.T) {
	h := newHarness(t)
	h.ok("install", "--agent", "codex", "--yes")

	if out := h.ok("install", "--agent", "codex"); out != "Already installed, nothing to change.\n" {
		t.Errorf("stdout = %q", out)
	}
}

func TestInstall_NeedsAKnownAgent(t *testing.T) {
	h := newHarness(t)
	for _, args := range [][]string{{"install"}, {"install", "--agent", "cursor"}, {"uninstall"}} {
		if r := h.run(args...); r.code != 2 {
			t.Errorf("pins %v: exit %d, stderr %q, want exit 2", args, r.code, r.stderr)
		}
	}
}

func TestUninstall_WithYesRemovesWhatInstallAdded(t *testing.T) {
	h := newHarness(t)
	h.ok("install", "--agent", "codex", "--yes")

	out := h.ok("uninstall", "--agent", "codex", "--yes")

	if !strings.Contains(out, "Uninstalled pins for Codex.") {
		t.Errorf("stdout = %q", out)
	}
	if fileExists(h.sharedSkill()) {
		t.Error("skill still installed")
	}
	if again := h.ok("uninstall", "--agent", "codex"); again != "pins is not installed for Codex; nothing to change.\n" {
		t.Errorf("second uninstall said %q", again)
	}
}

func TestUpdate_ReportsNothingInstalledOrUpToDate(t *testing.T) {
	h := newHarness(t)

	before := h.ok("update")
	h.ok("install", "--agent", "codex", "--yes")
	after := h.ok("update")

	if before != "Nothing installed; use pins install --agent <agent>.\n" {
		t.Errorf("update with nothing installed = %q", before)
	}
	if after != "Everything is up to date.\n" {
		t.Errorf("update right after install = %q", after)
	}
}

func TestCheckSkill_ComparesTheSkillWithTheVersionsThisPinsAccepts(t *testing.T) {
	tests := []struct {
		skill   int
		verdict string
		err     []string
	}{
		{5, "ok", nil},
		{4, "ok (skill 5 is available: ask the user to run pins update)", nil},
		{2, "", []string{"outdated (skill 2, this pins needs 3 or newer)", "pins update"}},
		{0, "", []string{"outdated (skill 0, this pins needs 3 or newer)", "pins update"}},
		{6, "", []string{"older than your skill (skill 6, this pins knows up to 5)",
			"https://raw.githubusercontent.com/Hokid/pins/main/install.sh | sh",
			"go install github.com/hokid/pins/cmd/pins@latest"}},
	}
	for _, tt := range tests {
		verdict, err := checkSkill(tt.skill, 3, 5)
		if verdict != tt.verdict || (err != nil) != (tt.err != nil) {
			t.Errorf("skill %d: %q, %v; want %q, error %v", tt.skill, verdict, err, tt.verdict, tt.err != nil)
		}
		for _, want := range tt.err {
			if err != nil && !strings.Contains(err.Error(), want) {
				t.Errorf("skill %d: error %q lacks %q", tt.skill, err, want)
			}
		}
	}
}

func TestCheck_AcceptsTheBundledSkillAndFailsOnAnOlderOne(t *testing.T) {
	current := newHarness(t).run("check", "--skill", strconv.Itoa(pins.SkillVersion))
	old := newHarness(t).run("check", "--skill", strconv.Itoa(pins.MinSkillVersion-1))

	if current.code != 0 || current.stdout != "ok\n" {
		t.Errorf("check with the bundled skill: exit %d, stdout %q; want ok", current.code, current.stdout)
	}
	if old.code != 1 || !strings.Contains(old.stderr, "pins: your pins skill is outdated") {
		t.Errorf("check with an older skill: exit %d, stderr %q; want the outdated error", old.code, old.stderr)
	}
}

func TestCheck_NeedsTheSkillVersion(t *testing.T) {
	if r := newHarness(t).run("check"); r.code != 2 {
		t.Errorf("exit %d, want 2", r.code)
	}
}

func TestVersion_PrintsCLIAndSkillVersions(t *testing.T) {
	out := newHarness(t).ok("version")

	if !strings.HasPrefix(out, "pins ") || !strings.Contains(out, fmt.Sprintf("(skill %d)", pins.SkillVersion)) {
		t.Errorf("version = %q", out)
	}
}
