# CLAUDE.md

## Commands

```bash
go test -race ./... && go vet ./... && gofmt -l .   # what a change must pass, with the line below
GOOS=darwin go build ./...                          # the macOS process lookup only builds there
PINS_HOME=$(mktemp -d) go run ./cmd/pins            # TUI against a throwaway data directory
git config core.hooksPath .githooks                 # once per clone: commits on main write CHANGELOG.md
```

## Rules

- The two skills are the agents' only documentation: `agent-shared/skills/pins/SKILL.md` (the CLI, for Codex and
  Gemini) and `agent-integration/claude/skills/pins/SKILL.md` (the MCP tools, in the Claude Code plugin). Any change
  to commands, tools, flags or output updates both in the same change and raises `SkillVersion` in `embed.go`. Keep
  the frontmatter to the standard `name` and `description`.
- The CLI skill shows agents plain `pins …` commands with single-quoted text, never heredocs, pipes or `$(...)`:
  permission rules stop matching a command that has a redirect.
- Adding an agent-facing subcommand also means adding it to Codex's allow list (`codexRules` in `internal/install`)
  and, if Claude Code should use it, a tool in `internal/mcp`.
- Integration material common to all agents goes in `agent-shared/`; only agent-specific material goes in
  `agent-integration/<agent>/`. Per-agent install logic (skill paths, plugin commands, permission rules) is Go code in
  `internal/install`.
- Deleting sessions always needs the human: the TUI's expiry prompt, or `pins purge` (y/n, or `--yes`). Agent-facing
  commands other than purge never delete sessions.
- Tests use `t.TempDir()` with `PINS_HOME`, never the real store, and no in-memory filesystem fakes: the store relies
  on real rename and file-lock behaviour. No snapshot/golden files.
- TUI tests drive the model directly (`Update` with messages, then read `View`), not through `teatest`, which has no
  stable release. Ticks and timeouts are Bubble Tea messages: tests send them instead of waiting.
- Tests run without tmux or Claude Code, so external programs (tmux, `claude`) go through `cli.Env.Exec` and
  `install.Installer.Claude`, and the agent process lookup through `cli.Env.Agent`, which tests replace.
- The help dialog (`internal/tui/help.go`) lists every key and mouse action, and its screen guide every part of the
  screen: a new key, mouse action or screen element updates it.
- `README.md` is a short introduction for a first-time visitor; its GIFs are in `docs/assets/`. The guide to the TUI
  lives in the app's help dialog and the commands in `pins help`; the README points to them instead of repeating
  them. It describes the same steps as the help's `Getting started:` section (in "Using pins with your agent") and
  the same limits of the agent setups (in its introduction), so a change to one updates the other.
- Unix only (Linux, macOS). No Windows code paths or build tags.

## Changelog

The git hooks in `.githooks/` write `CHANGELOG.md` from the messages of the commits that land on `main`, merged ones
included:

- Before committing to main, check that `git config core.hooksPath` prints `.githooks`; set it if it doesn't. After
  the commit, `git show --stat HEAD` must list `CHANGELOG.md`.
- The commit message is the entry: write the subject and the body for someone reading the changelog.
- The changelog ships with the public release, so a commit message names nothing that `git archive` leaves out (paths
  marked `export-ignore`).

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
  `uninstall` and `update`, which describe the change made for that agent; in that agent's material under
  `agent-integration/<agent>/` and its declaration in `embed.go`; and in Go code that serves only that agent, which
  lives in `internal/install` or in files named for the agent (`internal/cli/claude.go`).
- **Plain language.** Text uses the widely known term in preference to a coined or internal one. Each description
  states what the command, flag or key does and to what, and is understandable on its own, without the line before
  it: "Keep the session in memory only; it's deleted when the TUI closes", not "keeps it off disk"; "Remove pins
  from an agent", not "remove them again".
- **CLI help.** `pins help` follows the common layout: a one-line summary, a short description, a `Getting started:`
  section (setting pins up for an agent, starting a session, what the agent does from then on, and which agent setups
  are tested), then the `Usage:`, `Commands:`, `Flags:` and `Examples:` sections, with descriptions aligned in a
  second column and starting with a capital letter. Commands that only agent integrations run are left out of the
  command list and named in a closing line. A usage error prints `pins: <message>` followed by
  `Run 'pins help' for usage.`, never the whole help.
