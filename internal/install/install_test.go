package install

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// skillV is a stand-in for the bundled CLI skill folder.
func skillV(text string) fstest.MapFS {
	return fstest.MapFS{"SKILL.md": {Data: []byte(text)}}
}

// pluginV is a stand-in for the bundled Claude Code plugin templates.
func pluginV(skill string) fstest.MapFS {
	return fstest.MapFS{
		".claude-plugin/plugin.json": {Data: []byte(`{"name":"pins","version":"{{VERSION}}"}`)},
		".mcp.json":                  {Data: []byte(`{"mcpServers":{"pins":{"command":"{{PINS_JSON}}","args":["mcp"]}}}`)},
		"monitors/monitors.json":     {Data: []byte(`[{"name":"watch","command":"{{PINS_SHELL_JSON}} watch"}]`)},
		"skills/pins/SKILL.md":       {Data: []byte(skill)},
	}
}

// fakeClaude stands in for Claude Code's claude command. It records each call and, like the real plugin commands,
// edits settings.json: it registers the marketplace, enables the plugin, and removes both again, leaving empty
// objects behind as Claude Code 2.1.332 does.
type fakeClaude struct {
	home  string
	calls []string
	err   error
	inert bool // records calls without touching settings.json
}

func (f *fakeClaude) run(args ...string) ([]byte, error) {
	if f.err != nil {
		return []byte("claude failed"), f.err
	}
	// The check that claude runs at all isn't one of the plugin commands the tests follow.
	if len(args) == 1 && args[0] == "--version" {
		return []byte("2.1.332 (Claude Code)"), nil
	}
	f.calls = append(f.calls, strings.Join(args, " "))
	if f.inert {
		return nil, nil
	}
	path := filepath.Join(f.home, ".claude", "settings.json")
	data, _, err := readJSON(path)
	if err != nil {
		return nil, err
	}
	original := data
	switch {
	case args[1] == "marketplace" && args[2] == "add":
		data, _ = sjson.SetBytes(data, "extraKnownMarketplaces.pins.source.source", "directory")
		data, _ = sjson.SetBytes(data, "extraKnownMarketplaces.pins.source.path", args[3])
	case args[1] == "install":
		data, _ = sjson.SetBytes(data, `enabledPlugins.pins\@pins`, true)
	case args[1] == "marketplace" && args[2] == "remove":
		// Like the real command, this leaves the objects behind even when they end up empty.
		data, _ = sjson.DeleteBytes(data, `enabledPlugins.pins\@pins`)
		data, _ = sjson.DeleteBytes(data, "extraKnownMarketplaces.pins")
	}
	return nil, writeFileKeepingMode(path, formatLike(data, original))
}

// newInstaller works on a throwaway home with the store in its usual place.
func newInstaller(t *testing.T) (Installer, *fakeClaude) {
	home := t.TempDir()
	claude := &fakeClaude{home: home}
	return Installer{
		Home:    home,
		Root:    filepath.Join(home, ".local", "state", "pins"),
		Skill:   skillV("skill v1"),
		Plugin:  pluginV("plugin skill v1"),
		Exe:     "/opt/pins/bin/pins",
		Version: 1,
		Claude:  claude.run,
	}, claude
}

func (in Installer) path(rel string) string { return filepath.Join(in.Home, rel) }

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// apply plans the operation and applies it.
func apply(t *testing.T, plan func(string) (Plan, error), agent string) Plan {
	t.Helper()
	p, err := plan(agent)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Apply(); err != nil {
		t.Fatal(err)
	}
	return p
}

const userSettings = `{
  "model": "opus",
  "permissions": {
    "allow": [
      "Bash(git status)"
    ]
  }
}
`

