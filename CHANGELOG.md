# Changelog

Every commit that lands on `main` adds an entry here, made from its commit message by
`.githooks/changelog.sh`; a commit that changes only files the release leaves out adds none. Newest first.

## 2026-12-01

### Copy pin text by dragging over it, and focus a pin with a click

- Copy on select, off by default: `s` turns it on or off, and the choice is remembered across restarts like the
  bell's. While it's on, dragging over a pin's text highlights it and copies it on release as plain text, without
  the borders, and the footer says "Copied 3 lines". The selection stays inside the pin it started in, and in the
  list inside the lines on screen; in the full pin, dragging past its top or bottom scrolls it. The highlight stays
  until the next key or click.
- The footer shows the state of copy on select beside the bell's, "copy on select: off · bell: off"; a narrow pane
  drops copy on select's first.
- A click on a pin's text focuses that pin, without scrolling the list. A double-click still opens it.
- The help lists the new key and mouse actions, and its screen guide describes the footer's new state.

### Keep the full pin open while writing about it, and draw dialog hints inside the box

- `a` in the full pin opens the message dialog under the pin instead of closing it, so the pin stays readable while
  you write. The pin keeps its colours, its border turns grey as the keys go to the message, and the wheel scrolls it.
  `Enter` and `Esc` go back to the pin; `ctrl+r` sends, resolves and closes both. In a pane too short for both, the
  message dialog shows alone; if the pin is resolved elsewhere meanwhile, the message dialog stays with its text.
- The key hints of every dialog (message, full pin, help) moved from under the box into it, under a divider, with
  the keys bold in the accent colour and what they do in the normal text colour. Under the box they were the same
  grey as the greyed screen behind and blended into it.

### Let agents edit a pin's text

- `pins edit -s <id> <n> [text]` and the MCP tool `edit` replace an open pin's whole text and keep its number. They
  print `#3 edited`; a resolved pin fails with `#3 is already resolved`. The text comes from the arguments or stdin,
  as with `pins add`, and works on memory sessions too.
- The TUI marks a pin whose text changed while it is open `edited`, in the list and in the full pin's title, until it
  closes, and shows the new text at once.
- Resolving takes the session's lock and returns the text it removed, so an edit can't bring back a pin resolved at
  the same moment, and undo restores the pin as it was when resolved, even if an agent edited it just before; such a
  pin comes back marked `edited`.
- Both skills teach `edit` (skill version 6; run `pins update`), and Codex's rules allow `pins edit`.

### Add a changelog that git hooks keep up to date on main

- CHANGELOG.md lists every commit on main, newest first: the subject as a heading under the date it landed, the
  body as written, without trailers. It starts with this commit; the history before it built v0.1.0.
- The post-commit hook adds the entry to the commit it describes, and amending the message rewrites it. post-merge
  logs the merged commits, in the merge commit or, after a fast-forward, in an "Update changelog" commit.
- A commit that edits CHANGELOG.md keeps its own entry, and a commit that changes only files marked export-ignore
  gets none. With uncommitted changelog edits or during a multi-commit cherry-pick the hook skips;
  `.githooks/changelog.sh add <commit>` catches up.
- `git config core.hooksPath .githooks` enables the hooks once per clone; CLAUDE.md has the rule.
