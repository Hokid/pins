package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hokid/pins/internal/store"
)

func TestMCP_PinsIntoARealSessionAndPrintsWhatTheCLIPrints(t *testing.T) {
	h := newHarness(t)
	id := h.session()
	h.stdin = strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"pin","arguments":{"session":"` + id + `","text":"Which database?"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"list","arguments":{"session":"` + id + `"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"pin","arguments":{"session":"aardvark","text":"lost"}}}`,
	}, "\n") + "\n"

	out := h.ok("mcp")

	texts := map[float64]string{}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		var msg struct {
			ID     float64 `json:"id"`
			Result struct {
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
			} `json:"result"`
		}
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			t.Fatalf("not JSON: %q", line)
		}
		if len(msg.Result.Content) > 0 {
			texts[msg.ID] = msg.Result.Content[0].Text
		}
	}
	if texts[2] != "#1" || texts[3] != "#1 Which database?" {
		t.Errorf("pin returned %q and list %q", texts[2], texts[3])
	}
	if !strings.Contains(texts[4], `unknown session "aardvark"`) {
		t.Errorf("pin into an unknown session returned %q", texts[4])
	}
	if got := h.ok("ls", "-s", id); got != "#1 Which database?\n" {
		t.Errorf("the CLI lists %q after pinning through MCP", got)
	}
}

func TestMCP_UnderClaudeCodeLinksSessionsAndNotesAMissingWatcher(t *testing.T) {
	h := newHarness(t)
	// The agent must be a live process: the MCP server forgets agents whose process has ended.
	h.agent = selfKey(t)
	id := h.session()
	listCall := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list","arguments":{"session":"` + id + `"}}}` + "\n"
	st := store.New(h.pinsHome)

	h.stdin = listCall
	before := h.ok("mcp")
	must(t, st.SetAgentWatcher(h.agent, h.agent))
	running := h.ok("mcp")
	must(t, st.SetAgentWatcher(h.agent, "1-0"))
	stopped := h.ok("mcp")

	if linked, err := st.Linked(h.agent); err != nil || !slices.Equal(linked, []string{id}) {
		t.Errorf("linked sessions = %q, want %q", linked, id)
	}
	if !strings.Contains(before, "load the pins skill") {
		t.Errorf("without a watcher the result lacks the note: %s", before)
	}
	if strings.Contains(running, "watcher") {
		t.Errorf("with a running watcher the result still has a note: %s", running)
	}
	if !strings.Contains(stopped, "restart Claude Code (claude --continue keeps this conversation)") || strings.Contains(stopped, "reload-plugins") {
		t.Errorf("with a stopped watcher the result lacks the restart note: %s", stopped)
	}
}

// transcript writes a Claude Code transcript holding the given JSONL lines.
func transcript(t *testing.T, lines ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "transcript.jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func hookInput(source, transcriptPath string) string {
	return `{"session_id":"abc","hook_event_name":"SessionStart","source":"` + source + `","transcript_path":"` + transcriptPath + `"}`
}

func TestSessionStart_OnResumeRelinksTheSessionsTheConversationUsedAndWakesTheAgent(t *testing.T) {
	h := newHarness(t)
	h.agent = selfKey(t)
	created, pinned := h.session(), h.session()
	path := transcript(t,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"mcp__plugin_pins_pins__new","input":{}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":[{"type":"text","text":"`+created+`"}]}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t2","name":"mcp__plugin_pins_pins__pin","input":{"session":"`+pinned+`","text":"hi"}}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t3","name":"mcp__plugin_pins_pins__list","input":{"session":"aardvark"}}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"unrelated"}]}}`,
	)
	h.stdin = hookInput("resume", path)

	r := h.run("session-start")

	if r.code != 2 {
		t.Errorf("exit %d, want 2, which wakes Claude", r.code)
	}
	for _, want := range []string{created, pinned, "load the pins skill"} {
		if !strings.Contains(r.stderr, want) {
			t.Errorf("stderr %q lacks %q", r.stderr, want)
		}
	}
	linked, err := store.New(h.pinsHome).Linked(h.agent)
	must(t, err)
	if !slices.Equal(linked, []string{created, pinned}) {
		t.Errorf("linked %q, want the two sessions that still exist", linked)
	}
}

func TestSessionStart_DoesNothingForAConversationThatNeverUsedPins(t *testing.T) {
	h := newHarness(t)
	h.agent = "4242-17"
	h.stdin = hookInput("resume", transcript(t, `{"type":"assistant","message":{"content":[{"type":"text","text":"hello"}]}}`))

	r := h.run("session-start")

	if r.code != 0 || r.stdout != "" || r.stderr != "" {
		t.Errorf("exit %d, stdout %q, stderr %q; want a silent exit 0", r.code, r.stdout, r.stderr)
	}
}

func TestSessionStart_OnClearForgetsTheSessionsOfThisClaudeCode(t *testing.T) {
	h := newHarness(t)
	h.agent = "4242-17"
	id := h.session()
	st := store.New(h.pinsHome)
	must(t, st.Link(h.agent, id))
	h.stdin = hookInput("clear", "")

	r := h.run("session-start")

	if linked, err := st.Linked(h.agent); err != nil || r.code != 0 || len(linked) != 0 {
		t.Errorf("after /clear: exit %d, linked %q; want 0 and none", r.code, linked)
	}
}

func TestInstallClaude_WritesThePluginForThisBinaryAndRunsClaude(t *testing.T) {
	h := newHarness(t)

	out := h.ok("install", "--agent", "claude", "--yes")

	marketplace := filepath.Join(h.pinsHome, "claude")
	for _, want := range []string{
		"pins install for Claude Code will:",
		"write the pins plugin for Claude Code to " + marketplace,
		"run claude plugin marketplace add " + marketplace,
		"run claude plugin install pins@pins --scope user",
		"add mcp__plugin_pins_pins__* to permissions.allow",
		"Installed pins for Claude Code.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	mcpJSON, err := os.ReadFile(filepath.Join(marketplace, "plugins", "pins", ".mcp.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(mcpJSON), `"command": "/opt/pins/bin/pins"`) {
		t.Errorf(".mcp.json doesn't start this binary:\n%s", mcpJSON)
	}
	// claude --version first checks that the command runs at all, before anything is written.
	want := [][]string{
		{"claude", "--version"},
		{"claude", "plugin", "marketplace", "add", marketplace},
		{"claude", "plugin", "install", "pins@pins", "--scope", "user"},
	}
	if !slices.EqualFunc(h.execs, want, slices.Equal) {
		t.Errorf("ran %q, want %q", h.execs, want)
	}
}