func TestInstallClaude_WritesThePluginAndHasClaudeCodeAddIt(t *testing.T) {
	in, claude := newInstaller(t)
	settings := in.path(".claude/settings.json")
	write(t, settings, userSettings)

	apply(t, in.Install, "claude")

	plugin := filepath.Join(in.Root, "claude", "plugins", "pins")
	if got := read(t, filepath.Join(plugin, ".mcp.json")); !strings.Contains(got, `"command":"/opt/pins/bin/pins"`) {
		t.Errorf(".mcp.json = %s, want the binary's path filled in", got)
	}
	if got := read(t, filepath.Join(plugin, "monitors", "monitors.json")); !strings.Contains(got, `"'/opt/pins/bin/pins' watch"`) {
		t.Errorf("monitors.json = %s, want the quoted binary path", got)
	}
	if got := read(t, filepath.Join(plugin, "skills", "pins", "SKILL.md")); got != "plugin skill v1" {
		t.Errorf("plugin skill = %q", got)
	}
	marketplace := filepath.Join(in.Root, "claude")
	want := []string{"plugin marketplace add " + marketplace, "plugin install pins@pins --scope user"}
	if !slices.Equal(claude.calls, want) {
		t.Errorf("ran claude %q, want %q", claude.calls, want)
	}
	after := read(t, settings)
	if got := jsonStrings([]byte(after), "permissions.allow"); !slices.Equal(got, []string{"Bash(git status)", mcpRule}) {
		t.Errorf("permissions.allow = %q, want the user's entry and %s", got, mcpRule)
	}
	if gjson.Get(after, "sandbox").Exists() {
		t.Errorf("install wrote sandbox settings:\n%s", after)
	}
	if _, err := os.Stat(in.path(".claude/skills/pins")); err == nil {
		t.Error("install copied a skill into ~/.claude/skills; the plugin carries it")
	}
}

func TestInstallClaude_KeepsSettingsInClaudeCodesOwnFormat(t *testing.T) {
	in, claude := newInstaller(t)
	claude.inert = true
	settings := in.path(".claude/settings.json")
	write(t, settings, userSettings)

	apply(t, in.Install, "claude")

	want := `{
  "model": "opus",
  "permissions": {
    "allow": [
      "Bash(git status)",
      "mcp__plugin_pins_pins__*"
    ]
  }
}
`
	if got := read(t, settings); got != want {
		t.Errorf("settings.json =\n%s\nwant\n%s", got, want)
	}
}

func TestUninstallClaude_RestoresSettingsByteForByte(t *testing.T) {
	for name, indent := range map[string]string{"2 spaces": "  ", "4 spaces": "    ", "tabs": "\t"} {
		in, _ := newInstaller(t)
		settings := in.path(".claude/settings.json")
		original := strings.ReplaceAll(userSettings, "  ", indent)
		write(t, settings, original)

		apply(t, in.Install, "claude")
		apply(t, in.Uninstall, "claude")

		if got := read(t, settings); got != original {
			t.Errorf("%s: settings.json after install and uninstall =\n%q\nwant\n%q", name, got, original)
		}
	}
}

func TestUninstallClaude_KeepsPluginObjectsTheUserAlreadyHad(t *testing.T) {
	in, _ := newInstaller(t)
	settings := in.path(".claude/settings.json")
	original := `{
  "enabledPlugins": {},
  "model": "opus"
}
`
	write(t, settings, original)

	apply(t, in.Install, "claude")
	apply(t, in.Uninstall, "claude")

	after := read(t, settings)
	if !gjson.Get(after, "enabledPlugins").Exists() {
		t.Errorf("uninstall dropped enabledPlugins, which the user had before:\n%s", after)
	}
	if gjson.Get(after, "extraKnownMarketplaces").Exists() {
		t.Errorf("uninstall left extraKnownMarketplaces, which only pins caused:\n%s", after)
	}
}

func TestInstall_SecondRunHasNothingToDo(t *testing.T) {
	for _, agent := range Agents {
		in, _ := newInstaller(t)
		apply(t, in.Install, agent)

		p, err := in.Install(agent)

		if err != nil {
			t.Fatal(err)
		}
		if len(p.Steps) != 0 {
			t.Errorf("%s: second install plans %d steps, first: %q", agent, len(p.Steps), p.Steps[0].Summary)
		}
	}
}

func TestInstallClaude_CreatesAMissingSettingsFile(t *testing.T) {
	in, claude := newInstaller(t)
	claude.inert = true

	apply(t, in.Install, "claude")

	after := read(t, in.path(".claude/settings.json"))
	if got := jsonStrings([]byte(after), "permissions.allow"); !slices.Equal(got, []string{mcpRule}) {
		t.Errorf("permissions.allow = %q", got)
	}
	if !strings.Contains(after, "\n") {
		t.Errorf("new settings.json is not pretty-printed: %q", after)
	}
}

