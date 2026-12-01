package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// listPin is the text of a pin holding the list items "line 1" to "line n".
func listPin(n int) string {
	var lines []string
	for i := range n {
		lines = append(lines, fmt.Sprintf("- line %d", i+1))
	}
	return strings.Join(lines, "\n")
}

// pinViewOpen reports whether the full view of a pin is on screen.
func (u *ui) pinViewOpen() bool {
	return strings.Contains(u.screen(), "r resolve  a message  Esc close")
}

func TestPin_LongerThanTenLinesShowsTenAndSaysHowManyAreHidden(t *testing.T) {
	u := open(t, listPin(15), listPin(11))

	s := u.screen()

	if !strings.Contains(s, "• line 10 ") || strings.Contains(s, "• line 11") {
		t.Errorf("want each pin cut after its 10th line:\n%s", s)
	}
	if !strings.Contains(s, " 5 more lines: o to open ") || !strings.Contains(s, " 1 more line ") ||
		strings.Count(s, "o to open") != 1 {
		t.Errorf("want the hidden line counts, with the hint to open on the focused pin only:\n%s", s)
	}
}

func TestPinView_OOpensTheFocusedPinInFullAndScrollsIt(t *testing.T) {
	u := open(t, listPin(60))

	u.press("o")
	top := u.screen()
	u.press("G")
	bottom := u.screen()
	u.press("k", "esc")
	closed := u.pinViewOpen()

	if !strings.Contains(top, "╭─ #1 ") || !strings.Contains(top, "• line 1 ") || !strings.Contains(top, "lines 1–24 of 60") ||
		!strings.Contains(top, "↑↓ scroll") {
		t.Errorf("full view at the top:\n%s", top)
	}
	if !strings.Contains(bottom, "• line 60") || !strings.Contains(bottom, "lines 37–60 of 60") {
		t.Errorf("full view after G:\n%s", bottom)
	}
	if closed {
		t.Errorf("Esc left the full view open:\n%s", u.screen())
	}
}

func TestPinView_ClosesOnEscQOrO(t *testing.T) {
	u := open(t, "one")

	for _, k := range []string{"esc", "q", "o"} {
		u.press("o")
		cmd := u.press(k)
		if u.pinViewOpen() || quits(cmd) {
			t.Errorf("%s: full view open %v, quit %v", k, u.pinViewOpen(), quits(cmd))
		}
	}
}

func TestPinView_RResolvesThePinAndAWritesAMessageAboutIt(t *testing.T) {
	u := open(t, "one", "two")

	u.press("j", "o", "r")
	resolvedOpen := u.pinViewOpen()
	u.wantOnScreen("Resolved #2, u to undo")
	u.press("o", "a")

	if u.isOpen(2) || resolvedOpen {
		t.Errorf("after r in #2's full view: #2 open %v, view open %v", u.isOpen(2), resolvedOpen)
	}
	if !strings.Contains(u.screen(), "Message about #1") || u.pinViewOpen() {
		t.Errorf("a in #1's full view should open the message dialog for #1 in its place:\n%s", u.screen())
	}
}

func TestPinView_ClosesWhenThePinIsResolvedElsewhere(t *testing.T) {
	u := open(t, "one", "two")
	u.press("o")

	if _, _, err := u.store.Resolve(u.id, 1); err != nil {
		t.Fatal(err)
	}
	u.refresh()

	if u.pinViewOpen() {
		t.Errorf("the full view of a resolved pin stayed open:\n%s", u.screen())
	}
	u.wantOnScreen("#1 is no longer open")
}

