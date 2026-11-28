package cli

import (
	"flag"
	"io"
	"os"
	"strings"

	"github.com/hokid/pins/internal/proc"
	"github.com/hokid/pins/internal/session"
	"github.com/hokid/pins/internal/store"
	"github.com/hokid/pins/internal/watch"
)

func runWatch(c *ctx, args []string) int {
	flags := flag.NewFlagSet("watch", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var sessions sessionIDs
	flags.Var(&sessions, "s", "session")
	if err := flags.Parse(args); err != nil {
		return c.usageError("watch: %v", err)
	}
	if flags.NArg() > 0 {
		return c.usageError("watch takes no arguments besides -s")
	}
	me, err := proc.Lookup(os.Getpid())
	if err != nil {
		return c.fail(err)
	}
	self := me.Key().String()
	var w *watch.Watcher
	if len(sessions) > 0 {
		for _, id := range sessions {
			if _, err := session.Open(c.store, id); err != nil {
				return c.fail(err)
			}
		}
		w = watch.ForSessions(c.store, sessions, self)
	} else {
		agent, ok := c.agentKey()
		if !ok {
			return c.usageError("watch: give -s <session ID>; without -s it only runs under an agent integration")
		}
		// Reported but not fatal: the watcher still works, only the agent's tools wrongly say it isn't running.
		if err := c.store.SetAgentWatcher(agent, self); err != nil {
			c.report(err)
		}
		w = watch.ForAgent(c.store, agent, self)
	}
	if err := w.Run(c.env.Stdout); err != nil {
		return c.fail(err)
	}
	return 0
}

// sessionIDs collects a repeated -s flag.
type sessionIDs []string

func (ids *sessionIDs) String() string     { return strings.Join(*ids, " ") }
func (ids *sessionIDs) Set(s string) error { *ids = append(*ids, s); return nil }

// countWatchers counts the live watchers following session id, forgetting the records of dead ones.
func countWatchers(st *store.Store, id string) int {
	keys, err := st.Watchers(id)
	if err != nil {
		return 0
	}
	n := 0
	for _, key := range keys {
		if proc.KeyAlive(key) {
			n++
		} else {
			st.RemoveWatcher(id, key)
		}
	}
	return n
}

// agentKey names the agent process this one runs under, when an agent integration started it.
func (c *ctx) agentKey() (string, bool) {
	if c.env.Agent == nil {
		return "", false
	}
	return c.env.Agent()
}
