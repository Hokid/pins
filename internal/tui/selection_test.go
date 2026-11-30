package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// cellOf is the screen cell of target's first character on the first line containing lineText.
func (u *ui) cellOf(lineText, target string) (x, y int) {
	u.t.Helper()
	line, y := u.lineWith(lineText)
	i := strings.Index(line, target)
	if i < 0 {
		u.t.Fatalf("line %q lacks %q", line, target)
	}
	return ansi.StringWidth(line[:i]), y
}

// drag presses the left button at one cell, moves to another and releases it there.
func (u *ui) drag(x0, y0, x1, y1 int) {
	u.t.Helper()
	u.send(tea.MouseClickMsg{X: x0, Y: y0, Button: tea.MouseLeft})
	u.send(tea.MouseMotionMsg{X: x1, Y: y1, Button: tea.MouseLeft})
	u.send(tea.MouseReleaseMsg{X: x1, Y: y1, Button: tea.MouseLeft})
}

func TestCopyOnSelect_IsOffByDefault(t *testing.T) {
	u := open(t, "Which database: Postgres or SQLite?")
	x0, y0 := u.cellOf("Which", "Which")
	x1, y1 := u.cellOf("Which", "SQLite")

	u.drag(x0, y0, x1, y1)

	if len(u.fx.copied) > 0 {
		t.Errorf("a drag with copy on select off copied %q", u.fx.copied)
	}
}

func TestCopyOnSelect_ToggleIsShownAndRemembered(t *testing.T) {
	u := open(t)
	u.resize(80, 30)

	u.press("s")
	u.wantOnScreen("Copy on select on")
	u.expireFooter(u.m.footerSeq)
	footer := u.footer()
	reopened, err := newModel(u.store, u.store.Session(u.id), u.fx)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.HasSuffix(footer, "copy on select: on · bell: off ") {
		t.Errorf("footer = %q, want copy on select on beside the bell's state", footer)
	}
	if !reopened.settings.CopyOnSelect {
		t.Error("copy on select wasn't remembered for the next run")
	}
}

func TestCopyOnSelect_CopiesTheTextDraggedOverWithoutTheBorders(t *testing.T) {
	u := open(t, "Approve the schema\n\n- users\n- orders")
	u.press("s")
	x0, y0 := u.cellOf("Approve", "schema")
	x1, y1 := u.cellOf("orders", "orders")

	u.drag(x0, y0, x1+len("orders")-1, y1)

	if want := "schema\n\n• users\n• orders"; len(u.fx.copied) != 1 || u.fx.copied[0] != want {
		t.Errorf("copied %q, want %q", u.fx.copied, want)
	}
	u.wantOnScreen("Copied 4 lines")
}

func TestCopyOnSelect_HighlightsTheTextUntilTheNextKey(t *testing.T) {
	u := open(t, "Which database: Postgres or SQLite?", "two")
	u.press("s")
	x0, y0 := u.cellOf("Which", "Postgres")
	x1, y1 := u.cellOf("Which", " or")

	u.drag(x0, y0, x1-1, y1)
	during := u.m.View().Content
	u.press("j")
	after := u.m.View().Content

	if len(u.fx.copied) != 1 || u.fx.copied[0] != "Postgres" {
		t.Errorf("copied %q, want Postgres", u.fx.copied)
	}
	if !strings.Contains(during, selStyle.Render("Postgres")) {
		t.Error("the copied text isn't highlighted")
	}
	if strings.Contains(after, selStyle.Render("Postgres")) {
		t.Error("the highlight stayed after a key")
	}
}

func TestCopyOnSelect_AClickWithoutADragCopiesNothing(t *testing.T) {
	u := open(t, "Which database?")
	u.press("s")
	x, y := u.cellOf("Which", "database")

	u.drag(x, y, x, y)

	if len(u.fx.copied) > 0 {
		t.Errorf("a click copied %q", u.fx.copied)
	}
}

func TestCopyOnSelect_StaysInsideThePinItStartedIn(t *testing.T) {
	u := open(t, "Which database?\n\nPostgres or SQLite", "Approve the schema")
	u.press("s")
	x0, y0 := u.cellOf("Which", "database")
	x1, y1 := u.cellOf("Approve", "schema")

	u.drag(x0, y0, x1, y1)

	if want := "database?\n\nPostgres or SQLite"; len(u.fx.copied) != 1 || u.fx.copied[0] != want {
		t.Errorf("copied %q, want the rest of #1 only, %q", u.fx.copied, want)
	}
}

func TestCopyOnSelect_InTheFullPinScrollsWhenDraggedPastItsBottom(t *testing.T) {
	u := open(t, listPin(60))
	u.press("s", "o")
	x, y := u.cellOf("• line 1 ", "•")

	// The motion and the release each land below the pin's text, so each scrolls it a line.
	u.drag(x, y, x, u.m.height-1)

	if len(u.fx.copied) != 1 || !strings.HasPrefix(u.fx.copied[0], "• line 1\n") ||
		!strings.HasSuffix(u.fx.copied[0], "\n• line 26") {
		t.Errorf("copied %q, want lines 1 to 26", u.fx.copied)
	}
	u.wantOnScreen("lines 3–26 of 60", "Copied 26 lines")
}

func TestCopyOnSelect_InTheListStopsAtTheLinesOnScreen(t *testing.T) {
	u := open(t, listPin(8), listPin(8))
	u.resize(60, 12)
	u.press("s")
	// Three lines down, #1's border and its first two lines are scrolled away.
	u.send(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	x, y := u.cellOf("• line 5 ", "5")

	u.drag(x, y, x, 0)

	if want := "• line 3\n• line 4\n• line 5"; len(u.fx.copied) != 1 || u.fx.copied[0] != want {
		t.Errorf("copied %q, want only the lines on screen, %q", u.fx.copied, want)
	}
}

func TestCopyOnSelect_AnEditOfThePinClearsTheSelection(t *testing.T) {
	u := open(t, "Which database: Postgres or SQLite?")
	u.press("s")
	x0, y0 := u.cellOf("Which", "Postgres")
	x1, y1 := u.cellOf("Which", " or")
	u.drag(x0, y0, x1-1, y1)

	if err := u.store.Edit(u.id, 1, "Which database: SQLite or Postgres?"); err != nil {
		t.Fatal(err)
	}
	u.refresh()

	if strings.Contains(u.m.View().Content, selStyle.Render("SQLite or")) || u.m.sel != nil {
		t.Error("the selection outlived the edit of its pin")
	}
}