func TestInstallClaude_RefusesInvalidSettingsAndLeavesThemAlone(t *testing.T) {
	in, claude := newInstaller(t)
	settings := in.path(".claude/settings.json")
	write(t, settings, `{"model": "opus",}`)

	_, err := in.Install("claude")

	if err == nil || !strings.Contains(err.Error(), "not valid JSON") {
		t.Errorf("Install error = %v, want one about invalid JSON", err)
	}
	if got := read(t, settings); got != `{"model": "opus",}` {
		t.Errorf("settings.json changed to %q", got)
	}
	if len(claude.calls) != 0 {
		t.Errorf("ran claude %q before refusing", claude.calls)
	}
}

func TestInstallClaude_RefusesBeforeWritingAnythingWhenTheClaudeCommandIsMissing(t *testing.T) {
	in, claude := newInstaller(t)
	claude.err = exec.ErrNotFound

	_, err := in.Install("claude")

	if err == nil || !strings.Contains(err.Error(), "isn't on PATH") {
		t.Errorf("Install error = %v, want one saying claude isn't on PATH", err)
	}
	if exists(in.Root) {
		t.Errorf("%s was created though nothing could be installed", in.Root)
	}
}

func TestUninstallClaude_RefusesBeforeChangingAnythingWhenTheClaudeCommandIsMissing(t *testing.T) {
	in, claude := newInstaller(t)
	apply(t, in.Install, "claude")
	before, _ := os.ReadFile(in.claudeSettingsPath())
	claude.err = exec.ErrNotFound

	_, err := in.Uninstall("claude")
	after, _ := os.ReadFile(in.claudeSettingsPath())

	if err == nil || !strings.Contains(err.Error(), "isn't on PATH") {
		t.Errorf("Uninstall error = %v, want one saying claude isn't on PATH", err)
	}
	if string(after) != string(before) || !exists(in.marketplaceDir()) {
		t.Error("uninstall changed settings.json or removed the plugin though claude couldn't run")
	}
}

func TestInstallCodex_WritesSkillAndRulesAndAsksForARestart(t *testing.T) {
	in, _ := newInstaller(t)

	p := apply(t, in.Install, "codex")

	if got := read(t, in.path(".agents/skills/pins/SKILL.md")); got != "skill v1" {
		t.Errorf("SKILL.md = %q", got)
	}
	rules := read(t, in.path(".codex/rules/pins.rules"))
	for _, want := range []string{
		`prefix_rule(pattern=["pins", ["new", "add", "edit", "ls", "resolve", "check", "pane"]], decision="allow"`,
		`prefix_rule(pattern=["pins", "purge"], decision="prompt"`,
	} {
		if !strings.Contains(rules, want) {
			t.Errorf("pins.rules lacks %s:\n%s", want, rules)
		}
	}
	if !slices.ContainsFunc(p.Notes, func(n string) bool { return strings.Contains(n, "Restart Codex") }) {
		t.Errorf("notes %q don't ask to restart Codex", p.Notes)
	}
}

func TestInstallGemini_WritesOnlyTheSkillAndExplainsTheSandbox(t *testing.T) {
	in, _ := newInstaller(t)

	p := apply(t, in.Install, "gemini")

	if got := read(t, in.path(".agents/skills/pins/SKILL.md")); got != "skill v1" {
		t.Errorf("SKILL.md = %q", got)
	}
	if exists(in.path(".gemini/settings.json")) {
		t.Error("install edited Gemini's settings")
	}
	notes := strings.Join(p.Notes, "\n")
	for _, want := range []string{"sandbox", "tools.sandboxAllowedPaths", in.Root} {
		if !strings.Contains(notes, want) {
			t.Errorf("notes lack %q:\n%s", want, notes)
		}
	}
}

func TestUninstallClaude_RemovesThePluginAndClaudeCodesCachedCopy(t *testing.T) {
	in, claude := newInstaller(t)
	settings := in.path(".claude/settings.json")
	write(t, settings, userSettings)
	apply(t, in.Install, "claude")
	cache := in.path(".claude/plugins/cache/pins/pins/2.0.0/.mcp.json")
	write(t, cache, "{}")

	apply(t, in.Uninstall, "claude")

	if !slices.Contains(claude.calls, "plugin marketplace remove pins") {
		t.Errorf("ran claude %q, want the marketplace removed", claude.calls)
	}
	for _, gone := range []string{filepath.Join(in.Root, "claude"), in.path(".claude/plugins/cache/pins")} {
		if exists(gone) {
			t.Errorf("%s still there", gone)
		}
	}
	after := read(t, settings)
	if got := jsonStrings([]byte(after), "permissions.allow"); !slices.Equal(got, []string{"Bash(git status)"}) {
		t.Errorf("permissions.allow = %q, want only the user's entry", got)
	}
	if again, _ := in.Install("claude"); len(again.Steps) == 0 {
		t.Error("install after uninstall has nothing to do: the record still lists claude")
	}
}

