package mcp

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// fakePins stands in for the pins command line: it records the arguments and answers from a table.
type fakePins struct {
	calls   [][]string
	answers map[string]answer // keyed by the first argument
}

type answer struct {
	stdout, stderr string
	code           int
}

func (f *fakePins) run(args []string) (string, string, int) {
	f.calls = append(f.calls, args)
	a := f.answers[args[0]]
	return a.stdout, a.stderr, a.code
}

// exchange sends JSON-RPC requests to a server and returns its responses by id.
func exchange(t *testing.T, s *Server, requests ...string) map[float64]map[string]any {
	t.Helper()
	var out bytes.Buffer
	if err := s.Serve(strings.NewReader(strings.Join(requests, "\n")+"\n"), &out); err != nil {
		t.Fatal(err)
	}
	responses := map[float64]map[string]any{}
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var msg map[string]any
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			t.Fatalf("response %q is not JSON: %v", line, err)
		}
		responses[msg["id"].(float64)] = msg
	}
	return responses
}

func call(id int, tool string, args string) string {
	return `{"jsonrpc":"2.0","id":` + strconv.Itoa(id) + `,"method":"tools/call","params":{"name":"` + tool + `","arguments":` + args + `}}`
}

// text returns a tools/call result's text and whether it is an error.
func text(t *testing.T, resp map[string]any) (string, bool) {
	t.Helper()
	result, ok := resp["result"].(map[string]any)
	if !ok {
		t.Fatalf("no result in %v", resp)
	}
	content := result["content"].([]any)[0].(map[string]any)
	isError, _ := result["isError"].(bool)
	return content["text"].(string), isError
}

// newServer returns a server whose Link records each session once, as the store does.
func newServer(f *fakePins, linked *[]string) *Server {
	return &Server{
		Run: f.run,
		Link: func(id string) error {
			if !slices.Contains(*linked, id) {
				*linked = append(*linked, id)
			}
			return nil
		},
		WatcherNote: func() string { return "" },
	}
}

func TestServer_IntroducesItselfAndListsItsTools(t *testing.T) {
	var linked []string
	s := newServer(&fakePins{}, &linked)

	r := exchange(t, s,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
	)

	init := r[1]["result"].(map[string]any)
	if init["protocolVersion"] != "2025-06-18" || !strings.Contains(init["instructions"].(string), "pins skill") {
		t.Errorf("initialize result = %v", init)
	}
	var names []string
	for _, tool := range r[2]["result"].(map[string]any)["tools"].([]any) {
		names = append(names, tool.(map[string]any)["name"].(string))
	}
	if want := []string{"new", "pin", "edit", "list", "resolve", "check", "pane"}; !slices.Equal(names, want) {
		t.Errorf("tools = %q, want %q", names, want)
	}
	if len(r) != 2 {
		t.Errorf("got %d responses, want 2: notifications get none", len(r))
	}
}

func TestTools_RunTheMatchingCommandsAndLinkTheirSessions(t *testing.T) {
	f := &fakePins{answers: map[string]answer{
		"new":     {stdout: "aardvark\n"},
		"add":     {stdout: "#1\n"},
		"edit":    {stdout: "#1 edited\n"},
		"ls":      {stdout: "#1 Which database?\n"},
		"resolve": {stdout: "#1 resolved\n"},
		"check":   {stdout: "ok\n"},
		"pane":    {stdout: "badger\nOpened the pins TUI in a new tmux pane.\n"},
	}}
	var linked []string
	s := newServer(f, &linked)

	r := exchange(t, s,
		call(1, "new", `{}`),
		call(2, "pin", `{"session":"aardvark","text":"- Which database?"}`),
		call(3, "list", `{"session":"aardvark"}`),
		call(4, "resolve", `{"session":"aardvark","numbers":[1,3]}`),
		call(5, "check", `{"skill":2}`),
		call(6, "pane", `{"memory":true}`),
		call(7, "edit", `{"session":"aardvark","number":1,"text":"- Which database: Postgres?"}`),
	)

	want := [][]string{
		{"new"},
		{"add", "-s", "aardvark", "--", "- Which database?"},
		{"ls", "-s", "aardvark"},
		{"resolve", "-s", "aardvark", "1", "3"},
		{"check", "--skill", "2"},
		{"pane", "--memory"},
		{"edit", "-s", "aardvark", "--", "1", "- Which database: Postgres?"},
	}
	if !slices.EqualFunc(f.calls, want, slices.Equal) {
		t.Errorf("ran %q, want %q", f.calls, want)
	}
	if got, _ := text(t, r[2]); got != "#1" {
		t.Errorf("pin returned %q, want #1", got)
	}
	if !slices.Equal(linked, []string{"aardvark", "badger"}) {
		t.Errorf("linked %q, want each session once: aardvark and badger", linked)
	}
}

