# Changelog

All notable changes to pins. The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/):
one section per release, listing the commits since the release before it, newest first.

## [v0.6.0] - 2026-12-03

### Start the README with how to install pins, list its features, and describe its architecture ([94ebd56](https://github.com/Hokid/pins/commit/94ebd56))

- The README now starts with the install steps, then lists the features, then which platforms and agents are tested
  and the known limitations, under `Project status`. It speaks of your agent, and names an agent only for what works
  with that agent alone.
- `docs/architecture.md` describes how pins works inside: its programs, where it keeps your pins, how what you do in
  the TUI reaches your agent, and what `pins install` changes for each agent, with a map of the code. The README
  links it under `Documentation`.

### Install and update pins with a script ([5d58208](https://github.com/Hokid/pins/commit/5d58208))

- `curl -fsSL https://raw.githubusercontent.com/Hokid/pins/main/install.sh | sh` installs the latest release of pins
  for Linux or macOS, or updates it, after checking it against the release's checksums. It puts `pins` in
  `~/.local/bin`; `PINS_INSTALL_DIR` and `PINS_VERSION` pick another folder or release.
- If that folder isn't on your PATH, the script asks before adding it to your shell's startup file. After an update,
  it runs `pins update`, which asks before it brings your agent setups up to date.
- When pins is older than your agent's skill, `pins check` now suggests the install script as well as `go install`.

### Add a script that installs the tools for working on pins ([1043183](https://github.com/Hokid/pins/commit/1043183))

- `scripts/bootstrap.sh` lists the tools for working on pins: Go, git-cliff and GoReleaser, and tmux if you want it.
  It asks before it installs the ones that are missing, and leaves the installed ones as they are.
- Go comes from go.dev into `/usr/local/go`, git-cliff and GoReleaser are their official release binaries, checked
  against their checksums, in `~/.local/bin`, and tmux comes from the system's package manager.

### Publish each release on GitHub, with binaries and its changelog ([a419907](https://github.com/Hokid/pins/commit/a419907))

- Pushing a version tag publishes a GitHub release with pins binaries for Linux and macOS, on amd64 and arm64, and
  the release's changelog section as its notes.
- `CHANGELOG.md` is now written only when a release is made: one section per version, with its date, listing each
  commit since the release before it with a link to the commit. The entries from v0.1.0 to v0.5.0 are grouped under
  their releases.
- `scripts/release.sh vX.Y.Z` prepares a release: it writes the changelog, commits it and tags that commit.

## [v0.5.0] - 2026-12-02

### Tick a pin's checkboxes in the TUI, and tell the agent with a diff ([b9276f1](https://github.com/Hokid/pins/commit/b9276f1))

- In a pin opened in full, `c` turns on the controls of its checkboxes (task list items, `- [ ]`). Tab and
  Shift+Tab move between them, and Space or a click on a checkbox ticks or unticks it. Controls start off, so a
  copy-on-select drag can still start on a checkbox. The controls' keys get a row of their own, apart from the pin's.
- A tick is saved in the pin's text as `- [x]`. If the agent changed the pin since the TUI read it, the tick is
  refused and the agent's text is kept.
- Ticked items are dimmed, in the list and in the full pin.
- `pins watch` reports the change as `#3 edited by the user:` followed by a unified diff, so the agent sees what
  changed.
- The skills tell agents that task lists can be ticked, and to apply the user's change before they edit the pin; the
  skill version is now 7. Codex and Gemini aren't told about ticks, so their skill asks them to check with the user
  before editing such a pin.
- The help lists the new keys and the click, and its screen guide shows a ticked item.

## [v0.4.0] - 2026-12-02

### Show how many pins are above the view, and go back to the top with a click ([36df93d](https://github.com/Hokid/pins/commit/36df93d))

- Once the pins are scrolled down, the line under the sort bar counts the pins above the view, as in
  `↑ 2 pins above, click to go to top`. A pin cut off at the top counts as above. At the top of the pins the line
  stays blank.
- A click on the line focuses the first pin and scrolls to the top, as `g` and Home do.
- The help lists the click, and its screen guide shows the line.

## [v0.3.0] - 2026-12-01

### Trim CLAUDE.md to what the code doesn't say ([6a4076f](https://github.com/Hokid/pins/commit/6a4076f))

- CLAUDE.md keeps only what the code can't tell: the commands a change must pass, the rules for the skills, agent
  material, tests, the help and the README, the commit messages that become changelog entries, and the terminology
  and wording rules.
- The architecture overview and the details already in package and function comments are gone, as are the
  changelog hook's mechanics, which the hook reports itself. The one fact missing from the code, why clicks don't
  use Lip Gloss's compositor hit-testing, is now a comment on the TUI's click regions.

### Sort the pins oldest or newest first in the TUI ([d69784c](https://github.com/Hokid/pins/commit/d69784c))

