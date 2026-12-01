# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

pins lets an AI coding agent pin its questions, approvals and notes for the human into a TUI running in another
terminal pane.

## Commands

```bash
go build ./...
go test ./...
go test -race ./...                           # what a change must pass, with the two lines below
go vet ./... && gofmt -l .
GOOS=darwin go build ./...                    # the macOS process lookup only builds there
go test ./internal/store -run '^TestName$'    # single test
PINS_HOME=$(mktemp -d) go run ./cmd/pins      # TUI against a throwaway data directory
git config core.hooksPath .githooks           # once per clone: commits on main write CHANGELOG.md (see Changelog)
```

## Architecture

- **One binary, three faces:** agent-facing subcommands (`internal/cli`), the human's Bubble Tea TUI
  (`internal/tui`), and for Claude Code an MCP server (`internal/mcp`, `pins mcp`) plus a watcher (`internal/watch`,
  `pins watch`) that its plugin starts. `pins mcp` answers each tool call by running the matching CLI command through
  `cli.Run`, so tools print exactly what the commands print.
- **Store root:** `$PINS_HOME`, else `$XDG_STATE_HOME/pins`, else `~/.local/state/pins`.
- **Disk sessions:** a directory per session, a file per pin. Pin numbers come from a counter file updated under a
  file lock; pins are written to a temp file and renamed into place, so the TUI's polling never reads a partial pin.
- **Memory sessions** (`internal/memory`) exist only inside the TUI process, which serves them on a Unix socket at
  `<root>/run/<id>.sock`. `session.Open` resolves `-s <id>` to a disk session or a live socket, so agent commands
  need no mode flag. The TUI works on a `tui.Session`, implemented by `store.DiskSession` and `memory.Session`.
- **Events:** each resolve, undo and message in the TUI is one JSON line in the session's `events` file (or kept in
  memory for a memory session). Agents' commands never write events, so the watcher reports only the human's actions.
- **Watcher pairing:** Claude Code gives its MCP servers and monitors no session ID. Both find their nearest `claude`
  ancestor process (`internal/proc`, through `cli.Env.Agent`) and meet in `<root>/agents/<pid>-<start time>`, where
  the MCP server lists the sessions it used and the watcher records itself. `pins watch -s <id>` follows given
  sessions without any agent. The Claude Code-specific CLI code (the MCP server's wiring, the restart note, the
  SessionStart hook) is in `internal/cli/claude.go`.
- **Watchers:** "watcher" is the term for any `pins watch` process. Each records itself in
  `<root>/watchers/<id>/<pid>-<start time>` while it follows a session; the TUI shows the count of live ones and
  sends messages only when there is at least one.
- **Resumed conversations:** the plugin's SessionStart hook (`pins session-start`) links the sessions a resumed
  conversation used (read from its transcript) to the new Claude Code process and wakes the agent to load the skill,
  which starts the watcher; after `/clear` it drops the links.
- **TUI** (`internal/tui`): rereads the session from the store every 250 ms, so agents' `pins add`/`edit`/`resolve`
  show up without any notification channel; a pin whose text changed meanwhile is marked `edited` until the TUI
  closes. The sort bar under the header (`sort.go`) shows the oldest or the newest pin first, for this TUI run only;
  the model keeps its pins in that screen order, so focus, movement and clicks go by screen position, while pin numbers
  in confirmations, events and every command's output stay in number order.
  A pin shows at most `pinLines` lines; the full text opens in a dialog (`pinview.go`). Dialogs (message, full
  pin, help) are drawn over the screen by `overlay`, and `View` dims everything behind an open one; a message dialog
  opened from the full pin keeps a link back to it and is drawn under it by `stack`. Copy on select
  (`selection.go`) maps the pointer to a line and column of a pin's rendered text, in the list or the full pin, and
  copies the plain text between the press and the release. Clickable areas (Resolve, pin numbers) are recorded while
  laying out the pins and matched against the click after subtracting the scroll offset; Lip Gloss's compositor
  hit-testing isn't used because the body scrolls.
  Glamour's document margin is turned off, since pins supply their own padding. The help dialog's screen guide draws
  its sample screen with the same `headerLine`, `sortBar`, `drawPin` and `footerLine` functions as the real screen, so
  it can't drift from it.
