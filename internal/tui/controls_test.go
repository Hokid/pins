package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

const checklist = "Approve the schema\n\n- [ ] add email\n- [ ] drop legacy\n- [ ] backfill"

// pinText is pin n's text in the store.
func (u *ui) pinText(n int) string {
	u.t.Helper()
	pins, err := u.store.List(u.id)
	if err != nil {
		u.t.Fatal(err)
	}
	for _, p := range pins {
		if p.N == n {
			return p.Text
		}
	}
	u.t.Fatalf("pin #%d isn't open", n)
	return ""
}

// rawLineWith is the first line of the rendered view, colours kept, whose text contains text.
func (u *ui) rawLineWith(text string) string {
	u.t.Helper()
	for _, l := range strings.Split(u.m.View().Content, "\n") {
		if strings.Contains(ansi.Strip(l), text) {
			return l
		}
	}
	u.t.Fatalf("no line contains %q:\n%s", text, u.screen())
	return ""
}

// dimmed reports whether text is drawn in dimStyle.
func (u *ui) dimmed(text string) bool {
	u.t.Helper()
	sample := dimStyle.Render("x")
	return strings.Contains(u.rawLineWith(text), sample[:strings.Index(sample, "x")]+text)
}

func TestControls_AreOffUntilCTurnsThemOn(t *testing.T) {
	u := open(t, checklist)

	u.press("o", "space", "tab", "space")
	off := u.screen()
	untouched := u.pinText(1)
	u.press("c")
	on := u.screen()
	focus := u.rawLineWith("add email")
	u.press("space")

	if !strings.Contains(off, "Controls  c turn on") || !strings.Contains(off, "Pin       r resolve  a message  Esc close") {
		t.Errorf("want the controls' keys on a row apart from the pin's:\n%s", off)
	}
	if untouched != checklist {
		t.Errorf("Tab and Space with controls off changed the pin to %q", untouched)
	}
	if !strings.Contains(on, "Controls  Tab next  Space activate  c turn off") {
		t.Errorf("want the keys of controls that are on:\n%s", on)
	}
	if !strings.Contains(focus, focusedBoxStyle.Render("[ ]")) {
		t.Errorf("want the first checkbox focused once controls are on:\n%s", focus)
	}
	if got, want := u.pinText(1), strings.Replace(checklist, "[ ] add", "[x] add", 1); got != want {
		t.Errorf("pin text after Space = %q, want %q", got, want)
	}
}

func TestControls_TabMovesTheFocusRoundAndSpaceTicksOrUnticks(t *testing.T) {
	u := open(t, checklist)

	u.press("o", "c", "tab", "space")
	second := u.pinText(1)
	u.press("space")
	unticked := u.pinText(1)
	u.press("tab", "tab", "space")
	wrapped := u.pinText(1)

	if want := strings.Replace(checklist, "[ ] drop", "[x] drop", 1); second != want {
		t.Errorf("after Tab and Space: %q, want %q", second, want)
	}
	if unticked != checklist {
		t.Errorf("after a second Space: %q, want the box unticked again", unticked)
	}
	if want := strings.Replace(checklist, "[ ] add", "[x] add", 1); wrapped != want {
		t.Errorf("Tab past the last checkbox, then Space: %q, want the first ticked", wrapped)
	}
}

func TestControls_CTurnsThemOffAgain(t *testing.T) {
	u := open(t, checklist)

	u.press("o", "c", "c", "space")

	if got := u.pinText(1); got != checklist {
		t.Errorf("Space after turning controls off changed the pin to %q", got)
	}
	u.wantOnScreen("Controls  c turn on")
}

func TestControls_SendTheTickToWatchersAsAnEditWithItsDiff(t *testing.T) {
	u := open(t, checklist)

	u.press("o", "c", "tab", "space")

	want := []string{"edited 1: @@ -3,3 +3,3 @@\n - [ ] add email\n-- [ ] drop legacy\n+- [x] drop legacy\n - [ ] backfill"}
	if got := u.events(); !slices.Equal(got, want) {
		t.Errorf("events = %q, want %q", got, want)
	}
}

