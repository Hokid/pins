// Package install installs pins into agents: the Claude Code plugin, or the CLI skill and the permissions that let
// an agent run pins.
package install

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/tidwall/pretty"
	"github.com/tidwall/sjson"
)

// Installer plans changes to one user's agent setup.
type Installer struct {
	Home    string // the user's home directory
	Root    string // the pins store
	Skill   fs.FS  // the CLI skill folder, for Codex and Gemini CLI
	Plugin  fs.FS  // the Claude Code plugin's templates
	Exe     string // absolute path of the pins binary the plugin starts
	Version int    // the bundled skills' version, which the plugin's version follows
	// Claude runs Claude Code's claude command and returns its output.
	Claude func(args ...string) ([]byte, error)
}

// Plan is a list of changes, shown to the user before any is made.
type Plan struct {
	Agent string // human-readable agent name
	Steps []Step
	Notes []string // printed after applying
}

// Step is one change, with a summary and optional detail lines.
type Step struct {
	Summary    string
	Details    []string
	apply      func() error
	key        string // what the step writes, when another agent's plan can write it too; a plan holds it once
	runsClaude bool   // the step runs Claude Code's claude command
}

// Apply makes the plan's changes in order.
func (p Plan) Apply() error {
	for _, s := range p.Steps {
		if err := s.apply(); err != nil {
			return fmt.Errorf("%s: %w", s.Summary, err)
		}
	}
	return nil
}

// agent is one agent pins installs into: its names, where its skill goes, and the changes only it needs.
type agent struct {
	name     string // the value of --agent
	title    string
	skillDir string // relative to the home directory; empty for Claude Code, whose skill comes with the plugin
	// skill plans writing the agent's skill where it is missing or differs from this binary's.
	skill func(in Installer) ([]Step, error)
	// install and uninstall add the agent's own steps and notes to a plan.
	install, uninstall func(in Installer, p *Plan) error
}

// cliSkillDir is where Codex and Gemini CLI both read the CLI skill, relative to the home directory.
const cliSkillDir = ".agents/skills/pins"

var agents = []agent{
	{
		name: "claude", title: "Claude Code",
		skill: Installer.pluginSteps, install: Installer.installClaude, uninstall: Installer.uninstallClaude,
	},
	{
		name: "codex", title: "Codex", skillDir: cliSkillDir,
		skill: Installer.cliSkillSteps, install: Installer.installCodex, uninstall: Installer.uninstallCodex,
	},
	{
		name: "gemini", title: "Gemini CLI", skillDir: cliSkillDir,
		skill: Installer.cliSkillSteps, install: Installer.installGemini, uninstall: Installer.uninstallGemini,
	},
}

// Agents lists the agent names install accepts.
var Agents = func() []string {
	names := make([]string, len(agents))
	for i, a := range agents {
		names[i] = a.name
	}
	return names
}()

// ErrUnknownAgent means install was given an agent name it doesn't support.
var ErrUnknownAgent = errors.New("unknown agent")

func lookup(name string) (agent, error) {
	i := slices.IndexFunc(agents, func(a agent) bool { return a.name == name })
	if i < 0 {
		return agent{}, fmt.Errorf("%w %q; use one of: %s", ErrUnknownAgent, name, strings.Join(Agents, ", "))
	}
	return agents[i], nil
}

// Install plans installing pins for the named agent. Steps already in place are left out.
func (in Installer) Install(name string) (Plan, error) {
	a, err := lookup(name)
	if err != nil {
		return Plan{}, err
	}
	p := Plan{Agent: a.title}
	// First, since the Claude Code plugin is written into the store.
	if !exists(in.Root) {
		p.Steps = append(p.Steps, Step{
			Summary: "create the pins data directory " + in.tilde(in.Root),
			apply:   func() error { return os.MkdirAll(in.Root, 0o700) },
			key:     in.Root,
		})
	}
	skill, err := a.skill(in)
	if err != nil {
		return Plan{}, err
	}
	p.Steps = append(p.Steps, skill...)
	if err := a.install(in, &p); err != nil {
		return Plan{}, err
	}
	if step, err := in.recordStep(a, true); err != nil {
		return Plan{}, err
	} else if step != nil {
		p.Steps = append(p.Steps, *step)
	}
	return p, nil
}

func (in Installer) cliSkillSteps() ([]Step, error) { return in.skillSteps(cliSkillDir) }

func (in Installer) installCodex(p *Plan) error {
	if step := in.codexRulesStep(); step != nil {
		p.Steps = append(p.Steps, *step)
		p.Notes = append(p.Notes, "Restart Codex to load the rules.")
	}
	return nil
}

func (in Installer) uninstallCodex(p *Plan) error {
	if path := in.codexRulesPath(); exists(path) {
		p.Steps = append(p.Steps, Step{
			Summary: "remove " + in.tilde(path),
			apply:   func() error { return os.Remove(path) },
		})
		p.Notes = append(p.Notes, "Restart Codex to drop the rules.")
	}
	return nil
}