- **Install** (`internal/install`) builds a plan of steps, which the CLI prints and applies after confirmation. For
  Claude Code it writes the plugin as a local marketplace in `<root>/claude`, runs `claude plugin marketplace add` and
  `claude plugin install`, and adds one MCP allow rule; for Codex and Gemini it writes the CLI skill (and Codex's
  rules file). `<root>/installed.json` records the agents, so `pins update` knows what to refresh and uninstall keeps
  `~/.agents/skills/pins` while another agent still uses it. pins's own `settings.json` edit is made when its step
  runs, after the `claude` commands rewrote the file, with `sjson`, then laid out like Claude Code writes it.
- **`embed.go`** (repo root) bundles `agent-shared/` and `agent-integration/` into the binary, so what install writes
  always matches the binary. It must stay at the root: `go:embed` can't reach parent directories.

## Rules

- The two skills are the agents' only documentation: `agent-shared/skills/pins/SKILL.md` (the CLI, for Codex and
  Gemini) and `agent-integration/claude/skills/pins/SKILL.md` (the MCP tools, in the Claude Code plugin). Any change
  to commands, tools, flags or output updates both in the same change, and raises `SkillVersion` in `embed.go`
  together with the version in each skill's check step (a test checks they agree). Raise `MinSkillVersion` too only
  when the change breaks what an older skill tells agents to do. Keep the frontmatter to the standard `name` and
  `description`.
- The CLI skill shows agents plain `pins …` commands with single-quoted text, never heredocs, pipes or `$(...)`:
  permission rules stop matching a command that has a redirect.
- Adding an agent-facing subcommand also means adding it to Codex's allow list (`codexRules` in `internal/install`)
  and, if Claude Code should use it, a tool in `internal/mcp`; the plugin's allow rule already covers every tool.
- pins writes no sandbox settings for any agent: Claude Code's MCP server and monitors run outside its sandbox, and
  Codex runs allowed commands outside its own, so pins needs none.
