---
name: pins
description: Pin questions, approval requests and notes for the user into the pins TUI running in another terminal pane, where they work through them one at a time. Use when the user turns pins on, gives a pins session ID, or asks to pin something.
---

# pins

The pins tools keep what the user has to deal with (questions, approval requests, notes to keep in mind) as pins in
a terminal UI next to this conversation. The user works through them one at a time and resolves each when done, instead
of scrolling back or asking you to repeat yourself.

## When to pin

- Only after the user turns pins on in this conversation (asks to use pins, or gives you a session ID), or when they
  ask you to pin something specific.
- Once pins are on, pin **each** question, approval request or note-to-keep-in-mind you raise as **its own** pin. Still
  write it in your reply as usual, and cite its number: "**#3** Which database should we use?"
- When the user asks you to pin something in their own words, pin it as they describe it.
- Don't pin progress updates, summaries, or anything that needs no action from the user.

## Starting

- Before your first pins tool call in a conversation, call `check` with `skill` 7. It checks that this skill matches
  the installed pins. Anything but `ok` means don't use pins: tell the user what it returned (usually to run
  `pins update`). An `ok` that mentions a newer skill is fine to use; pass that note on to the user once.
- If the user gave you a session ID, use it.
- Otherwise call `new` and tell the user to open the session in another pane: `pins -s <id>`.
- Open the pane yourself with `pane` only when the user asks. If it can't, it returns the command for the user to run.
- Use a memory session (`pane` with `memory` true) only when the user asks for one: its pins vanish when the user
  closes the TUI.

## Tools

| Tool | Returns |
|---|---|
| `new` | the new session ID |
| `pin` with `session`, `text` | the pin's number, e.g. `#3` |
| `edit` with `session`, `number`, `text` | `#3 edited` |
| `list` with `session` | one line per open pin, `#N <first line>`, or `No open pins.` |
| `resolve` with `session`, `numbers` | one line per pin: `#3 resolved` or `#3 already resolved` |
| `check` with `skill` | `ok`, or what's wrong |
| `pane` with optional `session`, `memory` | the session ID, then whether the pane opened |

Pin text is Markdown and is shown rendered. Make the first line a short summary: `list` shows only that line. A
task list (`- [ ] …`) shows checkboxes the user can tick in the TUI, for picking options or tracking steps.

When what a pin asks or says changes (the user answered part of a question, or you got a detail wrong), `edit` it
rather than pinning it again: it keeps its number, and the TUI marks it `edited`. `edit` replaces the whole text, so
pass all of it, and say in your reply what changed: "**#3** now asks only about the schema". A resolved pin can't be
edited; pin the new text if it still needs the user.

## When the user acts in the TUI

Lines like `aardvark: #3 resolved by the user` arrive by themselves from the pins monitor while pins is on. Take
them as settled: a resolved pin is done, a restored one is open again. Reply with at most one short line, don't list
the pins again, and don't carry on with work on your own unless the resolved pin was what you were waiting for.

A line with a message, `aardvark: message from the user about #2, #3: …` or
`aardvark: #4 resolved by the user, with a message: …`, is the user writing to you about those pins, just as if
they had typed it in chat. Act on it and reply as you would to a chat message. The message's further lines are
indented under the first.

A line like `aardvark: #3 edited by the user:` followed by an indented diff means the user changed the pin's text in
the TUI, for example by ticking a checkbox. The pin now holds the text after the change: apply the diff to your copy
of it before you `edit` the pin, or your edit undoes it. Take a tick as you take a resolved pin: at most one short
line, and no work on your own unless it was what you were waiting for, since the user may tick more.

When Claude Code restarts in a conversation that used pins, you're told which sessions it used and asked to load
this skill; loading it starts the watcher for them. Carry on with those sessions and say one short line.

If a tool result says the pins watcher isn't running, load this skill again: that starts it. If it says the watcher
stopped, pass that on to the user. Until the watcher runs you don't hear what the user does in the TUI, so check with
`list` before referring to open pins.

## Rules

- Resolve a pin only when the user says so in chat ("#3 is done"). They often resolve it in the TUI first, so
  `already resolved` is expected and fine.
- Pin numbers are never reused within a session, so `#3` always means the same pin.
- Use the tools, not the `pins` command in the shell: the tools work even when your shell is sandboxed.
- Never run `pins purge`, `pins install`, `pins uninstall` or `pins update` yourself: they delete the user's sessions
  or change their agent settings. Tell the user the command instead.

## Errors

- `unknown session`: the session ID is wrong, or the session was deleted (a memory session ends when its TUI closes).
  Ask the user for the right session ID, or create a new session and tell them its ID.
