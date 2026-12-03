# pins

Don't lose track of what matters while you work with a coding agent.

<table>
  <tr>
    <td width="50%"><img src="docs/assets/full-loop.gif" alt="An agent pins a question, an approval and a note into the pins TUI beside it; the user answers the question with a message and resolves the approval, and the agent replies to both"></td>
    <td width="50%"><img src="docs/assets/tui-tour.gif" alt="The pins TUI: pins arrive, a long pin opens in full and two of its checkboxes are ticked, two pins are resolved together and restored, and the help opens with its guide to the screen"></td>
  </tr>
</table>

Your agent pins its questions, approvals and notes to a TUI in a separate terminal window or pane, where they stay
in view instead of scrolling away with the chat. There you resolve each pin once it's dealt with, or send the agent a
message back.

## Quick start

To install or update pins, run the install script:

```sh
curl -fsSL https://raw.githubusercontent.com/Hokid/pins/main/install.sh | sh
```

Or install it with Go 1.27 or newer:

```sh
go install github.com/hokid/pins/cmd/pins@latest
```

Then set pins up for your agent: claude, codex or gemini.

```sh
pins install --agent claude
```

After you update pins with Go, run `pins update` to bring your agent setups up to date.

## Features

- **Numbered pins.** The agent pins each question, approval and note on its own and cites its number in the chat,
  like **#3**. Numbers are never reused, so #3 always means the same pin.
- **Live updates.** New pins show up in the TUI as soon as the agent adds them, with their Markdown rendered, and can
  ring the bell. In tmux, the agent can open the TUI in a pane beside the chat.
- **Resolve and undo.** Resolve a pin, or several selected together, with a key or a click, and undo it if you change
  your mind. You can also tell the agent "#3 is done".
- **Messages to your agent.** Write your agent a message about one or more pins from the TUI, and resolve them in
  the same step if you like. Your agent hears your messages and the pins you resolve as they happen. For now, only
  with Claude Code.
- **Checkboxes.** Your agent can pin a checklist for you to pick options or track steps, and you tick it in the TUI.
  Your agent is told what you ticked; for now, only with Claude Code.
- **Edited pins.** When a question changes, the agent edits its pin instead of pinning it again. The pin keeps its
  number and is marked `edited`.
- **Sessions.** Sessions are saved on disk, so you can come back to one later by giving the agent its session ID. A
  memory session is kept in memory only, and is deleted when the TUI closes.
- **Session cleanup.** Agents never delete sessions. The TUI offers to delete sessions idle for over 30 days, and
  `pins purge` asks before it deletes them all.
- **Keyboard and mouse.** Use the TUI with either. Copy a session ID or a pin number with a key or a click, or any
  text by selecting it with copy on select, also over SSH.
- **Install, update, uninstall.** `pins install` lists every change it will make to your agent's settings and asks
  first. `pins update` brings the setup up to date after you upgrade pins, and `pins uninstall` removes it.

## Project status

pins is a young project, so expect changes.

| Platform | Status |
|---|---|
| Linux | Tested |
| macOS | Untested |
| Windows | Not supported |

| Agent | Status |
|---|---|
| Claude Code | Tested |
| Codex | Untested |
| Gemini CLI | Untested |

### Known limitations

- Only some agent setups tell your agent what you do in the TUI. Elsewhere, your messages and ticked checkboxes can't
  reach your agent, and it learns which pins you resolved only when it lists them. This is the case with Codex and
  Gemini CLI.
- Your agent can't run pins inside a Docker sandbox, such as Gemini CLI's.
- Your agent can open the TUI for you only in tmux. Elsewhere, you open it yourself with `pins -s <id>`.

## Using pins with your agent

`pins install` gives your agent the pins skill: instructions that tell it when to pin and how. The skill does nothing
until you turn pins on in a conversation, in your own words:

| Ask your agent | What it does |
|---|---|
| "Use pins" | Creates a session and tells you its session ID |
| "Use pins in a split" | In tmux, also opens the TUI in a pane beside the chat |
| "Use pins session cymbal" | Pins into a session you already have open |
| "Pin that" | Pins what you point to, starting a session if there is none |
| "#3 is done" | Resolves pin #3, unless you already did in the TUI |

Open the session in another pane with `pins -s <id>`, unless the agent opened it for you. From then on, the agent pins
each question, approval and note as its own pin and cites its number in the chat, like **#3**. Resolve each pin in the
TUI once it's dealt with.

## Documentation

- In the TUI, press `?` for the keys and a guide to the screen.
- `pins help` lists every command.
- [docs/architecture.md](docs/architecture.md) describes how pins works inside: its programs, where it keeps your
  pins, how what you do in the TUI reaches your agent, and what `pins install` changes for each agent.

## Credits

Built with [Bubble Tea](https://github.com/charmbracelet/bubbletea), [Bubbles](https://github.com/charmbracelet/bubbles),
[Lip Gloss](https://github.com/charmbracelet/lipgloss) and [Glamour](https://github.com/charmbracelet/glamour).
Session IDs are drawn from the [EFF Short Wordlist 2](https://www.eff.org/dice) by the Electronic Frontier
Foundation, licensed under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/).
