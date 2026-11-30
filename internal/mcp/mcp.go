// Package mcp is pins mcp: an MCP server over stdin/stdout that gives an agent the pins commands as tools.
package mcp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

// Server answers MCP requests by running pins commands, so tools print exactly what the CLI prints.
type Server struct {
	// Run runs a pins command line and returns its output and exit code.
	Run func(args []string) (stdout, stderr string, code int)
	// Link records that this agent uses a session, so its watcher reports the user's actions there. It is called on
	// every call naming a session, since /clear drops the links while this server keeps running.
	Link func(id string) error
	// WatcherNote returns a note for the agent when no watcher is running, or "".
	WatcherNote func() string
	// Version is reported to the client.
	Version string
}

const instructions = "pins shows the user's open questions, approvals and notes in a terminal UI next to this " +
	"conversation. Load the pins skill before using these tools."

type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Serve reads newline-delimited JSON-RPC messages from in and writes the responses to out until in ends.
func (s *Server) Serve(in io.Reader, out io.Writer) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	enc := json.NewEncoder(out)
	for scanner.Scan() {
		var msg message
		if err := json.Unmarshal(scanner.Bytes(), &msg); err != nil {
			continue
		}
		// Notifications carry no id and get no answer.
		if len(msg.ID) == 0 {
			continue
		}
		reply := message{JSONRPC: "2.0", ID: msg.ID}
		switch msg.Method {
		case "initialize":
			reply.Result = s.initialize(msg.Params)
		case "ping":
			reply.Result = struct{}{}
		case "tools/list":
			reply.Result = map[string]any{"tools": tools}
		case "tools/call":
			reply.Result = s.call(msg.Params)
		default:
			reply.Error = &rpcError{Code: -32601, Message: "method not found: " + msg.Method}
		}
		if err := enc.Encode(reply); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func (s *Server) initialize(params json.RawMessage) any {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	json.Unmarshal(params, &p)
	if p.ProtocolVersion == "" {
		p.ProtocolVersion = "2025-06-18"
	}
	return map[string]any{
		"protocolVersion": p.ProtocolVersion,
		"capabilities":    map[string]any{"tools": map[string]any{}},
		"serverInfo":      map[string]any{"name": "pins", "version": s.Version},
		"instructions":    instructions,
	}
}

// tool is an MCP tool and the pins command that answers it.
type tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`

	// command turns a call's arguments into a pins command line, or says which argument is missing.
	command func(a arguments) (args []string, missing string)
	session sessionUse
}

// sessionUse is how a tool relates to a session: whether a call must name one, and which one to link.
type sessionUse int

const (
	namesSession   sessionUse = iota // the call must name the session it works on
	createsSession                   // the command prints the session's ID first, whether it created or was given it
	noSession                        // the command works on no session
)

func schema(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

var sessionProp = map[string]any{"type": "string", "description": "the session ID"}

var tools = []tool{
	{
		Name: "new",
		Description: "Create a pins session and return its ID. Then tell the user to open it in another terminal " +
			"pane with: pins -s <id>",
		InputSchema: schema(map[string]any{}),
		command:     func(arguments) ([]string, string) { return []string{"new"}, "" },
		session:     createsSession,
	},
	{
		Name: "pin",
		Description: "Add one pin for the user and return its number, #N. The text is Markdown; make its first " +
			"line a short summary.",
		InputSchema: schema(map[string]any{
			"session": sessionProp,
			"text":    map[string]any{"type": "string", "description": "the pin's Markdown text"},
		}, "session", "text"),
		command: func(a arguments) ([]string, string) {
			if a.Text == "" {
				return nil, "text"
			}
			// "--" keeps text that starts with "-" from being read as a flag.
			return []string{"add", "-s", a.Session, "--", a.Text}, ""
		},
	},
	{
		Name: "edit",
		Description: "Replace the text of an open pin, keeping its number. The text is Markdown; make its first " +
			"line a short summary.",
		InputSchema: schema(map[string]any{
			"session": sessionProp,
			"number":  map[string]any{"type": "integer", "description": "the pin's number"},
			"text":    map[string]any{"type": "string", "description": "the pin's new Markdown text"},
		}, "session", "number", "text"),
		command: func(a arguments) ([]string, string) {
			if a.Number == nil {
				return nil, "number"
			}
			if a.Text == "" {
				return nil, "text"
			}
			return []string{"edit", "-s", a.Session, "--", strconv.Itoa(*a.Number), a.Text}, ""
		},
	},
	{
		Name:        "list",
		Description: "List the session's open pins: #N and the first line of each.",
		InputSchema: schema(map[string]any{"session": sessionProp}, "session"),
		command:     func(a arguments) ([]string, string) { return []string{"ls", "-s", a.Session}, "" },
	},
	{
		Name:        "resolve",
		Description: "Resolve pins by number. Only when the user said in chat that they're done.",
		InputSchema: schema(map[string]any{
			"session": sessionProp,
			"numbers": map[string]any{"type": "array", "items": map[string]any{"type": "integer"}},
		}, "session", "numbers"),
		command: func(a arguments) ([]string, string) {
			if len(a.Numbers) == 0 {
				return nil, "numbers"
			}
			args := []string{"resolve", "-s", a.Session}
			for _, n := range a.Numbers {
				args = append(args, strconv.Itoa(n))
			}
			return args, ""
		},
	},
	{
		Name:        "check",
		Description: "Check that your pins skill fits this pins. Call it once per conversation, before the other tools.",
		InputSchema: schema(map[string]any{
			"skill": map[string]any{"type": "integer", "description": "your skill's version"},
		}, "skill"),
		command: func(a arguments) ([]string, string) {
			if a.Skill == nil {
				return nil, "skill"
			}
			return []string{"check", "--skill", strconv.Itoa(*a.Skill)}, ""
		},
		session: noSession,
	},
	{
		Name: "pane",
		Description: "Open the pins TUI in a tmux pane next to this conversation, only when the user asks. Without " +
			"a session it creates one.",
		InputSchema: schema(map[string]any{
			"session": sessionProp,
			"memory":  map[string]any{"type": "boolean", "description": "a memory session, only when the user asks"},
		}),
		command: func(a arguments) ([]string, string) {
			args := []string{"pane"}
			if a.Session != "" {
				args = append(args, "-s", a.Session)
			}
			if a.Memory {
				args = append(args, "--memory")
			}
			return args, ""
		},
		session: createsSession,
	},
}

// arguments are the arguments of every tool; each tool reads its own.
type arguments struct {
	Session string `json:"session"`
	Text    string `json:"text"`
	Numbers []int  `json:"numbers"`
	Number  *int   `json:"number"`
	Skill   *int   `json:"skill"`
	Memory  bool   `json:"memory"`
}

type callParams struct {
	Name      string    `json:"name"`
	Arguments arguments `json:"arguments"`
}

func (s *Server) call(params json.RawMessage) any {
	var p callParams
	if err := json.Unmarshal(params, &p); err != nil {
		return toolResult("invalid arguments: "+err.Error(), true)
	}
	i := slices.IndexFunc(tools, func(t tool) bool { return t.Name == p.Name })
	if i < 0 {
		return toolResult(fmt.Sprintf("unknown tool %q", p.Name), true)
	}
	t, a := tools[i], p.Arguments
	args, missing := t.command(a)
	if missing == "" && t.session == namesSession && a.Session == "" {
		missing = "session"
	}
	if missing != "" {
		return toolResult(missing+" is required", true)
	}
	stdout, stderr, code := s.Run(args)
	text := strings.TrimRight(stdout, "\n")
	if code != 0 {
		text = strings.Join(nonEmpty(text, errorLines(stderr)), "\n")
	}
	if err := s.link(t, a.Session, stdout, code); err != nil {
		text = strings.Join(nonEmpty(text, "pins couldn't note that this conversation uses the session, so you "+
			"won't hear what the user does there: "+err.Error()), "\n")
	}
	// The check comes first, before the skill has started the watcher, so it gets no note about it.
	if note := s.WatcherNote(); note != "" && t.session != noSession {
		text = strings.Join(nonEmpty(text, note), "\n")
	}
	return toolResult(text, code != 0)
}

// link records the session a command used. A command that printed something found its session even if it then
// failed, like resolve with one bad number.
func (s *Server) link(t tool, session, stdout string, code int) error {
	switch {
	case t.session == noSession:
		return nil
	case t.session == createsSession:
		if code != 0 {
			return nil
		}
		id, _, _ := strings.Cut(stdout, "\n")
		session = strings.TrimSpace(id)
	case code != 0 && stdout == "":
		return nil
	}
	return s.Link(session)
}

// errorLines keeps the "pins: ..." lines of stderr, dropping the usage text a misused command adds.
func errorLines(stderr string) string {
	var lines []string
	for _, line := range strings.Split(stderr, "\n") {
		if strings.HasPrefix(line, "pins: ") {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

func nonEmpty(parts ...string) []string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func toolResult(text string, isError bool) map[string]any {
	return map[string]any{
		"content": []map[string]any{{"type": "text", "text": text}},
		"isError": isError,
	}
}
