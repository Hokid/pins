package store

import (
	"slices"
	"testing"
)

func mustLinked(t *testing.T, s *Store, agent string) []string {
	t.Helper()
	linked, err := s.Linked(agent)
	if err != nil {
		t.Fatal(err)
	}
	return linked
}

func mustAgents(t *testing.T, s *Store) []string {
	t.Helper()
	agents, err := s.Agents()
	if err != nil {
		t.Fatal(err)
	}
	return agents
}

func mustWatchers(t *testing.T, s *Store, id string) []string {
	t.Helper()
	keys, err := s.Watchers(id)
	if err != nil {
		t.Fatal(err)
	}
	return keys
}

func TestLinks_RecordEachSessionOnceAndVanishWithTheAgent(t *testing.T) {
	s := New(t.TempDir())

	for _, id := range []string{"aardvark", "badger", "aardvark"} {
		must(t, s.Link("100-5", id))
	}
	must(t, s.Link("200-7", "cactus"))
	linked := mustLinked(t, s, "100-5")
	agents := mustAgents(t, s)
	must(t, s.Unlink("100-5"))
	after := mustLinked(t, s, "100-5")
	agentsAfter := mustAgents(t, s)

	if !slices.Equal(linked, []string{"aardvark", "badger"}) {
		t.Errorf("Linked = %q, want aardvark and badger once each", linked)
	}
	if !slices.Equal(agents, []string{"100-5", "200-7"}) {
		t.Errorf("Agents = %q", agents)
	}
	if len(after) != 0 || !slices.Equal(agentsAfter, []string{"200-7"}) {
		t.Errorf("after Unlink: linked %q, agents %q", after, agentsAfter)
	}
}

func TestAgentWatcher_IsRecordedPerAgent(t *testing.T) {
	s := New(t.TempDir())

	_, before, err := s.AgentWatcher("100-5")
	must(t, err)
	must(t, s.SetAgentWatcher("100-5", "101-9"))
	got, ok, err := s.AgentWatcher("100-5")

	if before {
		t.Error("a watcher is recorded before any was set")
	}
	if err != nil || !ok || got != "101-9" {
		t.Errorf("AgentWatcher = %q, %v, %v; want 101-9", got, ok, err)
	}
	if agents := mustAgents(t, s); !slices.Equal(agents, []string{"100-5"}) {
		t.Errorf("Agents = %q, want only the agent, not its watcher file", agents)
	}
}

func TestWatchers_AreKeptPerSessionUntilTheyLeave(t *testing.T) {
	s := New(t.TempDir())

	must(t, s.AddWatcher("cymbal", "100-5"))
	must(t, s.AddWatcher("cymbal", "200-7"))
	must(t, s.AddWatcher("abandoned", "100-5"))
	both := mustWatchers(t, s, "cymbal")
	must(t, s.RemoveWatcher("cymbal", "100-5"))
	after := mustWatchers(t, s, "cymbal")
	other := mustWatchers(t, s, "abandoned")
	none, err := s.Watchers("aardvark")

	if !slices.Equal(both, []string{"100-5", "200-7"}) {
		t.Errorf("watchers of cymbal = %q", both)
	}
	if !slices.Equal(after, []string{"200-7"}) || !slices.Equal(other, []string{"100-5"}) {
		t.Errorf("after one left cymbal: cymbal %q, abandoned %q", after, other)
	}
	if err != nil || len(none) != 0 {
		t.Errorf("watchers of a session nobody follows = %q, %v", none, err)
	}
}

func TestClearLinks_ForgetsTheSessionsButKeepsTheWatcherRecord(t *testing.T) {
	s := New(t.TempDir())
	must(t, s.Link("100-5", "cymbal"))
	must(t, s.SetAgentWatcher("100-5", "101-9"))

	must(t, s.ClearLinks("100-5"))

	linked := mustLinked(t, s, "100-5")
	_, watched, err := s.AgentWatcher("100-5")
	if err != nil || len(linked) != 0 || !watched {
		t.Errorf("after ClearLinks: linked %q, watcher recorded %v, err %v; want no links, watcher kept", linked, watched, err)
	}
}
