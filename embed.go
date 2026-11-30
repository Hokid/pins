// Package pins bundles what the pins binary installs into agents.
package pins

import (
	"embed"
	"io/fs"
)

// The embedding file sits at the repo root because go:embed only reaches its own directory and below.
//
// "all:" keeps the plugin's dot-named files (.mcp.json, .claude-plugin/), which go:embed skips otherwise.
//
//go:embed agent-shared all:agent-integration
var bundled embed.FS

// Skill is the CLI skill folder, installed for Codex and Gemini CLI.
var Skill = sub("agent-shared/skills/pins")

// ClaudePlugin is the Claude Code plugin: manifest, MCP server and monitor declarations, and its own skill. Its
// files are templates; install fills in the binary's path and the version.
var ClaudePlugin = sub("agent-integration/claude")

func sub(dir string) fs.FS {
	f, err := fs.Sub(bundled, dir)
	if err != nil {
		panic(err)
	}
	return f
}

// SkillVersion is the version of the bundled skills. Bump it whenever agent-facing commands, tools, flags or output
// change.
const SkillVersion = 6

// MinSkillVersion is the oldest skill whose instructions still work with this CLI. Raise it when a change breaks
// what older skills tell agents to do; additive changes leave it alone.
const MinSkillVersion = 1