func TestTools_LinkTheSessionAgainOnceTheLinksWereDropped(t *testing.T) {
	f := &fakePins{answers: map[string]answer{"add": {stdout: "#1\n"}, "ls": {stdout: "#1 Which database?\n"}}}
	var linked []string
	s := newServer(f, &linked)

	exchange(t, s, call(1, "pin", `{"session":"aardvark","text":"Which database?"}`))
	linked = nil
	exchange(t, s, call(2, "list", `{"session":"aardvark"}`))

	if !slices.Equal(linked, []string{"aardvark"}) {
		t.Errorf("linked after the links were dropped = %q, want aardvark again", linked)
	}
}

func TestTools_ReturnTheCommandsErrorWithoutItsUsageText(t *testing.T) {
	f := &fakePins{answers: map[string]answer{
		"add":     {stderr: "pins: unknown session \"aardvark\"\n", code: 1},
		"resolve": {stdout: "#1 resolved\n", stderr: "pins: no such pin #9\n", code: 1},
		"ls":      {stderr: "pins: ls: flag provided but not defined: -x\nUsage:\n  pins ...\n", code: 2},
	}}
	var linked []string
	s := newServer(f, &linked)

	r := exchange(t, s,
		call(1, "pin", `{"session":"aardvark","text":"hi"}`),
		call(2, "resolve", `{"session":"badger","numbers":[1,9]}`),
		call(3, "list", `{"session":"cactus"}`),
		call(4, "pin", `{"session":"aardvark"}`),
		call(5, "edit", `{"session":"aardvark","text":"hi"}`),
	)

	for id, want := range map[float64]string{
		1: "pins: unknown session \"aardvark\"",
		2: "#1 resolved\npins: no such pin #9",
		3: "pins: ls: flag provided but not defined: -x",
		4: "text is required",
		5: "number is required",
	} {
		got, isError := text(t, r[id])
		if got != want || !isError {
			t.Errorf("call %v: text %q, error %v; want %q as an error", id, got, isError, want)
		}
	}
	if !slices.Equal(linked, []string{"badger"}) {
		t.Errorf("linked %q, want only badger, the session that exists", linked)
	}
}

func TestTools_AddTheWatcherNoteWhileNoWatcherRuns(t *testing.T) {
	f := &fakePins{answers: map[string]answer{"ls": {stdout: "No open pins.\n"}}}
	var linked []string
	s := newServer(f, &linked)
	s.WatcherNote = func() string { return "The pins watcher stopped: ask the user to restart the agent." }

	r := exchange(t, s, call(1, "list", `{"session":"aardvark"}`))

	got, _ := text(t, r[1])
	if got != "No open pins.\nThe pins watcher stopped: ask the user to restart the agent." {
		t.Errorf("list returned %q, want the watcher note after the output", got)
	}
}

func TestTools_TellTheAgentWhenTheSessionCantBeLinked(t *testing.T) {
	f := &fakePins{answers: map[string]answer{"add": {stdout: "#1\n"}}}
	var linked []string
	s := newServer(f, &linked)
	s.Link = func(string) error { return errors.New("disk full") }

	r := exchange(t, s, call(1, "pin", `{"session":"aardvark","text":"Which database?"}`))

	got, isError := text(t, r[1])
	if isError || !strings.HasPrefix(got, "#1\n") || !strings.Contains(got, "won't hear what the user does there: disk full") {
		t.Errorf("pin returned %q (error %v), want #1 and a note that the session isn't linked", got, isError)
	}
}

func TestServer_AnswersUnknownMethodsWithAnError(t *testing.T) {
	var linked []string
	r := exchange(t, newServer(&fakePins{}, &linked), `{"jsonrpc":"2.0","id":7,"method":"resources/list"}`)

	if _, ok := r[7]["error"]; !ok {
		t.Errorf("resources/list answered %v, want an error", r[7])
	}
}