func TestUninstall_KeepsTheSharedSkillUntilTheLastAgentUsingItGoes(t *testing.T) {
	in, _ := newInstaller(t)
	apply(t, in.Install, "codex")
	apply(t, in.Install, "gemini")
	skill := in.path(".agents/skills/pins/SKILL.md")

	apply(t, in.Uninstall, "codex")
	afterCodex := exists(skill)
	apply(t, in.Uninstall, "gemini")

	if exists(in.path(".codex/rules/pins.rules")) {
		t.Error("Codex rules still there")
	}
	if !afterCodex {
		t.Error("uninstalling Codex removed the skill Gemini still uses")
	}
	if exists(skill) {
		t.Error("skill still there after uninstalling the last agent")
	}
}

func TestUninstall_WhenNotInstalledHasNothingToDo(t *testing.T) {
	for _, agent := range Agents {
		in, _ := newInstaller(t)
		p, err := in.Uninstall(agent)
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Steps) != 0 {
			t.Errorf("%s: uninstall plans %q", agent, p.Steps[0].Summary)
		}
	}
}

// upgraded is the same setup after a new pins binary, with changed skills, was installed somewhere else.
func upgraded(in Installer) Installer {
	in.Skill = skillV("skill v2")
	in.Plugin = pluginV("plugin skill v2")
	in.Exe = "/usr/local/bin/pins"
	in.Version = 2
	return in
}

func TestUpdate_RefreshesEveryInstalledAgent(t *testing.T) {
	in, _ := newInstaller(t)
	for _, a := range []string{"claude", "codex", "gemini"} {
		apply(t, in.Install, a)
	}
	in = upgraded(in)
	before, err := in.Outdated()
	if err != nil {
		t.Fatal(err)
	}

	p, err := in.Update()
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Apply(); err != nil {
		t.Fatal(err)
	}
	after, _ := in.Outdated()

	if want := []string{"Claude Code", "Codex", "Gemini CLI"}; !slices.Equal(before, want) {
		t.Errorf("Outdated() before update = %q, want %q", before, want)
	}
	plugin := filepath.Join(in.Root, "claude", "plugins", "pins")
	if got := read(t, filepath.Join(plugin, "skills", "pins", "SKILL.md")); got != "plugin skill v2" {
		t.Errorf("plugin skill = %q after update", got)
	}
	if got := read(t, filepath.Join(plugin, ".mcp.json")); !strings.Contains(got, "/usr/local/bin/pins") {
		t.Errorf(".mcp.json = %s after update, want the new binary's path", got)
	}
	if got := read(t, in.path(".agents/skills/pins/SKILL.md")); got != "skill v2" {
		t.Errorf("shared skill = %q after update", got)
	}
	if len(after) != 0 {
		t.Errorf("Outdated() after update = %q", after)
	}
	var summaries []string
	for _, s := range p.Steps {
		if slices.Contains(summaries, s.Summary) {
			t.Errorf("update repeats step %q", s.Summary)
		}
		summaries = append(summaries, s.Summary)
	}
}

func TestUpdate_WithNothingInstalledHasNothingToDo(t *testing.T) {
	in, _ := newInstaller(t)

	installed, err := in.Installed()
	if err != nil {
		t.Fatal(err)
	}
	p, err := in.Update()
	if err != nil {
		t.Fatal(err)
	}

	if len(installed) != 0 || len(p.Steps) != 0 {
		t.Errorf("Installed() = %q, update steps = %d; want none", installed, len(p.Steps))
	}
}

func TestInstall_RejectsAnUnknownAgent(t *testing.T) {
	in, _ := newInstaller(t)
	if _, err := in.Install("cursor"); !errors.Is(err, ErrUnknownAgent) {
		t.Errorf("Install(cursor) error = %v, want ErrUnknownAgent", err)
	}
}