func (in Installer) installGemini(p *Plan) error {
	p.Notes = append(p.Notes,
		"Gemini CLI runs commands outside a sandbox by default, so pins works as is.",
		fmt.Sprintf("If you turn its sandbox on: on macOS (Seatbelt), add %s to tools.sandboxAllowedPaths "+
			"in ~/.gemini/settings.json; its Docker sandbox can't run pins at all.", in.Root))
	return nil
}

// uninstallGemini adds nothing: pins changes no Gemini CLI setting, and the skill folder is removed with the rest.
func (in Installer) uninstallGemini(*Plan) error { return nil }

// Installed lists the agents pins is installed for, in install order.
func (in Installer) Installed() ([]string, error) {
	r, err := in.readRecord()
	return r.Agents, err
}

// Update plans bringing every installed agent up to date with this binary: the same steps Install would take,
// each listed once even when agents share a skill folder.
func (in Installer) Update() (Plan, error) {
	installed, err := in.Installed()
	if err != nil {
		return Plan{}, err
	}
	var p Plan
	var titles []string
	for _, name := range installed {
		ip, err := in.Install(name)
		if err != nil {
			return Plan{}, err
		}
		titles = append(titles, ip.Agent)
		for _, s := range ip.Steps {
			if s.key == "" || !slices.ContainsFunc(p.Steps, func(have Step) bool { return have.key == s.key }) {
				p.Steps = append(p.Steps, s)
			}
		}
		if len(ip.Steps) > 0 {
			p.Notes = append(p.Notes, ip.Notes...)
		}
	}
	p.Agent = strings.Join(titles, ", ")
	return p, nil
}

// Outdated lists the installed agents whose skill differs from the one in this binary.
func (in Installer) Outdated() ([]string, error) {
	installed, err := in.Installed()
	if err != nil {
		return nil, err
	}
	var out []string
	for _, name := range installed {
		a, err := lookup(name)
		if err != nil {
			return nil, err
		}
		steps, err := a.skill(in)
		if err != nil {
			return nil, err
		}
		if len(steps) > 0 {
			out = append(out, a.title)
		}
	}
	return out, nil
}

// Uninstall plans removing what Install added for the named agent. A skill folder another installed agent also
// reads is kept.
func (in Installer) Uninstall(name string) (Plan, error) {
	a, err := lookup(name)
	if err != nil {
		return Plan{}, err
	}
	p := Plan{Agent: a.title}
	r, err := in.readRecord()
	if err != nil {
		return Plan{}, err
	}
	shared := slices.ContainsFunc(r.Agents, func(name string) bool {
		other, err := lookup(name)
		return err == nil && other.name != a.name && other.skillDir == a.skillDir
	})
	if dir := filepath.Join(in.Home, a.skillDir); a.skillDir != "" && exists(dir) && !shared {
		p.Steps = append(p.Steps, Step{
			Summary: "remove " + in.tilde(dir),
			apply:   func() error { return os.RemoveAll(dir) },
		})
	}
	if err := a.uninstall(in, &p); err != nil {
		return Plan{}, err
	}
	if step, err := in.recordStep(a, false); err != nil {
		return Plan{}, err
	} else if step != nil {
		p.Steps = append(p.Steps, *step)
	}
	return p, nil
}

// skillSteps writes every file of the skill whose installed copy is missing or different.
func (in Installer) skillSteps(dir string) ([]Step, error) {
	var steps []Step
	err := fs.WalkDir(in.Skill, ".", func(rel string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		want, err := fs.ReadFile(in.Skill, rel)
		if err != nil {
			return err
		}
		dst := filepath.Join(in.Home, dir, rel)
		if have, err := os.ReadFile(dst); err == nil && bytes.Equal(have, want) {
			return nil
		}
		steps = append(steps, Step{
			Summary: "write " + in.tilde(dst),
			apply: func() error {
				if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
					return err
				}
				return writeFileAtomic(dst, want, 0o644)
			},
			key: dst,
		})
		return nil
	})
	return steps, err
}

// codexAllowed are the pins commands Codex may run outside its sandbox without asking.
var codexAllowed = []string{"new", "add", "edit", "ls", "resolve", "check", "pane"}

// codexRules lets Codex run pins outside its sandbox without asking, except purge. An allow rule is what makes
// Codex skip the sandbox; Codex loads every *.rules file in ~/.codex/rules at startup.
var codexRules = `# Written by 'pins install --agent codex'; removed by 'pins uninstall --agent codex'.
prefix_rule(pattern=["pins", ["` + strings.Join(codexAllowed, `", "`) + `"]], decision="allow", justification="pins keeps its data directory outside the workspace and drives tmux")
prefix_rule(pattern=["pins", "purge"], decision="prompt", justification="deletes every pins session")
`

func (in Installer) codexRulesPath() string {
	return filepath.Join(in.Home, ".codex", "rules", "pins.rules")
}