func TestClick_DoubleClickOnAnyPinOpensIt(t *testing.T) {
	u := open(t, "one", "two")
	at := time.Unix(1000, 0)
	u.m.now = func() time.Time { return at }

	u.click("two", "two")
	afterOne := u.pinViewOpen()
	at = at.Add(300 * time.Millisecond)
	u.click("two", "two")
	afterTwo := u.screen()
	u.press("esc")
	focusedTwo := u.focused(2)
	at = at.Add(time.Second)
	u.click("one", "one")
	at = at.Add(time.Second)
	u.click("one", "one")
	afterSlow := u.pinViewOpen()

	if afterOne {
		t.Error("a single click opened the full view")
	}
	if !strings.Contains(afterTwo, "╭─ #2 ") || !strings.Contains(afterTwo, "Esc close") || !focusedTwo {
		t.Errorf("a double click on unfocused #2 should open it and focus it:\n%s", afterTwo)
	}
	if afterSlow {
		t.Error("two clicks a second apart opened the full view")
	}
}

func TestPinView_WheelScrollsTheView(t *testing.T) {
	u := open(t, listPin(60))
	u.press("o")

	u.send(tea.MouseWheelMsg{Button: tea.MouseWheelDown})

	u.wantOnScreen("lines 4–27 of 60")
}

func TestHelp_ListsTheKeyAndTheDoubleClickThatOpenAPin(t *testing.T) {
	u := open(t, "one")
	u.resize(60, 40)

	u.press("?")

	u.wantOnScreen("o", "open the pin in full", "double-click")
}

func TestDialogs_DimEverythingBehindThem(t *testing.T) {
	u := open(t, "one")
	badge := idStyle.Render(idBadge(u.id))
	header := func() string { return strings.SplitN(u.m.View().Content, "\n", 2)[0] }

	closed := header()
	var behindDialogs []string
	for _, keys := range [][]string{{"?"}, {"o"}, {"a"}} {
		u.press(keys...)
		behindDialogs = append(behindDialogs, header())
		u.press("esc")
	}

	if !strings.Contains(closed, badge) {
		t.Fatalf("header without a dialog = %q, want the coloured badge", closed)
	}
	for i, h := range behindDialogs {
		if strings.Contains(h, badge) || !strings.Contains(ansi.Strip(h), u.id) {
			t.Errorf("header with dialog %d open = %q, want the session ID without the badge's colours", i, h)
		}
	}
}

func TestHelp_InAPaneTooNarrowForTheScreenGuideSaysSoInsteadOfCuttingIt(t *testing.T) {
	u := open(t, "one")
	u.resize(40, 30)

	u.press("?", "tab")

	u.wantOnScreen("Help: Screen guide", "The screen guide needs 51 columns;", "widen the pane to see it.")
	for _, line := range strings.Split(u.screen(), "\n") {
		if ansi.StringWidth(line) > 40 {
			t.Errorf("line wider than the 40-column pane: %q", line)
		}
	}
}

func TestDialogs_WrapTheirHintsToFitANarrowPane(t *testing.T) {
	u := open(t, listPin(60))
	u.resize(40, 16)

	for _, keys := range [][]string{{"?"}, {"o"}} {
		u.press(keys...)
		s := u.screen()
		u.press("esc")

		if !strings.Contains(s, "↑↓ scroll") || !strings.Contains(s, "Esc") {
			t.Errorf("after %v, want the scroll and close hints:\n%s", keys, s)
		}
		for _, line := range strings.Split(s, "\n") {
			if ansi.StringWidth(line) > 40 {
				t.Errorf("after %v, line wider than the 40-column pane: %q", keys, line)
			}
		}
	}
}

// messageOpen reports whether the message dialog is on screen.
func (u *ui) messageOpen() bool { return strings.Contains(u.screen(), "╭─ Message about") }

func TestMessage_FromTheFullPinOpensUnderThePinAndEscGoesBackToIt(t *testing.T) {
	u := open(t, "Which database?")
	u.press("o", "a")

	_, pinAt := u.lineWith("╭─ #1 ")
	_, textAt := u.lineWith("Which database?")
	_, messageAt := u.lineWith("╭─ Message about #1")
	u.press("esc")
	pinAfterEsc, messageAfterEsc := u.pinViewOpen(), u.messageOpen()
	u.press("esc")

	if !(pinAt < textAt && textAt < messageAt) {
		t.Errorf("pin at line %d, its text at %d, message dialog at %d: want the pin and its text above the dialog",
			pinAt, textAt, messageAt)
	}
	if !pinAfterEsc || messageAfterEsc {
		t.Errorf("after Esc: full pin open %v, message open %v; want back on the full pin", pinAfterEsc, messageAfterEsc)
	}
	if u.pinViewOpen() {
		t.Error("a second Esc left the full pin open")
	}
}

