# Architecture

This document describes the high-level architecture of pins: which programs run, where they keep your pins, how what
you do in the TUI reaches your agent, and what `pins install` changes for each agent. It is for anyone who wants to know
what pins does on their machine, and for anyone about to change its code. How to use the TUI is in its help (press
`?`), and the commands are in `pins help`.

## Overview

pins is a single Go binary. The same `pins` program is the TUI you look at, the commands your agent runs, the watcher
that tells the agent what you did, and the installer that sets up your agent. There is no daemon and no network
service: the programs share one directory on disk, the data directory, and poll it for changes.

**Architecture Invariant:** pins makes no network connections. Everything stays in the data directory, and the only
socket is a memory session's Unix socket.

```
               pins add, edit, ls, resolve
  ┌─────────┐   or the same as MCP tools          ┌──────────────────┐
  │  agent  │ ──────────────────────────────────► │  data directory  │
  │         │                                     │                  │
  │         │ ◄─ pins watch ◄──────────────────── │  sessions/<id>/  │
  └─────────┘   one line per action you take      │    1.md 2.md …   │
                                                  │    events        │
                                                  └──────────────────┘
                                                      ▲          │
                              resolves, edits, events │          │ polls every 250 ms
                                                      │          ▼
                                                  ┌──────────────────┐
                                      you ──────► │     pins TUI     │
                                                  └──────────────────┘
```

1. The agent creates a session and pins text into it. Each pin is a Markdown file named by its pin number.
2. The TUI polls the session four times a second, so a new pin shows up almost at once.
3. When you resolve a pin, tick a checkbox or write a message, the TUI changes the session and appends what you did to
   the session's events file.
4. A watcher (`pins watch`) follows the events file and prints one line per event, and the agent setup passes those
   lines to your agent as they happen. Without a watcher, your agent sees only what `pins ls` shows. For now, only
   the Claude Code setup runs one.

## Entry points

| Command | Run by | What it does |
|---|---|---|
| `pins`, `pins -s <id>` | you, in a terminal | Opens the TUI. Without `-s` it creates a session first. |
| `pins --memory` | you, or `pins pane --memory` | Opens the TUI on a memory session, which lives only in this process. |
| `pins new`, `add`, `edit`, `ls`, `resolve` | the agent | Makes one change or one read, then exits. |
| `pins pane` | the agent, when you ask | Opens the TUI in a new tmux pane beside the agent's, or prints the command for you to run. |
| `pins check --skill <version>` | the agent, once per conversation | Checks that the agent's skill matches this binary. |
| `pins mcp` | the agent setup, for an agent that uses MCP tools (Claude Code) | An MCP server that gives the agent the commands as tools. |
| `pins watch` | the agent setup (Claude Code), or you | The watcher. |
| `pins session-start` | the agent setup, as a hook (Claude Code) | Links a resumed conversation to the sessions it used. |
| `pins install`, `uninstall`, `update`, `purge` | you | Changes agent setups, or deletes every session. |

`pins mcp` doesn't reimplement the commands: each tool call runs the matching command line in the same process and
returns what it printed. A tool therefore prints exactly what its command prints, and the two skills, one for the tools
and one for the commands, describe the same output.

## Data directory

pins keeps everything in one directory: `$PINS_HOME` if set, else `$XDG_STATE_HOME/pins`, else `~/.local/state/pins`.
Only your user can read it (mode 0700).

```
<data directory>/
├── sessions/
│   └── <id>/                one directory per session kept on disk
│       ├── counter          the last pin number handed out
│       ├── <N>.md           one file per open pin, holding its Markdown text
│       ├── events           what you did in the TUI, one JSON object per line
│       └── .lock            the session's file lock
├── run/<id>.sock            the Unix socket of the TUI holding memory session <id>
├── agents/
│   ├── <PID>-<start time>         the sessions a running agent has used, one per line
│   └── <PID>-<start time>.watch   the PID and start time of that agent's watcher
├── watchers/<id>/<PID>-<start time>   one empty file per watcher following session <id>
├── settings.json            the TUI's settings: the bell and copy on select
├── installed.json           the agents pins is installed for
└── claude/                  the Claude Code plugin, once pins is installed for Claude Code
```

