---
name: pins
description: Pin questions, approval requests and notes for the user into the pins TUI running in another terminal pane, where they work through them one at a time. Use when the user turns pins on, gives a pins session ID, or asks to pin something.
---

# pins

`pins` keeps what the user has to deal with (questions, approval requests, notes to keep in mind) as pins in a
terminal UI next to this conversation. The user works through them one at a time and resolves each when done, instead of
scrolling back or asking you to repeat yourself.

## When to pin

- Only after the user turns pins on in this conversation (asks to use pins, or gives you a session ID), or when they
  ask you to pin something specific.
- Once pins are on, pin **each** question, approval request or note-to-keep-in-mind you raise as **its own** pin. Still
  write it in your reply as usual, and cite its number: "**#3** Which database should we use?"
- When the user asks you to pin something in their own words, pin it as they describe it.
- Don't pin progress updates, summaries, or anything that needs no action from the user.

## Starting

- Before your first pins command in a conversation, run `pins check --skill 7`. It checks that this skill matches
  the installed `pins`. Anything but `ok` means don't use pins: tell the user what it printed (usually to run
  `pins update`). An `ok` that mentions a newer skill is fine to use; pass that note on to the user once.
- If the user gave you a session ID, use it.
- Otherwise run `pins new` and tell the user to open the session in another pane: `pins -s <id>`.
- Open the pane yourself with `pins pane` only when the user asks. If it can't, it prints the command for the user.
- Use a memory session (`pins pane --memory`) only when the user asks for one: its pins vanish when the user closes
  the TUI.
- Pass `-s <id>` on every command, before the text.

## Commands

| Command | Prints |
|---|---|
| `pins new` | the new session ID |
| `pins add -s <id> '<text>'` | the pin's number, e.g. `#3` |
| `pins edit -s <id> 3 '<text>'` | `#3 edited` |
| `pins ls -s <id>` | one line per open pin, `#N <first line>`, or `No open pins.` |
| `pins resolve -s <id> 3 5` | one line per pin: `#3 resolved` or `#3 already resolved` |
| `pins pane [-s <id>] [--memory]` | the session ID, then whether a tmux pane opened |

Pin text is Markdown and is shown rendered. Make the first line a short summary: `ls` shows only that line. A task
list (`- [ ] …`) shows checkboxes the user can tick in the TUI, for picking options or tracking steps.

When what a pin asks or says changes (the user answered part of a question, or you got a detail wrong), edit it with
`pins edit` rather than pinning it again: it keeps its number, and the TUI marks it `edited`. `pins edit` replaces the
whole text, so pass all of it, and say in your reply what changed: "**#3** now asks only about the schema". A
resolved pin can't be edited; pin the new text if it still needs the user.

Ticking a checkbox in the TUI changes the pin's text, and you aren't told. Before you `pins edit` a pin with
checkboxes, ask the user which ones they ticked, or your edit undoes their ticks.

Pass the text of `pins add` and `pins edit` as one single-quoted argument, even across several lines. Single quotes
keep backticks and `$` as they are; write a literal `'` as `'\''`. Don't use a heredoc, a pipe or `$(...)`: sandboxes
and permission rules only recognise a plain `pins` command, so those forms get blocked or prompt the user every time.

```bash
pins add -s aardvark 'Approve the schema change

- add `users.email` (unique)
- drop `orders.legacy_id`'
```

## Rules

- Resolve a pin only when the user says so in chat ("#3 is done"). They often resolve it in the TUI first, so
  `already resolved` is expected and fine.
- Run `pins ls -s <id>` before you refer to open pins: the user may have resolved some in the TUI without telling
  you.
- Never run `pins purge` unless the user asks for it. Add `--yes` only after they explicitly confirmed in this
  conversation.
- Never run `pins` without a subcommand: that opens the user's TUI and needs their terminal.
- Pin numbers are never reused within a session, so `#3` always means the same pin.

## Errors

- `unknown session`: the session ID is wrong, or the session was deleted. Ask the user for the right session ID, or
  create a new session and tell them its ID.
- `the data directory … is not writable`: your sandbox blocks pins. Show the user the message; the fix is for them to
  run `pins install --agent <agent>`.
- Never run `pins install`, `pins uninstall` or `pins update` yourself: they change the user's agent settings. Tell
  the user the command instead.