- A sort bar under the header shows the order of the pins: `[ Pin number ↑ ]` for the oldest first, the default,
  and `[ Pin number ↓ ]` for the newest first. `O` or a click on the button switches the order, keeping focus and
  the selected pins and scrolling to the focused pin. Each TUI start opens oldest first.
- Newest first, a new pin shows up at the top without moving focus. A view scrolled down from the top stays still
  while pins above it are added or resolved; at the top, new pins push the rest down.
- Moving, resolving and clicks go by position on screen: resolving a pin focuses the one that takes its place.
  Confirmations such as "Resolved #1, #3", the message dialog and what watchers report keep pin numbers in
  ascending order, as do `pins ls` and the agents' tools.
- The help lists the key and the click, and its screen guide describes the sort bar.

## [v0.2.0] - 2026-12-01

### Copy pin text by dragging over it, and focus a pin with a click ([71edb0e](https://github.com/Hokid/pins/commit/71edb0e))

- Copy on select, off by default: `s` turns it on or off, and the choice is remembered across restarts like the
  bell's. While it's on, dragging over a pin's text highlights it and copies it on release as plain text, without
  the borders, and the footer says "Copied 3 lines". The selection stays inside the pin it started in, and in the
  list inside the lines on screen; in the full pin, dragging past its top or bottom scrolls it. The highlight stays
  until the next key or click.
- The footer shows the state of copy on select beside the bell's, "copy on select: off · bell: off"; a narrow pane
  drops copy on select's first.
- A click on a pin's text focuses that pin, without scrolling the list. A double-click still opens it.
- The help lists the new key and mouse actions, and its screen guide describes the footer's new state.

### Keep the full pin open while writing about it, and draw dialog hints inside the box ([b1ba181](https://github.com/Hokid/pins/commit/b1ba181))

- `a` in the full pin opens the message dialog under the pin instead of closing it, so the pin stays readable while
  you write. The pin keeps its colours, its border turns grey as the keys go to the message, and the wheel scrolls it.
  `Enter` and `Esc` go back to the pin; `ctrl+r` sends, resolves and closes both. In a pane too short for both, the
  message dialog shows alone; if the pin is resolved elsewhere meanwhile, the message dialog stays with its text.
- The key hints of every dialog (message, full pin, help) moved from under the box into it, under a divider, with
  the keys bold in the accent colour and what they do in the normal text colour. Under the box they were the same
  grey as the greyed screen behind and blended into it.

### Let agents edit a pin's text ([f86d697](https://github.com/Hokid/pins/commit/f86d697))

- `pins edit -s <id> <n> [text]` and the MCP tool `edit` replace an open pin's whole text and keep its number. They
  print `#3 edited`; a resolved pin fails with `#3 is already resolved`. The text comes from the arguments or stdin,
  as with `pins add`, and works on memory sessions too.
- The TUI marks a pin whose text changed while it is open `edited`, in the list and in the full pin's title, until it
  closes, and shows the new text at once.
- Resolving takes the session's lock and returns the text it removed, so an edit can't bring back a pin resolved at
  the same moment, and undo restores the pin as it was when resolved, even if an agent edited it just before; such a
  pin comes back marked `edited`.
- Both skills teach `edit` (skill version 6; run `pins update`), and Codex's rules allow `pins edit`.

### Add a changelog that git hooks keep up to date on main ([b2cbd82](https://github.com/Hokid/pins/commit/b2cbd82))

- CHANGELOG.md lists every commit on main, newest first: the subject as a heading under the date it landed, the
  body as written, without trailers. It starts with this commit; the history before it built v0.1.0.
- The post-commit hook adds the entry to the commit it describes, and amending the message rewrites it. post-merge
  logs the merged commits, in the merge commit or, after a fast-forward, in an "Update changelog" commit.
- A commit that edits CHANGELOG.md keeps its own entry, and a commit that changes only files marked export-ignore
  gets none. With uncommitted changelog edits or during a multi-commit cherry-pick the hook skips;
  `.githooks/changelog.sh add <commit>` catches up.
- `git config core.hooksPath .githooks` enables the hooks once per clone; CLAUDE.md has the rule.

## [v0.1.0] - 2026-11-28

### Init commit ([bd3568c](https://github.com/Hokid/pins/commit/bd3568c))

[v0.6.0]: https://github.com/Hokid/pins/compare/v0.5.0...v0.6.0
[v0.5.0]: https://github.com/Hokid/pins/compare/v0.4.0...v0.5.0
[v0.4.0]: https://github.com/Hokid/pins/compare/v0.3.0...v0.4.0
[v0.3.0]: https://github.com/Hokid/pins/compare/v0.2.0...v0.3.0
[v0.2.0]: https://github.com/Hokid/pins/compare/v0.1.0...v0.2.0
[v0.1.0]: https://github.com/Hokid/pins/releases/tag/v0.1.0
