package pins

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"strings"
	"testing"
)

func TestSkills_CheckTheVersionThisBinaryShips(t *testing.T) {
	for name, check := range map[string]struct {
		files fs.FS
		path  string
		want  string
	}{
		"CLI skill":    {Skill, "SKILL.md", fmt.Sprintf("pins check --skill %d", SkillVersion)},
		"Claude skill": {ClaudePlugin, "skills/pins/SKILL.md", fmt.Sprintf("call `check` with `skill` %d", SkillVersion)},
	} {
		data, err := fs.ReadFile(check.files, check.path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), check.want) {
			t.Errorf("%s does not contain %q: bump the version in every place together", name, check.want)
		}
	}
	if MinSkillVersion > SkillVersion {
		t.Errorf("MinSkillVersion %d is above SkillVersion %d", MinSkillVersion, SkillVersion)
	}
}

func TestClaudePlugin_BundlesItsDotFilesAsValidJSONTemplates(t *testing.T) {
	for _, path := range []string{".claude-plugin/plugin.json", ".mcp.json", "monitors/monitors.json", "hooks/hooks.json"} {
		data, err := fs.ReadFile(ClaudePlugin, path)
		if err != nil {
			t.Fatalf("%s is not bundled: %v", path, err)
		}
		filled := strings.NewReplacer("{{PINS_JSON}}", "/bin/pins", "{{PINS_SHELL_JSON}}", "'/bin/pins'", "{{VERSION}}", "2.0.0").Replace(string(data))
		if !json.Valid([]byte(filled)) {
			t.Errorf("%s is not valid JSON once filled in:\n%s", path, filled)
		}
	}
}