- `pins watch` must never exit on its own: Claude Code doesn't restart a monitor that exits.
- Integration material common to all agents goes in `agent-shared/`; only agent-specific material goes in
  `agent-integration/<agent>/` (the Claude Code plugin's files there are templates install fills in). Per-agent
  install logic (skill paths, plugin commands, permission rules) is Go code in `internal/install`.
- Deleting sessions always needs the human: the TUI's expiry prompt, or `pins purge` (y/n, or `--yes`). Agent-facing
  commands other than purge never delete sessions.
- Tests use `t.TempDir()` with `PINS_HOME`, never the real store, and no in-memory filesystem fakes: the store relies
  on real rename and file-lock behaviour. Expiry tests age a session by backdating its directory with `os.Chtimes`,
  since a session's last change is its directory's mtime. No snapshot/golden files.
- TUI tests drive the model directly (`Update` with messages, then read `View`), not through `teatest`, which has no
  stable release. Ticks and timeouts are Bubble Tea messages: tests send them instead of waiting. Clipboard and bell
  go through the model's effects interface, which tests replace with a fake.
- External programs (tmux, `claude`) go through `cli.Env.Exec` and `install.Installer.Claude`, and the agent process
  lookup through `cli.Env.Agent`; tests replace them, since tests run without tmux or Claude Code. The
  fake `claude` in the install tests edits `settings.json` the way the real commands do, empty objects included.
- The help dialog (`internal/tui/help.go`) lists every key and mouse action, and its screen guide every part of the
  screen: a new key, mouse action or screen element updates it.
- `README.md` is a short introduction for a first-time visitor; its GIFs are in `docs/assets/`. The guide to the TUI
  lives in the app's help dialog and the commands in `pins help`; the README points to them instead of repeating
  them. It describes the same steps as the help's `Getting started:` section (in "Using pins with your agent") and
  the same limits of the agent setups (in its introduction), so a change to one updates the other.
- Unix only (Linux, macOS). No Windows code paths or build tags.

## Changelog

`CHANGELOG.md` has an entry for every commit on `main`. The git hooks in `.githooks/` write it from the commit
message, so a normal commit never edits the file by hand:

- Before committing to main, check that `git config core.hooksPath` prints `.githooks`; set it if it doesn't. After
  the commit, `git show --stat HEAD` must list `CHANGELOG.md`.
- The commit message is the entry. The subject becomes a `###` heading under the day's `## yyyy-mm-dd`, and the body
  is copied as is, minus trailers. Write both for someone reading the changelog.
- The changelog ships with the public release, so a commit message on main names nothing that `git archive` leaves
  out (paths marked `export-ignore`). A commit that changes only such paths gets no entry.
- `post-commit` rewrites the new commit to include the entry, so the hash `git commit` prints is stale; read it from
  `git log -1`. Amending the message on main rewrites the entry as well.
- Merges into main log the merged commits, not the merge: a merge commit gets them added, and a fast-forward gets a
  follow-up `Update changelog` commit. Commits on other branches get no entry.
- A commit that changes `CHANGELOG.md` itself gets no generated entry. That is how to write one by hand.
- The hook skips, and says so, when `CHANGELOG.md` has uncommitted changes or a multi-commit cherry-pick or revert is
  running. Catch up with `.githooks/changelog.sh add <commit>...`, then commit the file.

## Terminology and wording

These rules apply to all user-facing text (the TUI, the CLI help, messages, install output), to both skills, and to
code identifiers and comments.

- **Terms.** A session is identified by its *session ID*: `<id>` in usage lines, `id` in code. "Word" refers only to
  the EFF short word list that session IDs are drawn from. What an agent pins is a *pin*, in every context: its data,
  its box in the TUI, and the code that draws it; no other noun ("card", "item", "entry") stands for it. A pin is
  identified by its *pin number* (`#N`). The other product terms are *resolve*, *restore*, *message*, *session*,
  *memory session*, *watcher* (any `pins watch` process following a session) and *agent setup* (what `pins install`
  writes for an agent). User-facing text calls the store root the *data directory*; `store` is the code's name for
  it.
- **Agent neutrality.** pins does not depend on a particular agent. The TUI, the CLI help, the messages of commands
  that are not agent-specific, the shared skill, and the packages `store`, `tui`, `watch`, `session`, `memory`,
  `mcp` and `proc` name no agent, in text, identifiers or comments. An agent may be named only in the values of
  `--agent`, which the CLI help's note on which agent setups are tested also uses; in the output of `install`,
  `uninstall` and `update`, which describe the change made for that agent; in that agent's material under `agent-integration/<agent>/` and its declaration in `embed.go`; and in Go code that
  serves only that agent, which lives in `internal/install` or in files named for the agent
  (`internal/cli/claude.go`).
- **Plain language.** Text uses the widely known term in preference to a coined or internal one. Each description
  states what the command, flag or key does and to what, and is understandable on its own, without the line before
  it: "Keep the session in memory only; it's deleted when the TUI closes", not "keeps it off disk"; "Remove pins
  from an agent", not "remove them again".
- **CLI help.** `pins help` follows the common layout: a one-line summary, a short description, a `Getting started:`
  section (setting pins up for an agent, starting a session, what the agent does from then on, and which agent setups
  are tested), then the `Usage:`, `Commands:`, `Flags:` and `Examples:` sections, with descriptions aligned in a
  second column and starting with a capital letter. Commands that only agent integrations run are left out of the command list and named in a closing
  line. A usage error prints `pins: <message>` followed by `Run 'pins help' for usage.`, never the whole help.
