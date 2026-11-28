package install

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"

	"github.com/hokid/pins/internal/shell"
)

// Claude Code gets pins as a plugin from a local marketplace in the store. Claude Code reads the plugin in place and
// starts its MCP server and monitor outside the sandbox, so pins needs no sandbox settings; the one settings entry
// pins writes itself is the permission rule for the plugin's tools.

// mcpRule allows the plugin's MCP tools (server "pins" in plugin "pins") without a prompt.
const mcpRule = "mcp__plugin_pins_pins__*"

const marketplaceJSON = `{
  "name": "pins",
  "description": "Written by pins install; removed by pins uninstall.",
  "owner": { "name": "pins" },
  "plugins": [
    {
      "name": "pins",
      "source": "./plugins/pins",
      "description": "Pin questions, approvals and notes into the pins TUI, and hear when the user resolves them."
    }
  ]
}
`

func (in Installer) claudeSettingsPath() string {
	return filepath.Join(in.Home, ".claude", "settings.json")
}

func (in Installer) marketplaceDir() string { return filepath.Join(in.Root, "claude") }

func (in Installer) claudeCacheDir() string {
	return filepath.Join(in.Home, ".claude", "plugins", "cache", "pins")
}

// pluginFiles renders the marketplace and plugin files as they belong on disk, keyed by path.
func (in Installer) pluginFiles() (map[string][]byte, error) {
	fill := strings.NewReplacer(
		"{{PINS_JSON}}", jsonString(in.Exe),
		// Claude Code runs monitor commands through a shell.
		"{{PINS_SHELL_JSON}}", jsonString(shell.Quote(in.Exe)),
		"{{VERSION}}", fmt.Sprintf("%d.0.0", in.Version),
	)
	files := map[string][]byte{
		filepath.Join(in.marketplaceDir(), ".claude-plugin", "marketplace.json"): []byte(marketplaceJSON),
	}
	plugin := filepath.Join(in.marketplaceDir(), "plugins", "pins")
	err := fs.WalkDir(in.Plugin, ".", func(rel string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(in.Plugin, rel)
		if err != nil {
			return err
		}
		files[filepath.Join(plugin, rel)] = []byte(fill.Replace(string(data)))
		return nil
	})
	return files, err
}

// pluginStep writes the plugin files that are missing or differ, or returns nil when all are in place.
func (in Installer) pluginStep() (*Step, error) {
	files, err := in.pluginFiles()
	if err != nil {
		return nil, err
	}
	var changed []string
	for path, want := range files {
		if have, err := os.ReadFile(path); err != nil || !bytes.Equal(have, want) {
			changed = append(changed, path)
		}
	}
	if len(changed) == 0 {
		return nil, nil
	}
	slices.Sort(changed)
	details := make([]string, len(changed))
	for i, path := range changed {
		details[i], _ = filepath.Rel(in.marketplaceDir(), path)
	}
	return &Step{
		Summary: "write the pins plugin for Claude Code to " + in.tilde(in.marketplaceDir()),
		Details: details,
		apply: func() error {
			for _, path := range changed {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					return err
				}
				if err := writeFileAtomic(path, files[path], 0o644); err != nil {
					return err
				}
			}
			return nil
		},
	}, nil
}

// pluginSteps writes the plugin, which holds Claude Code's skill, where it is missing or differs.
func (in Installer) pluginSteps() ([]Step, error) {
	step, err := in.pluginStep()
	if step == nil || err != nil {
		return nil, err
	}
	return []Step{*step}, nil
}

func (in Installer) installClaude(p *Plan) error {
	steps, err := in.claudeInstallSteps()
	p.Steps = append(p.Steps, steps...)
	return err
}

func (in Installer) uninstallClaude(p *Plan) error {
	steps, err := in.claudeUninstallSteps()
	p.Steps = append(p.Steps, steps...)
	return err
}

// claudeInstallSteps registers the plugin with Claude Code and allows its tools; the plugin itself is written by
// pluginSteps before them.
func (in Installer) claudeInstallSteps() ([]Step, error) {
	settings, _, err := readJSON(in.claudeSettingsPath())
	if err != nil {
		return nil, err
	}
	var steps []Step
	settingsFile := in.tilde(in.claudeSettingsPath())
	if !gjson.GetBytes(settings, "extraKnownMarketplaces.pins").Exists() {
		add := in.claudeStep(
			"Claude Code adds the pins marketplace to extraKnownMarketplaces in "+settingsFile,
			"plugin", "marketplace", "add", in.marketplaceDir())
		run := add.apply
		add.apply = func() error {
			if err := in.noteClaudeAdded(); err != nil {
				return err
			}
			return run()
		}
		steps = append(steps, add)
	}
	if !gjson.GetBytes(settings, `enabledPlugins.pins\@pins`).Bool() {
		steps = append(steps, in.claudeStep(
			"Claude Code adds pins@pins to enabledPlugins in "+settingsFile,
			"plugin", "install", "pins@pins", "--scope", "user"))
	}
	if !slices.Contains(jsonStrings(settings, "permissions.allow"), mcpRule) {
		steps = append(steps, in.ruleStep(true))
	}
	return steps, in.claudeRunsFor(steps)
}

