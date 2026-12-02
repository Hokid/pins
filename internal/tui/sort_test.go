package tui

import (
	"image/color"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

var pinTitle = regexp.MustCompile(`^ [╭┏][─━] (?:✓ )?#(\d+) `)

// order returns the numbers of the pins on screen, top to bottom.
func (u *ui) order() []int {
	var nums []int
	for _, line := range strings.Split(u.screen(), "\n") {
		if m := pinTitle.FindStringSubmatch(line); m != nil {
			n, _ := strconv.Atoi(m[1])
			nums = append(nums, n)
		}
	}
	return nums
}

func (u *ui) wantOrder(want ...int) {
	u.t.Helper()
	if got := u.order(); !slices.Equal(got, want) {
		u.t.Errorf("pins on screen = %v, want %v:\n%s", got, want, u.screen())
	}
}

func TestSort_OShowsTheNewestPinFirstAndBack(t *testing.T) {
	u := open(t, "one", "two", "three")
	u.wantOrder(1, 2, 3)

	u.press("O")
	u.wantOrder(3, 2, 1)
	u.wantOnScreen("Sort  [ Pin number ↓ ]")

	u.press("O")
	u.wantOrder(1, 2, 3)
	u.wantOnScreen("Sort  [ Pin number ↑ ]")
}

func TestSort_OnlyAClickOnTheButtonSwitchesTheOrder(t *testing.T) {
	u := open(t, "one", "two")

	u.click("Sort", "Sort")
	u.send(tea.MouseClickMsg{X: 40, Y: sortBarY, Button: tea.MouseLeft})
	u.send(tea.MouseClickMsg{X: 10, Y: sortBarY + 1, Button: tea.MouseLeft})
	u.wantOrder(1, 2)

	u.click("Sort", "[ Pin number")
	u.wantOrder(2, 1)
	u.click("Sort", "↓ ]")
	u.wantOrder(1, 2)
}

func TestSort_TheNextTUIStartsOldestFirst(t *testing.T) {
	u := open(t, "one", "two")
	u.press("O")

	m, err := newModel(u.store, u.store.Session(u.id), u.fx)
	if err != nil {
		t.Fatal(err)
	}
	u.m = m
	u.resize(60, 30)

	u.wantOrder(1, 2)
}

func TestSort_SwitchingKeepsFocusAndSelectionAndScrollsToTheFocusedPin(t *testing.T) {
	u := short(t)
	u.press("G", "space", "g")

	u.press("O")

	if !u.hasPin(1) || !u.focused(1) {
		t.Errorf("focused pin #1 not in view after switching:\n%s", u.screen())
	}
	u.press("g")
	if !u.selected(3) {
		t.Errorf("pin #3 no longer selected:\n%s", u.screen())
	}
}

func TestSort_BarIsATintedStripAsWideAsAPin(t *testing.T) {
	u := open(t, "one")
	bar, _ := u.lineWith("Sort")
	pin, _ := u.lineWith("#1 ")
	if ansi.StringWidth(bar) != ansi.StringWidth(pin) {
		t.Errorf("sort bar %d columns wide, pin %d", ansi.StringWidth(bar), ansi.StringWidth(pin))
	}

	dark := strings.Split(u.m.View().Content, "\n")[sortBarY]
	u.send(tea.BackgroundColorMsg{Color: color.White})
	light := strings.Split(u.m.View().Content, "\n")[sortBarY]

	if !strings.Contains(dark, "48;5;236") || !strings.Contains(light, "48;5;254") {
		t.Errorf("sort bar = %q on dark, %q on light; want a grey background tint on each", dark, light)
	}
}

func TestSort_BarIsShownOverThePinsButNotOverWhatTakesTheirPlace(t *testing.T) {
	empty := open(t)
	empty.wantOnScreen("No pins yet", "Sort  [ Pin number ↑ ]")

	quitting := openMemory(t, "one")
	quitting.press("q")
	idle, _, _ := withIdleSessions(t)
	deleted := open(t, "one")
	if err := deleted.store.Purge(); err != nil {
		t.Fatal(err)
	}
	deleted.refresh()

	screens := map[string]*ui{"quit question": quitting, "idle-sessions prompt": idle, "deleted session": deleted}
	for name, u := range screens {
		lines := strings.Split(u.screen(), "\n")
		if strings.Contains(u.screen(), "Sort") || strings.TrimSpace(lines[2]) == "" {
			t.Errorf("%s: want no sort bar and the text right under the header's blank line:\n%s", name, u.screen())
		}
	}
}

func TestSort_NewestFirstShowsANewPinAtTheTopWithoutMovingFocus(t *testing.T) {
	u := open(t, "one", "two")
	u.press("O", "g")

	u.addPin("three")
	u.refresh()

	u.wantOrder(3, 2, 1)
	if !u.focused(2) {
		t.Errorf("focus left pin #2:\n%s", u.screen())
	}
}

func TestSort_NewestFirstKeepsAViewScrolledDownStillWhilePinsAboveItComeAndGo(t *testing.T) {
	u := open(t, "one", "two", "three", "four", "five", "six")
	u.resize(60, 10)
	u.press("O", "g", "j", "j", "j")
	if u.hasPin(6) || u.hasPin(1) {
		t.Fatalf("pins #6 and #1 not out of view above and below it:\n%s", u.screen())
	}
	// The pins-above line counts the pins above the view, so it changes while the pins under it stay still.
	body := func() []string { return strings.Split(u.screen(), "\n")[u.m.bodyTop():] }
	above := func() string { return strings.TrimSpace(strings.Split(u.screen(), "\n")[pinsAboveY]) }
	before, aboveBefore := body(), above()

	u.addPin("seven")
	u.addPin("eight")
	if _, _, err := u.store.Resolve(u.id, 6); err != nil {
		t.Fatal(err)
	}
	u.refresh()

	if after := body(); !slices.Equal(after, before) {
		t.Errorf("view moved when pins above it came and went:\n%s\nwant:\n%s",
			strings.Join(after, "\n"), strings.Join(before, "\n"))
	}
	aboveAfter := above()
	if !strings.Contains(aboveBefore, "↑ 3 pins above") || !strings.Contains(aboveAfter, "↑ 4 pins above") {
		t.Errorf("pins-above line before %q, after %q; want 3 pins above (#6, #5, #4), then 4 (#8, #7, #5, #4)",
			aboveBefore, aboveAfter)
	}
	u.press("g")
	u.wantOrder(8, 7)
}

func TestSort_BarIsCutWithAnEllipsisInAPaneNarrowerThanIt(t *testing.T) {
	u := open(t, "one")
	u.resize(20, 12)

	bar, _ := u.lineWith("Sort")

	if ansi.StringWidth(bar) != 20 || !strings.HasSuffix(bar, "…") {
		t.Errorf("sort bar in a 20-column pane = %q, want it cut to 20 columns, ending in …", bar)
	}
}

func TestSort_NewestFirstMovesAndResolvesByScreenPosition(t *testing.T) {
	u := open(t, "one", "two", "three")
	u.press("O", "g", "j")
	if !u.focused(2) {
		t.Fatalf("j from the top pin #3 didn't focus #2:\n%s", u.screen())
	}

	u.press("r")
	if !u.focused(1) {
		t.Errorf("resolving #2 didn't focus #1, which took its place:\n%s", u.screen())
	}
	u.press("r")
	if !u.focused(3) {
		t.Errorf("resolving the bottom pin #1 didn't focus #3 above it:\n%s", u.screen())
	}
}

func TestSort_NewestFirstFocusesThePinBelowOneResolvedElsewhere(t *testing.T) {
	u := open(t, "one", "two", "three")
	u.press("O", "g", "j")

	if _, _, err := u.store.Resolve(u.id, 2); err != nil {
		t.Fatal(err)
	}
	u.refresh()

	if !u.focused(1) {
		t.Errorf("pin #1, below the resolved #2, not focused:\n%s", u.screen())
	}
}

func TestSort_NewestFirstKeepsNumberOrderInConfirmationsAndEvents(t *testing.T) {
	u := open(t, "one", "two", "three")
	u.press("O", "g", "space", "G", "space")

	u.press("r")

	u.wantOnScreen("Resolved #1, #3, u to undo")
	if got := u.events(); !slices.Equal(got, []string{"resolved 1 3"}) {
		t.Errorf("events = %q, want resolved 1 3", got)
	}
}

func TestSort_NewestFirstUndoRestoresPinsToTheirPlaceAndFocusesTheTopOne(t *testing.T) {
	u := open(t, "one", "two", "three")
	u.press("O", "g", "space", "j", "space", "r")
	u.wantOrder(1)

	u.press("u")

	u.wantOrder(3, 2, 1)
	if !u.focused(3) {
		t.Errorf("restored pin #3, the top one, not focused:\n%s", u.screen())
	}
}