func TestMessage_SentFromTheFullPinGoesBackToIt(t *testing.T) {
	u := open(t, "Which database?")
	u.press("o", "a")

	u.typeText("Postgres")
	u.press("enter")

	if got := u.events(); !slices.Equal(got, []string{"message 1: Postgres"}) {
		t.Errorf("events = %q, want the message about #1", got)
	}
	if !u.pinViewOpen() || u.messageOpen() || !u.isOpen(1) {
		t.Errorf("after sending, want the full pin open again and the pin still open:\n%s", u.screen())
	}
}

func TestMessage_CtrlRFromTheFullPinResolvesItAndClosesBoth(t *testing.T) {
	u := open(t, "Which database?", "two")
	u.press("o", "a")

	u.typeText("Postgres")
	u.send(ctrlR)

	if got := u.events(); !slices.Equal(got, []string{"resolved 1: Postgres"}) {
		t.Errorf("events = %q, want #1 resolved with the message", got)
	}
	if u.pinViewOpen() || u.messageOpen() || u.isOpen(1) {
		t.Errorf("after ctrl+r, want #1 resolved and no dialog open:\n%s", u.screen())
	}
}

func TestMessage_WheelScrollsTheFullPinAboveIt(t *testing.T) {
	u := open(t, listPin(60))
	u.press("o", "a")

	u.send(tea.MouseWheelMsg{Button: tea.MouseWheelDown})

	u.wantOnScreen("lines 4–", "• line 4 ", "╭─ Message about #1")
}

func TestMessage_StaysOpenWhenTheFullPinAboveItIsResolvedElsewhere(t *testing.T) {
	u := open(t, "Which database?")
	u.press("o", "a")
	u.typeText("Postgres")

	if _, _, err := u.store.Resolve(u.id, 1); err != nil {
		t.Fatal(err)
	}
	u.refresh()
	s := u.screen()
	u.press("esc")

	if strings.Contains(s, "╭─ #1 ") || !strings.Contains(s, "╭─ Message about #1") || !strings.Contains(s, "Postgres") ||
		!strings.Contains(s, "#1 is no longer open") {
		t.Errorf("want the message dialog alone, its text kept, and the footer saying why the pin went:\n%s", s)
	}
	if u.pinViewOpen() || u.messageOpen() {
		t.Errorf("Esc left a dialog open:\n%s", u.screen())
	}
}

func TestPinView_ShowsAnEditMadeWhileItIsOpen(t *testing.T) {
	u := open(t, "Which database?")
	u.press("o")

	if err := u.store.Edit(u.id, 1, "Which database: Postgres or SQLite?"); err != nil {
		t.Fatal(err)
	}
	u.refresh()

	u.wantOnScreen("╭─ #1 edited ", "Postgres or SQLite?")
}

func TestDialogs_DrawTheirHintsInsideTheBoxUnderADivider(t *testing.T) {
	u := open(t, "one")

	for keys, first := range map[string]string{"?": "Esc or ? to close", "o": "r resolve", "a": "Enter send"} {
		u.press(keys)
		lines := strings.Split(u.screen(), "\n")
		content := u.m.View().Content
		u.press("esc")

		i := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, first) })
		if i < 1 {
			t.Fatalf("after %v, no hint line:\n%s", keys, strings.Join(lines, "\n"))
		}
		hint := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(hint, "│") || !strings.HasSuffix(hint, "│") || !strings.Contains(lines[i-1], "├") {
			t.Errorf("after %v, hint line %q should sit inside the box under a divider, above it %q", keys, hint, lines[i-1])
		}
		if !strings.Contains(content, keyStyle.Render("Esc")) {
			t.Errorf("after %v, the Esc key isn't drawn in the key style", keys)
		}
	}
}