Resolving a pin deletes its file, so a session directory holds only open pins. The TUI that resolved a pin keeps its
text for undo until it closes; after that, the events file records only that the pin was resolved.

Files under `agents/` and `watchers/` name a process by its PID and start time (`proc.Key` in the code). PIDs get
reused, but a PID together with a start time never repeats, so pins can tell whether that process still runs: it
reads `/proc` on Linux and calls `sysctl` on macOS. Files of processes that have ended are removed later: the TUI
removes those of ended watchers when it counts them, and `pins mcp` those of ended agents when it starts.

## Sessions and pins

**Session IDs** are words from the [EFF short word list](https://www.eff.org/dice) (1,296 words). Every word has a
unique three-letter prefix, and any two words differ by at least three edits, so a mistyped session ID never names
another session. Only words from the list are accepted, which also makes every session ID safe as a file name.
A new session claims a random ID by creating the session's directory, which fails if it already exists, so two programs
can't claim the same ID.

**Pin numbers** count up within a session. Adding a pin takes the session's file lock, writes the new number to
`counter`, and only then writes the pin's file. A crash between the two skips a number instead of handing one out
twice.

**Architecture Invariant:** a pin number is never reused within its session, so `#3` always means the same pin.

**Writes are atomic.** Every file is written to a temporary file in the same directory and then renamed into place,
so a reader sees either the old content or the new, never part of it. The events file is append-only instead, and a
reader leaves a line that doesn't end in a newline yet for its next read.

**Changes are serialised.** Adding, editing and resolving a pin, and appending an event, hold an exclusive lock
(`flock`) on the session's `.lock` file. Reads take no lock, since atomic writes already keep them consistent.

**Edits are checked.** An agent's edit can't bring back a pin that is already resolved: the check and the write happen
under the lock. The TUI's own edits, which tick checkboxes, are a compare-and-swap: the TUI saves only if the pin still
holds the text it last read, and otherwise says the pin changed in the meantime. A tick therefore never undoes an edit
the agent made a moment before.

**Architecture Invariant:** only you delete sessions, by answering yes to the TUI's question about idle sessions or by
running `pins purge`. No command an agent runs deletes a session.

## TUI

The TUI is built with [Bubble Tea](https://github.com/charmbracelet/bubbletea). Every 250 ms it polls the session and
compares the pins it finds with the ones on screen:

- A pin number higher than any seen before is a new pin, and rings the bell if you turned the bell on.
- A pin whose text changed is marked `edited`, unless the TUI made the change itself.
- A pin that is gone was resolved elsewhere, by the agent or another TUI; the focus moves to the pin that took its
  place.
- A session that no longer exists shows "Session deleted".

Pins are rendered as Markdown by [Glamour](https://github.com/charmbracelet/glamour). Checkboxes are Markdown task list
items (`- [ ]`): the TUI finds them in the pin's text with [goldmark](https://github.com/yuin/goldmark) and ticks one by
changing its `[ ]` to `[x]`.

When the TUI starts, it looks for sessions on disk with no change for over 30 days, judged by their directory's
modification time, and asks whether to delete them. Answering no restarts their 30 days.

Copying sends the text to the terminal with OSC 52, which also works over SSH, and to the first clipboard tool it finds
of `pbcopy`, `wl-copy` and `xclip`, for a local tmux that doesn't pass OSC 52 on.

## Watcher

The TUI appends each action you take that the agent should know about to the session's events file, as one of four
events: `resolved`, `restored` (undo), `message`, or `edited`, which carries the change as a unified diff. A resolve can
carry a message too. Only your actions are recorded; the agent already knows what it did.

A watcher polls the events file every 250 ms, reading on from where it stopped, and prints each new event as a line:

```
cymbal: #3 resolved by the user
cymbal: message from the user about #2, #4: Use Postgres, and keep the old table
cymbal: #5 edited by the user:
  @@ -3,2 +3,2 @@
   - [ ] add users.email
  -- [ ] drop legacy_id
  +- [x] drop legacy_id
```

A new watcher starts at the end of the file, so it reports only what you do from then on. It exits only when nothing
reads its output any more, since an agent might never restart a watcher that stopped.

While a watcher follows a session, it keeps a file in `watchers/<id>/`. The TUI counts the watchers that are still
running and shows the number in its header. Sending a message needs at least one watcher, since otherwise the message
would reach no one.

For the watcher's lines to reach your agent, the agent setup starts `pins watch` beside the agent and passes each line
it prints to the agent. Nothing tells the watcher which sessions to follow, so it finds the agent process it runs
under and follows the sessions linked to that process in `agents/`. Each pins command the agent runs through its setup
links the session it names to the agent process, and the watcher reads the links on every poll, so it follows every
session the agent uses.

If the watcher never started, or has stopped, each command's result carries a note that tells the agent what to do:
load the pins skill, which starts the watcher, or ask you to restart the agent. When a conversation is resumed in a new
agent process, a hook finds the sessions the conversation used, links them to the new process, and asks the agent to
load the skill. When the conversation is cleared, the hook removes the links, since the new conversation never used
those sessions.

For now, only the Claude Code setup does this. There, the watcher is a plugin monitor that Claude Code starts the first
time the agent loads the pins skill; the agent process is the nearest ancestor process named `claude`; the links and
notes come from the MCP server (`pins mcp`); and the hook is the plugin's `SessionStart` hook (`pins session-start`),
which reads the sessions from the conversation's transcript.

With other agents, nothing starts a watcher: your agent learns which pins you resolved only when it runs `pins ls`,
and the TUI can't send it messages. You can still run `pins watch -s <id>` yourself to follow a session from another
terminal.

## Memory sessions

A memory session keeps its pins in the TUI process and never writes them to disk. Closing the TUI deletes it, after
asking if pins are still open. The TUI listens on a Unix socket, `run/<id>.sock`, kept in the data directory rather
than in a temporary directory because a sandboxed agent may have a `$TMPDIR` of its own.

Agent commands need no flag for memory sessions: given a session ID, they look for the session on disk first, then for
a TUI listening on its socket. Each connection carries one JSON request and one JSON response, with a 5-second timeout
on both sides. A socket that nothing answers on means the TUI has closed, and commands report an unknown session.

## Agent setups

`pins install --agent <agent>` sets pins up for one agent. It writes the pins skill where that agent reads skills,
and changes the agent's settings so it can run pins without asking you each time. The skill is a Markdown file of
instructions that tells the agent when to pin and how; the agent loads it when you turn pins on. There are two skills
with the same rules: one for an agent that runs `pins` commands, and one for an agent that uses the MCP tools. Both
are embedded in the binary, so `pins install` writes the version that matches it.

What install writes depends on the agent:

**Claude Code** gets pins as a plugin made of the skill, the MCP server (`pins mcp`), the watcher monitor
(`pins watch`) and the `SessionStart` hook. `pins install --agent claude` writes the plugin to
`<data directory>/claude` as a local plugin marketplace, with the path of the `pins` binary filled in, and runs
`claude plugin marketplace add` and `claude plugin install`, which register it in `~/.claude/settings.json`. It also
adds one permission rule there, `mcp__plugin_pins_pins__*`, so the tools run without asking. Claude Code runs a
plugin's MCP servers and monitors outside its sandbox, so no sandbox setting is needed.

**Codex** gets the command skill in `~/.agents/skills/pins` and a rules file, `~/.codex/rules/pins.rules`, that lets
it run the agent commands outside its sandbox without asking: the data directory is outside the workspace, and
`pins pane` runs tmux. `pins purge` still asks.

**Gemini CLI** reads the same skill folder and needs nothing else, since it runs commands outside a sandbox by default.

`pins install`, `uninstall` and `update` first work out every change as a plan, show it, and apply it only after you
confirm. Steps already in place are left out, so running install twice changes nothing. `installed.json` records which
agents pins is installed for: `update` brings each of them up to date after you upgrade pins, and `uninstall` keeps a
skill folder that another installed agent still reads. Uninstall removes what install added, so the agent's settings
end up as they were before.

Each skill has a version number, which the agent passes to `pins check` before it first uses pins. An older skill than
the binary accepts gets a message to ask you for `pins update`; a newer one, to ask you to upgrade pins. The TUI also
shows a notice when an installed agent setup differs from the one in the binary.

## Code map

Paths and names here aren't links, so they don't go out of date; search the repository for them.

- `cmd/pins`: the `main` package. Connects the command line to the real terminal, environment and programs.
- `embed.go`: embeds the skills and the agent integrations in the binary, and holds the skill versions
  (`SkillVersion`, `MinSkillVersion`).
- `internal/cli`: the command line: `Run`, the help text and every command. `Env` is everything a command uses from
  outside (input and output, environment variables, running programs, finding the agent process), so tests can
  replace it. `claude.go` holds what only the Claude Code setup uses: the MCP command, the `SessionStart` hook, and
  finding the agent process.
- `internal/store`: the data directory: sessions, pins, events, idle sessions, agent links, watcher records, settings
  and the session ID word list.
- `internal/memory`: memory sessions: the session the TUI holds, its socket server, and the client agent commands use.
- `internal/session`: finds a session by its ID, on disk or in a running TUI.
- `internal/tui`: the TUI. `tui.go` holds the model, its keys and the polling; `render.go` draws pins; `pinview.go`
  and `controls.go` show a pin in full with its checkboxes; `dialog.go` is the message dialog; `help.go` the help and
  its screen guide; `selection.go` copy on select; `effects.go` the clipboard and the bell.
- `internal/watch`: the watcher.
- `internal/mcp`: the MCP server: the tools and the command line each one runs.
- `internal/install`: agent setups: the plans for install, uninstall and update, with a file of its own for an agent
  that needs more code (`claude.go`).
- `internal/proc`: process lookup: a process's PID and start time, whether it still runs, and its nearest ancestor
  with a given name. One file each for Linux and macOS.
- `internal/diff`: the unified diff that an `edited` event carries.
- `internal/shell`: quoting for a POSIX shell.
- `agent-shared/`: integration material that isn't specific to one agent: the command skill (`skills/pins`), for an
  agent that runs `pins` commands (Codex, Gemini CLI).
- `agent-integration/<agent>/`: what only one agent's setup needs; `agent-integration/claude` holds the Claude Code
  plugin's templates: manifest, MCP server, monitor, hook and skill.
- `install.sh`: installs pins, or updates it, from a GitHub release. It downloads the archive for this OS and CPU,
  checks it against the release's SHA-256 checksums, and renames the new binary over the old one in `~/.local/bin`, so
  a pins that is running keeps its file. It finds the files by the names `.goreleaser.yaml` gives them. Its
  questions, about adding the folder to PATH and the one `pins update` asks after an update, are read from the
  terminal, since stdin carries the script; without a terminal it prints those steps instead.
- `scripts/bootstrap.sh`: installs the tools for working on pins that are missing (Go, git-cliff, GoReleaser, and
  tmux if you want it), after listing them and asking.
- `scripts/release.sh`, `cliff.toml`, `.goreleaser.yaml`, `.github/workflows/release.yml`: releases. The script
  writes `CHANGELOG.md` from the commit messages with git-cliff and tags the release; pushing the tag makes the
  workflow build the binaries and publish the GitHub release with GoReleaser.

**Architecture Invariant:** `store`, `tui`, `watch`, `session`, `memory`, `mcp` and `proc` name no agent. What only
one agent needs lives in `internal/install`, in files named for the agent such as `internal/cli/claude.go`, and in
that agent's folder under `agent-integration/`.

## Cross-cutting concerns

### Error handling

A command prints `pins: <message>` to stderr and exits with a non-zero code. When the data directory can't be written
to, usually because an agent's sandbox blocks it, the message says how to fix it: run `pins install` for that agent.

**Architecture Invariant:** a command that needs your answer fails instead of waiting when no terminal is attached:
`pins` without a command, and `purge`, `install`, `uninstall` or `update` without `--yes`. An agent that runs one by
mistake gets an error instead of hanging, and `pins` without a command creates no session first.

### Testing

Tests use a real data directory in a temporary folder (`PINS_HOME`), never an in-memory fake, since the store relies on
real rename and file-lock behaviour. TUI tests send the model messages, ticks included, and read its view. External
programs (tmux, `claude`) and the agent process lookup go through `cli.Env` and `install.Installer`, so tests run
without tmux or an agent installed.
