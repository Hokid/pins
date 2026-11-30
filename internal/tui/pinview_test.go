package tui

import (
	"fmt"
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

	if !strings.Contains(top, "╭─ #1 ") || !strings.Contains(top, "• line 1 ") || !strings.Contains(top, "lines 1–25 of 60") ||
		!strings.Contains(top, "↑↓ scroll") {
		t.Errorf("full view at the top:\n%s", top)
	}
	if !strings.Contains(bottom, "• line 60") || !strings.Contains(bottom, "lines 36–60 of 60") {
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
	at = at.Add(time.Second)
	u.click("one", "one")
	at = at.Add(time.Second)
	u.click("one", "one")
	afterSlow := u.pinViewOpen()

	if afterOne {
		t.Error("a single click opened the full view")
	}
	if !strings.Contains(afterTwo, "╭─ #2 ") || !strings.Contains(afterTwo, "Esc close") || !u.focused(2) {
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

	u.wantOnScreen("lines 4–28 of 60")
}

func TestHelp_ListsTheKeyAndTheDoubleClickThatOpenAPin(t *testing.T) {
	u := open(t, "one")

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

	u.wantOnScreen("Help: Screen guide", "The screen guide needs 50 columns;", "widen the pane to see it.")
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

func TestPinView_ShowsAnEditMadeWhileItIsOpen(t *testing.T) {
	u := open(t, "Which database?")
	u.press("o")

	if err := u.store.Edit(u.id, 1, "Which database: Postgres or SQLite?"); err != nil {
		t.Fatal(err)
	}
	u.refresh()

	u.wantOnScreen("╭─ #1 edited ", "Postgres or SQLite?")
}