func (in Installer) claudeUninstallSteps() ([]Step, error) {
	settings, _, err := readJSON(in.claudeSettingsPath())
	if err != nil {
		return nil, err
	}
	var steps []Step
	if gjson.GetBytes(settings, "extraKnownMarketplaces.pins").Exists() {
		steps = append(steps, in.claudeStep(
			"Claude Code uninstalls the plugin and removes its two entries from "+in.tilde(in.claudeSettingsPath()),
			"plugin", "marketplace", "remove", "pins"))
	}
	r, err := in.readRecord()
	if err != nil {
		return nil, err
	}
	if slices.Contains(jsonStrings(settings, "permissions.allow"), mcpRule) || len(r.ClaudeAdded) > 0 {
		steps = append(steps, in.ruleStep(false, r.ClaudeAdded...))
	}
	for _, dir := range []string{in.marketplaceDir(), in.claudeCacheDir()} {
		if exists(dir) {
			steps = append(steps, Step{
				Summary: "remove " + in.tilde(dir),
				apply:   func() error { return os.RemoveAll(dir) },
			})
		}
	}
	return steps, in.claudeRunsFor(steps)
}

// claudeRunsFor fails when steps run claude and the command can't be found, so the plan is refused before any step
// writes something a half-done install would leave behind.
func (in Installer) claudeRunsFor(steps []Step) error {
	if !slices.ContainsFunc(steps, func(s Step) bool { return s.runsClaude }) {
		return nil
	}
	if err := in.runClaude("--version"); errors.Is(err, errClaudeMissing) {
		return err
	}
	return nil
}

var errClaudeMissing = errors.New("Claude Code's claude command isn't on PATH: run this from a shell where claude works")

// claudeStep runs one claude command, which edits Claude Code's own settings.
func (in Installer) claudeStep(detail string, args ...string) Step {
	shown := slices.Clone(args)
	for i, a := range shown {
		shown[i] = in.tilde(a)
	}
	return Step{
		Summary:    "run claude " + strings.Join(shown, " "),
		Details:    []string{detail},
		apply:      func() error { return in.runClaude(args...) },
		runsClaude: true,
	}
}

func (in Installer) runClaude(args ...string) error {
	if in.Claude == nil {
		return errors.New("can't run Claude Code's claude command from here")
	}
	out, err := in.Claude(args...)
	if errors.Is(err, exec.ErrNotFound) {
		return errClaudeMissing
	}
	if err != nil {
		return fmt.Errorf("claude %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

// claudeObjects are the settings.json objects Claude Code's plugin commands create.
var claudeObjects = []string{"enabledPlugins", "extraKnownMarketplaces"}

// noteClaudeAdded records which of claudeObjects don't exist yet, just before Claude Code creates them.
func (in Installer) noteClaudeAdded() error {
	settings, _, err := readJSON(in.claudeSettingsPath())
	if err != nil {
		return err
	}
	r, err := in.readRecord()
	if err != nil {
		return err
	}
	r.ClaudeAdded = nil
	for _, key := range claudeObjects {
		if !gjson.GetBytes(settings, key).Exists() {
			r.ClaudeAdded = append(r.ClaudeAdded, key)
		}
	}
	return in.writeRecord(r)
}

// ruleStep adds or removes the MCP tools' allow rule; on removal it also drops the given objects if Claude Code
// left them empty. The edit is made when the step runs, not when it is planned, because the claude commands before
// it rewrite settings.json too.
func (in Installer) ruleStep(add bool, dropIfEmpty ...string) Step {
	path := in.claudeSettingsPath()
	details := []string{"add " + mcpRule + " to permissions.allow, so the pins tools run without asking"}
	if !add {
		details = []string{"remove " + mcpRule + " from permissions.allow"}
		if len(dropIfEmpty) > 0 {
			details = append(details, "remove "+strings.Join(dropIfEmpty, " and ")+" if Claude Code left them empty")
		}
	}
	return Step{
		Summary: "update " + in.tilde(path),
		Details: details,
		apply: func() error {
			data, _, err := readJSON(path)
			if err != nil {
				return err
			}
			original := data
			if add {
				if slices.Contains(jsonStrings(data, "permissions.allow"), mcpRule) {
					return nil
				}
				data, err = sjson.SetBytes(data, "permissions.allow.-1", mcpRule)
			} else {
				for {
					i := slices.Index(jsonStrings(data, "permissions.allow"), mcpRule)
					if i < 0 {
						break
					}
					if data, err = sjson.DeleteBytes(data, fmt.Sprintf("permissions.allow.%d", i)); err != nil {
						return err
					}
				}
				if data, err = pruneEmpty(data, "permissions.allow"); err != nil {
					return err
				}
				for _, key := range dropIfEmpty {
					if v := gjson.GetBytes(data, key); v.IsObject() && len(v.Map()) == 0 {
						if data, err = sjson.DeleteBytes(data, key); err != nil {
							return err
						}
					}
				}
			}
			if err != nil {
				return err
			}
			if err := writeFileKeepingMode(path, formatLike(data, original)); err != nil {
				return err
			}
			if len(dropIfEmpty) == 0 {
				return nil
			}
			// Dealt with, so a later install records afresh which objects Claude Code creates.
			r, err := in.readRecord()
			if err != nil {
				return err
			}
			r.ClaudeAdded = nil
			return in.writeRecord(r)
		},
	}
}

// jsonString escapes s for use inside a JSON string literal.
func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b[1 : len(b)-1])
}