func TestControls_ATickDoesNotMarkThePinEdited(t *testing.T) {
	u := open(t, checklist)

	u.press("o", "c", "space", "esc")
	u.refresh()

	if s := u.screen(); strings.Contains(s, "#1 edited") || !strings.Contains(s, "[✓] add email") {
		t.Errorf("want the tick shown and no edited mark:\n%s", s)
	}
}

func TestControls_AClickOnACheckboxTicksItOnlyWhileTheyAreOn(t *testing.T) {
	u := open(t, checklist)

	u.press("o")
	u.click("add email", "[ ]")
	off := u.pinText(1)
	u.press("c")
	u.click("drop legacy", "[ ]")

	if off != checklist {
		t.Errorf("a click with controls off changed the pin to %q", off)
	}
	if got, want := u.pinText(1), strings.Replace(checklist, "[ ] drop", "[x] drop", 1); got != want {
		t.Errorf("after a click with controls on: %q, want %q", got, want)
	}
}

func TestControls_LeaveADragFromACheckboxToCopyOnSelectWhileTheyAreOff(t *testing.T) {
	u := open(t, checklist)
	u.press("s", "o")
	x0, y0 := u.cellOf("add email", "[ ]")
	x1, y1 := u.cellOf("add email", "email")

	u.drag(x0, y0, x1+len("email"), y1)

	if !slices.Equal(u.fx.copied, []string{"[ ] add email"}) {
		t.Errorf("copied %q, want the dragged-over text", u.fx.copied)
	}
}

func TestControls_RefuseATickOnTextThatChangedSinceItWasRead(t *testing.T) {
	u := open(t, checklist)
	u.resize(100, 30)
	u.press("o", "c")
	agents := checklist + "\n- [ ] announce"
	if err := u.store.Edit(u.id, 1, agents); err != nil {
		t.Fatal(err)
	}

	u.press("space")

	if got := u.pinText(1); got != agents {
		t.Errorf("pin text = %q, want the agent's edit kept", got)
	}
	u.wantOnScreen("#1 changed in the meantime; try again")
	if got := u.events(); len(got) != 0 {
		t.Errorf("events = %q, want none", got)
	}
}

func TestControls_AreNotOfferedWhenTheDrawnCheckboxesDontPairWithTheText(t *testing.T) {
	u := open(t, "Steps\n\n- [ ] run it\n\n```\n[ ] not a checkbox\n```")

	u.press("o", "c", "space")

	if got := u.screen(); strings.Contains(got, "Controls") {
		t.Errorf("want no controls row:\n%s", got)
	}
	if got := u.pinText(1); !strings.Contains(got, "- [ ] run it") {
		t.Errorf("pin text = %q, want it untouched", got)
	}
}

func TestControls_AreNotOfferedOnAPinWithoutCheckboxes(t *testing.T) {
	u := open(t, "Which database?\n\n- Postgres\n- SQLite")

	u.press("o")

	if got := u.screen(); strings.Contains(got, "Controls") || !strings.Contains(got, "│ r resolve  a message  Esc close") {
		t.Errorf("want the pin's keys alone:\n%s", got)
	}
}

func TestPin_DimsTheTextOfTickedItemsWrappedLinesIncluded(t *testing.T) {
	long := "drop the legacy column after the backfill has run on every replica and the reports moved"
	u := open(t, "Approve\n\n- [ ] add email\n- [x] "+long)

	if !u.dimmed("drop the legacy column") || !u.dimmed("on every replica") {
		t.Errorf("want the ticked item dimmed on both its lines:\n%q\n%q", u.rawLineWith("drop the"), u.rawLineWith("on every"))
	}
	if u.dimmed("add email") {
		t.Errorf("an unticked item is dimmed: %q", u.rawLineWith("add email"))
	}
}
