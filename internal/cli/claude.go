package cli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/hokid/pins/internal/mcp"
	"github.com/hokid/pins/internal/proc"
	"github.com/hokid/pins/internal/session"
	"github.com/hokid/pins/internal/store"
)

// The Claude Code integration: the MCP server and the SessionStart hook its plugin runs, and how the agent process
// is found.

// AgentKey names the agent process this one runs under. Claude Code gives its plugin's MCP server and monitor no
// session ID, so both find its process, the nearest one named claude, and meet in its link file. ok is false outside
// Claude Code.
func AgentKey() (key string, ok bool) {
	k, err := proc.Ancestor(os.Getpid(), "claude")
	if err != nil {
		return "", false
	}
	return k.String(), true
}

// runMCP runs other pins commands through Run, which looks commands up in the map, so it joins the map at init.
func init() { commands["mcp"] = runMCP }

func runMCP(c *ctx, args []string) int {
	if len(args) > 0 {
		return c.usageError("mcp takes no arguments")
	}
	agent, underClaude := c.agentKey()
	c.forgetEndedAgents()
	srv := &mcp.Server{
		Run: func(args []string) (string, string, int) {
			var stdout, stderr bytes.Buffer
			env := c.env
			env.Stdin, env.Stdout, env.Stderr, env.IsTerminal = strings.NewReader(""), &stdout, &stderr, false
			code := Run(args, env)
			return stdout.String(), stderr.String(), code
		},
		Link: func(id string) error {
			if !underClaude {
				return nil
			}
			return c.store.Link(agent, id)
		},
		WatcherNote: func() string {
			if !underClaude {
				return ""
			}
			return c.watcherNote(agent)
		},
		Version: buildVersion(),
	}
	if err := srv.Serve(c.env.Stdin, c.env.Stdout); err != nil {
		return c.fail(err)
	}
	return 0
}

// watcherNote tells the agent when it won't hear about the user's actions, and how to fix that.
func (c *ctx) watcherNote(agent string) string {
	recorded, started, err := c.store.AgentWatcher(agent)
	switch {
	case err != nil:
		return ""
	case !started:
		return "The pins watcher isn't running, so you won't hear when the user resolves pins: load the pins skill."
	}
	if proc.KeyAlive(recorded) {
		return ""
	}
	// A monitor started on first use of a skill isn't started again by /reload-plugins or by running the skill
	// again; only a new Claude Code process arms it again, where loading the skill starts it.
	return "The pins watcher stopped: ask the user to restart Claude Code (claude --continue keeps this conversation)."
}

// forgetEndedAgents removes the link files of Claude Code processes that have ended.
func (c *ctx) forgetEndedAgents() {
	agents, err := c.store.Agents()
	if err != nil {
		return
	}
	for _, a := range agents {
		if !proc.KeyAlive(a) {
			c.store.Unlink(a)
		}
	}
}

// runClaude runs Claude Code's claude command for pins install, uninstall and update.
func (c *ctx) runClaude(args ...string) ([]byte, error) {
	if c.env.Exec == nil {
		return nil, errors.New("can't run programs here")
	}
	return c.env.Exec("claude", args...)
}

// runSessionStart is the Claude Code plugin's SessionStart hook. A resumed conversation that used pins gets its
// sessions linked to the new Claude Code process and the agent is woken to load the skill, which starts the
// watcher; after /clear the process forgets its sessions, since the new conversation never used them.
func runSessionStart(c *ctx, args []string) int {
	if len(args) > 0 {
		return c.usageError("session-start takes no arguments")
	}
	var in struct {
		Source         string `json:"source"`
		TranscriptPath string `json:"transcript_path"`
	}
	if err := json.NewDecoder(c.env.Stdin).Decode(&in); err != nil {
		return c.fail(fmt.Errorf("session-start: reading the hook input: %w", err))
	}
	agent, ok := c.agentKey()
	if !ok {
		return 0
	}
	switch in.Source {
	case "clear":
		if err := c.store.ClearLinks(agent); err != nil {
			return c.fail(err)
		}
	case "resume":
		var relinked []string
		for _, id := range transcriptSessions(in.TranscriptPath) {
			if _, err := session.Open(c.store, id); err != nil {
				continue
			}
			if c.store.Link(agent, id) == nil {
				relinked = append(relinked, id)
			}
		}
		if len(relinked) == 0 {
			return 0
		}
		noun := "session"
		if len(relinked) > 1 {
			noun = "sessions"
		}
		fmt.Fprintf(c.env.Stderr, "This conversation used pins (%s %s) before Claude Code restarted. Now load the pins "+
			"skill: that starts the pins watcher, so you hear what the user does in the TUI.\n", noun, strings.Join(relinked, ", "))
		// Exit code 2 from an asyncRewake hook wakes Claude, which reads stderr.
		return 2
	}
	return 0
}

// pinsTool is the prefix of the pins plugin's MCP tool names in a transcript.
const pinsTool = "mcp__plugin_pins_pins__"

// transcriptSessions lists, in order of first use, the pins sessions a Claude Code transcript shows the agent using:
// the session argument of pins tool calls, and the session ID new or pane returned.
func transcriptSessions(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var found []string
	add := func(id string) {
		if store.IsSessionID(id) && !slices.Contains(found, id) {
			found = append(found, id)
		}
	}
	creators := map[string]bool{} // ids of new and pane calls, whose result names a session
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 64*1024*1024)
	for scanner.Scan() {
		if !bytes.Contains(scanner.Bytes(), []byte(pinsTool)) && len(creators) == 0 {
			continue
		}
		var entry struct {
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(scanner.Bytes(), &entry) != nil {
			continue
		}
		var blocks []struct {
			Type      string          `json:"type"`
			ID        string          `json:"id"`
			Name      string          `json:"name"`
			Input     json.RawMessage `json:"input"`
			ToolUseID string          `json:"tool_use_id"`
			Content   json.RawMessage `json:"content"`
		}
		if json.Unmarshal(entry.Message.Content, &blocks) != nil {
			continue
		}
		for _, b := range blocks {
			switch {
			case b.Type == "tool_use" && strings.HasPrefix(b.Name, pinsTool):
				var input struct {
					Session string `json:"session"`
				}
				json.Unmarshal(b.Input, &input)
				add(input.Session)
				if tool := strings.TrimPrefix(b.Name, pinsTool); tool == "new" || tool == "pane" {
					creators[b.ID] = true
				}
			case b.Type == "tool_result" && creators[b.ToolUseID]:
				delete(creators, b.ToolUseID)
				first, _, _ := strings.Cut(strings.TrimSpace(resultText(b.Content)), "\n")
				add(strings.TrimSpace(first))
			}
		}
	}
	return found
}

// resultText returns a tool result's text, which a transcript stores as a string or as a list of text blocks.
func resultText(content json.RawMessage) string {
	var s string
	if json.Unmarshal(content, &s) == nil {
		return s
	}
	var blocks []struct {
		Text string `json:"text"`
	}
	json.Unmarshal(content, &blocks)
	var parts []string
	for _, b := range blocks {
		parts = append(parts, b.Text)
	}
	return strings.Join(parts, "\n")
}