func (in Installer) codexRulesStep() *Step {
	path := in.codexRulesPath()
	if have, err := os.ReadFile(path); err == nil && string(have) == codexRules {
		return nil
	}
	return &Step{
		Summary: "write " + in.tilde(path),
		Details: []string{"allow pins " + strings.Join(codexAllowed, "/") + " outside the sandbox; pins purge asks first"},
		apply:   func() error { return writeFileKeepingMode(path, []byte(codexRules)) },
	}
}

// pruneEmpty deletes the array at path once our removals left it empty, and its parent object if that is empty
// too, so an install followed by an uninstall leaves no trace.
func pruneEmpty(data []byte, path string) ([]byte, error) {
	if v := gjson.GetBytes(data, path); !v.IsArray() || len(v.Array()) > 0 {
		return data, nil
	}
	data, err := sjson.DeleteBytes(data, path)
	if err != nil {
		return nil, err
	}
	parent, _, ok := strings.Cut(path, ".")
	if v := gjson.GetBytes(data, parent); ok && v.IsObject() && len(v.Map()) == 0 {
		return sjson.DeleteBytes(data, parent)
	}
	return data, nil
}

// formatLike lays edited JSON out the way Claude Code writes settings.json (one array item per line), indented like
// the original file. Key order is kept, so a file already in that format changes only where pins edited it.
func formatLike(data, original []byte) []byte {
	return pretty.PrettyOptions(data, &pretty.Options{Width: 1, Indent: indentOf(original)})
}

// indentOf returns the first indentation found in a JSON file, or two spaces.
func indentOf(data []byte) string {
	for _, line := range bytes.Split(data, []byte("\n")) {
		body := bytes.TrimLeft(line, " \t")
		if len(body) > 0 && len(body) < len(line) {
			return string(line[:len(line)-len(body)])
		}
	}
	return "  "
}

// readJSON reads a JSON file, or returns an empty object when it doesn't exist yet.
func readJSON(path string) (data []byte, created bool, err error) {
	data, err = os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return []byte("{}"), true, nil
	}
	if err != nil {
		return nil, false, err
	}
	if !gjson.ValidBytes(data) {
		return nil, false, fmt.Errorf("%s is not valid JSON; fix it first, pins won't edit it", path)
	}
	return data, false, nil
}

func jsonStrings(data []byte, path string) []string {
	var out []string
	for _, v := range gjson.GetBytes(data, path).Array() {
		out = append(out, v.String())
	}
	return out
}

// record lists the agents pins is installed for, so update knows what to refresh and uninstall knows whether a
// shared skill folder is still in use.
type record struct {
	Agents []string `json:"agents"`
	// ClaudeAdded lists the settings.json objects that only exist because pins installed its plugin. Claude Code
	// leaves them behind empty when the plugin goes, so uninstall removes them to leave settings.json as it was.
	ClaudeAdded []string `json:"claude_added,omitempty"`
}

func (in Installer) recordPath() string { return filepath.Join(in.Root, "installed.json") }

func (in Installer) readRecord() (record, error) {
	var r record
	data, err := os.ReadFile(in.recordPath())
	if errors.Is(err, fs.ErrNotExist) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return record{}, fmt.Errorf("read %s: %w", in.recordPath(), err)
	}
	return r, nil
}

// recordStep adds the agent to (or removes it from) the record, if that changes anything.
func (in Installer) recordStep(a agent, installed bool) (*Step, error) {
	r, err := in.readRecord()
	if err != nil {
		return nil, err
	}
	if slices.Contains(r.Agents, a.name) == installed {
		return nil, nil
	}
	summary := "record that pins is installed for " + a.title
	if !installed {
		summary = "remove the record that pins is installed for " + a.title
	}
	return &Step{Summary: summary, apply: func() error {
		r, err := in.readRecord()
		if err != nil {
			return err
		}
		r.Agents = slices.DeleteFunc(r.Agents, func(name string) bool { return name == a.name })
		if installed {
			r.Agents = append(r.Agents, a.name)
		}
		return in.writeRecord(r)
	}}, nil
}

func (in Installer) writeRecord(r record) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(in.Root, 0o700); err != nil {
		return err
	}
	return writeFileAtomic(in.recordPath(), data, 0o600)
}

// tilde shortens a path under the home directory for display.
func (in Installer) tilde(path string) string {
	if rel, err := filepath.Rel(in.Home, path); err == nil && !strings.HasPrefix(rel, "..") {
		return filepath.Join("~", rel)
	}
	return path
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// writeFileKeepingMode replaces path atomically, keeping its permissions (0644 for a new file).
func writeFileKeepingMode(path string, data []byte) error {
	mode := fs.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return writeFileAtomic(path, data, mode)
}

// writeFileAtomic writes via a temp file and a rename, so a crash never leaves a half-written config.
func writeFileAtomic(path string, data []byte, mode fs.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".pins-tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
