package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"runtime/debug"
	"strings"

	"github.com/hokid/pins"
	"github.com/hokid/pins/internal/install"
)

func (c *ctx) installer() (install.Installer, error) {
	home := c.env.Getenv("HOME")
	if home == "" {
		return install.Installer{}, errors.New("HOME is not set")
	}
	if c.env.Executable == "" {
		return install.Installer{}, errors.New("can't find the path of the running pins binary")
	}
	return install.Installer{
		Home:    home,
		Root:    c.root,
		Skill:   pins.Skill,
		Plugin:  pins.ClaudePlugin,
		Exe:     c.env.Executable,
		Version: pins.SkillVersion,
		Claude:  c.runClaude,
	}, nil
}

// outdatedNotice tells the human when an agent setup no longer matches this binary; the human is usually the one who
// upgraded pins, and the TUI is where they look. Failing to tell is not worth failing the TUI over.
func (c *ctx) outdatedNotice() string {
	in, err := c.installer()
	if err != nil {
		return ""
	}
	outdated, err := in.Outdated()
	if err != nil || len(outdated) == 0 {
		return ""
	}
	return outdatedSetup
}

// outdatedSetup is the TUI notice for an agent setup that differs from the one bundled in this binary.
const outdatedSetup = "An agent setup is outdated: run pins update"

// agentPlan parses the --agent and --yes flags of install or uninstall and plans the change with plan. A non-zero
// code ends the command.
func (c *ctx) agentPlan(name string, args []string, plan func(install.Installer, string) (install.Plan, error)) (
	p install.Plan, yes bool, code int) {
	var agent string
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&agent, "agent", "", "agent")
	flags.BoolVar(&yes, "yes", false, "skip the confirmation")
	if err := flags.Parse(args); err != nil {
		return p, false, c.usageError("%s: %v", name, err)
	}
	if agent == "" || flags.NArg() > 0 {
		return p, false, c.usageError("%s: give --agent %s", name, strings.Join(install.Agents, "|"))
	}
	in, err := c.installer()
	if err != nil {
		return p, false, c.fail(err)
	}
	p, err = plan(in, agent)
	if errors.Is(err, install.ErrUnknownAgent) {
		return p, false, c.usageError("%s: %v", name, err)
	}
	if err != nil {
		return p, false, c.fail(err)
	}
	return p, yes, 0
}

// applyPlan shows the plan, asks for confirmation and applies it, then prints done and the plan's notes.
func (c *ctx) applyPlan(verb string, p install.Plan, yes bool, done string) int {
	fmt.Fprintf(c.env.Stdout, "pins %s for %s will:\n", verb, p.Agent)
	for _, s := range p.Steps {
		fmt.Fprintf(c.env.Stdout, "  - %s\n", s.Summary)
		for _, d := range s.Details {
			fmt.Fprintf(c.env.Stdout, "      %s\n", d)
		}
	}
	proceed, code := c.confirm(verb, "Apply these changes?", yes)
	if code != 0 {
		return code
	}
	if !proceed {
		fmt.Fprintln(c.env.Stdout, "Nothing changed.")
		return 0
	}
	if err := p.Apply(); err != nil {
		return c.fail(err)
	}
	fmt.Fprintln(c.env.Stdout, done)
	for _, n := range p.Notes {
		fmt.Fprintln(c.env.Stdout, n)
	}
	return 0
}

func runInstall(c *ctx, args []string) int {
	p, yes, code := c.agentPlan("install", args, install.Installer.Install)
	if code != 0 {
		return code
	}
	if len(p.Steps) == 0 {
		fmt.Fprintln(c.env.Stdout, "Already installed, nothing to change.")
		return 0
	}
	return c.applyPlan("install", p, yes, fmt.Sprintf("Installed pins for %s.", p.Agent))
}

func runUninstall(c *ctx, args []string) int {
	p, yes, code := c.agentPlan("uninstall", args, install.Installer.Uninstall)
	if code != 0 {
		return code
	}
	if len(p.Steps) == 0 {
		fmt.Fprintf(c.env.Stdout, "pins is not installed for %s; nothing to change.\n", p.Agent)
		return 0
	}
	return c.applyPlan("uninstall", p, yes, fmt.Sprintf("Uninstalled pins for %s.", p.Agent))
}

func runUpdate(c *ctx, args []string) int {
	flags := flag.NewFlagSet("update", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	yes := flags.Bool("yes", false, "skip the confirmation")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 {
		return c.usageError("update takes only --yes")
	}
	in, err := c.installer()
	if err != nil {
		return c.fail(err)
	}
	installed, err := in.Installed()
	if err != nil {
		return c.fail(err)
	}
	if len(installed) == 0 {
		fmt.Fprintln(c.env.Stdout, "Nothing installed; use pins install --agent <agent>.")
		return 0
	}
	p, err := in.Update()
	if err != nil {
		return c.fail(err)
	}
	if len(p.Steps) == 0 {
		fmt.Fprintln(c.env.Stdout, "Everything is up to date.")
		return 0
	}
	return c.applyPlan("update", p, *yes, fmt.Sprintf("Updated pins for %s.", p.Agent))
}

func runCheck(c *ctx, args []string) int {
	flags := flag.NewFlagSet("check", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	skill := flags.Int("skill", -1, "skill version")
	if err := flags.Parse(args); err != nil || *skill < 0 || flags.NArg() > 0 {
		return c.usageError("check: give --skill <version>")
	}
	verdict, err := checkSkill(*skill, pins.MinSkillVersion, pins.SkillVersion)
	if err != nil {
		return c.fail(err)
	}
	fmt.Fprintln(c.env.Stdout, verdict)
	return 0
}

// checkSkill judges an agent's skill version against the versions this pins accepts, oldest to current.
func checkSkill(skill, oldest, current int) (string, error) {
	switch {
	case skill < oldest:
		return "", fmt.Errorf("your pins skill is outdated (skill %d, this pins needs %d or newer); "+
			"ask the user to run: pins update", skill, oldest)
	case skill > current:
		return "", fmt.Errorf("this pins is older than your skill (skill %d, this pins knows up to %d); "+
			"ask the user to update pins by running its install script again "+
			"(curl -fsSL https://raw.githubusercontent.com/Hokid/pins/main/install.sh | sh) or, "+
			"if they installed it with Go, go install github.com/hokid/pins/cmd/pins@latest", skill, current)
	case skill < current:
		return fmt.Sprintf("ok (skill %d is available: ask the user to run pins update)", current), nil
	}
	return "ok", nil
}

func runVersion(c *ctx, args []string) int {
	if len(args) > 0 {
		return c.usageError("version takes no arguments")
	}
	fmt.Fprintf(c.env.Stdout, "pins %s (skill %d)\n", buildVersion(), pins.SkillVersion)
	return 0
}

// buildVersion is the module version Go recorded in the binary.
func buildVersion() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "(devel)"
}
