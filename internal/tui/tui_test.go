package tui

import (
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hokid/pins/internal/memory"
	"github.com/hokid/pins/internal/store"
)

// fakeEffects records what the TUI asked the terminal to do.
type fakeEffects struct {
	copied []string
	bells  int
}

func (f *fakeEffects) Copy(text string) tea.Cmd { f.copied = append(f.copied, text); return nil }
func (f *fakeEffects) Bell() tea.Cmd            { f.bells++; return nil }

// ui drives a TUI model over a throwaway store.
type ui struct {
	t        *testing.T
	m        *model
	store    *store.Store
	id       string
	fx       *fakeEffects
	watchers int // how many watchers the TUI is told follow the session
}

// open starts the TUI on a new session holding the given pins, in a 60x30 terminal.
func open(t *testing.T, pins ...string) *ui {
	t.Helper()
	st := store.New(t.TempDir())
	id, err := st.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	u := &ui{t: t, store: st, id: id, fx: &fakeEffects{}, watchers: 1}
	for _, p := range pins {
		u.addPin(p)
	}
	u.m, err = newModel(st, st.Session(id), u.fx, WithWatchers(func() int { return u.watchers }))
	if err != nil {
		t.Fatal(err)
	}
	u.resize(60, 30)
	return u
}

func (u *ui) addPin(text string) {
	u.t.Helper()
	if _, err := u.store.Add(u.id, text); err != nil {
		u.t.Fatal(err)
	}
}

func (u *ui) resize(w, h int) { u.send(tea.WindowSizeMsg{Width: w, Height: h}) }

// send delivers msg and returns the command the model answered with.
func (u *ui) send(msg tea.Msg) tea.Cmd {
	u.t.Helper()
	_, cmd := u.m.Update(msg)
	return cmd
}

// press sends key presses: single characters, or names like "up", "enter", "pgdown".
func (u *ui) press(keys ...string) tea.Cmd {
	u.t.Helper()
	var cmd tea.Cmd
	for _, k := range keys {
		cmd = u.send(keyMsg(k))
	}
	return cmd
}

func keyMsg(k string) tea.KeyPressMsg {
	named := map[string]rune{
		"up": tea.KeyUp, "down": tea.KeyDown, "enter": tea.KeyEnter,
		"pgup": tea.KeyPgUp, "pgdown": tea.KeyPgDown, "home": tea.KeyHome, "end": tea.KeyEnd,
		"space": tea.KeySpace, "esc": tea.KeyEscape, "tab": tea.KeyTab,
	}
	if code, ok := named[k]; ok {
		return tea.KeyPressMsg{Code: code}
	}
	r := []rune(k)[0]
	return tea.KeyPressMsg{Code: r, Text: k}
}

// screen is the rendered view without colours.
func (u *ui) screen() string { return ansi.Strip(u.m.View().Content) }

func (u *ui) wantOnScreen(texts ...string) {
	u.t.Helper()
	s := u.screen()
	for _, text := range texts {
		if !strings.Contains(s, text) {
			u.t.Errorf("screen lacks %q:\n%s", text, s)
		}
	}
}

// lineWith returns the first screen line containing text, and its index.
func (u *ui) lineWith(text string) (string, int) {
	u.t.Helper()
	for i, line := range strings.Split(u.screen(), "\n") {
		if strings.Contains(line, text) {
			return line, i
		}
	}
	u.t.Fatalf("no line contains %q:\n%s", text, u.screen())
	return "", 0
}

// focused reports whether the pin titled #n is drawn with the focus border.
func (u *ui) focused(n int) bool {
	u.t.Helper()
	line, _ := u.lineWith(fmt.Sprintf("━ #%d ", n))
	return strings.Contains(line, "┏")
}

// hasPin reports whether a pin titled #n is on screen.
func (u *ui) hasPin(n int) bool {
	s := u.screen()
	for _, pre := range []string{"─ ", "━ ", "✓ "} {
		if strings.Contains(s, fmt.Sprintf("%s#%d ", pre, n)) {
			return true
		}
	}
	return false
}

// selected reports whether the pin titled #n shows the selection mark.
func (u *ui) selected(n int) bool { return strings.Contains(u.screen(), fmt.Sprintf("✓ #%d ", n)) }

// events returns the session's events file as lines.
func (u *ui) events() []string {
	u.t.Helper()
	events, _, err := u.store.Events(u.id, 0)
	if err != nil {
		u.t.Fatal(err)
	}
	var out []string
	for _, e := range events {
		out = append(out, e.String())
	}
	return out
}

func TestPins_ShowOldestFirstWithTheFirstFocused(t *testing.T) {
	u := open(t, "Which database?", "Approve the schema\n\n- users\n- orders")

	_, first := u.lineWith("#1 ")
	_, second := u.lineWith("#2 ")
	_, text := u.lineWith("Approve the schema")

	if first >= second || second >= text {
		t.Errorf("lines: #1 at %d, #2 at %d, its text at %d; want pins in order with text inside", first, second, text)
	}
	if got := strings.Count(u.screen(), "[ Resolve ]"); got != 2 {
		t.Errorf("Resolve buttons = %d, want 2", got)
	}
	u.wantOnScreen("Which database?", "users", "orders", "2 open")
	if !u.focused(1) {
		t.Errorf("pin #1 not focused:\n%s", u.screen())
	}
}

func TestFocus_MovesBetweenPinsAndStopsAtTheEnds(t *testing.T) {
	u := open(t, "one", "two", "three")
	steps := []struct {
		key  string
		want int
	}{{"j", 2}, {"down", 3}, {"down", 3}, {"k", 2}, {"up", 1}, {"up", 1}}

	for _, s := range steps {
		u.press(s.key)
		if !u.focused(s.want) {
			t.Fatalf("after %q: pin #%d not focused:\n%s", s.key, s.want, u.screen())
		}
	}
}

// isOpen reports whether pin n is still open in the store.
func (u *ui) isOpen(n int) bool {
	u.t.Helper()
	pins, err := u.store.List(u.id)
	if err != nil {
		u.t.Fatal(err)
	}
	for _, p := range pins {
		if p.N == n {
			return true
		}
	}
	return false
}

func TestResolve_RemovesTheFocusedPinAndFocusesTheNext(t *testing.T) {
	u := open(t, "one", "two", "three")

	u.press("j", "r")

	if u.isOpen(2) || u.hasPin(2) {
		t.Errorf("pin #2 still open or shown:\n%s", u.screen())
	}
	if !u.focused(3) {
		t.Errorf("pin #3 not focused after resolving #2:\n%s", u.screen())
	}
	u.wantOnScreen("Resolved #2, u to undo", "2 open")
}

func TestResolve_OfTheLastPinFocusesThePrevious(t *testing.T) {
	u := open(t, "one", "two", "three")

	u.press("j", "j", "enter")

	if u.isOpen(3) {
		t.Error("pin #3 still open")
	}
	if !u.focused(2) {
		t.Errorf("pin #2 not focused after resolving the last pin:\n%s", u.screen())
	}
}

func TestUndo_RestoresTheLastResolvedPinOnce(t *testing.T) {
	u := open(t, "one", "two", "three")
	u.press("j", "r")

	u.press("u")

	if !u.isOpen(2) || !u.hasPin(2) {
		t.Fatalf("pin #2 not restored:\n%s", u.screen())
	}
	if !u.focused(2) {
		t.Errorf("restored pin #2 not focused:\n%s", u.screen())
	}
	u.wantOnScreen("Restored #2", "3 open")

	u.press("u")
	if got := strings.Count(strings.TrimSuffix(u.screen(), u.footer()), "#2 "); got != 1 {
		t.Errorf("second undo changed the pins: #2 shown %d times", got)
	}
}

// expireFooter delivers the timeout of the footer message on screen.
func (u *ui) expireFooter(seq int) { u.send(footerExpired{seq}) }

// footer is the last screen line.
func (u *ui) footer() string {
	lines := strings.Split(u.screen(), "\n")
	return lines[len(lines)-1]
}

// toggles is the footer's right edge with copy on select and the bell off.
const toggles = "copy on select: off · bell: off"

func TestFooter_ShowsTheHelpButtonWithConfirmationsBesideItUntilTheyTimeOut(t *testing.T) {
	u := open(t, "one", "two")
	plain := u.footer()
	u.press("r")
	first := u.m.footerSeq
	u.press("r")

	u.expireFooter(first)
	during := u.footer()
	u.expireFooter(u.m.footerSeq)
	after := u.footer()

	if !strings.HasPrefix(plain, " [ ? Help ]  ") || !strings.HasSuffix(plain, "  "+toggles+" ") ||
		strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(plain, " [ ? Help ]"), toggles+" ")) != "" {
		t.Errorf("footer = %q, want the Help button and the toggles' states at the right edge", plain)
	}
	// Beside a confirmation, a 60-column pane has room for the bell's state only.
	if !strings.HasPrefix(during, " [ ? Help ]  Resolved #2") || !strings.HasSuffix(during, "  bell: off ") {
		t.Errorf("footer while the second resolve's message shows = %q", during)
	}
	if after != plain {
		t.Errorf("footer after the message timed out = %q, want %q", after, plain)
	}
}

// helpOpen reports whether the help dialog is on screen.
func (u *ui) helpOpen() bool { return strings.Contains(u.screen(), "╭─ Help") }

func TestHelp_QuestionMarkOrAClickOnTheButtonOpensIt(t *testing.T) {
	u := open(t, "one")

	u.press("?")
	byKey := u.helpOpen()
	u.press("esc")
	u.click("[ ? Help ]", "[ ? Help ]")
	byClick := u.helpOpen()

	if !byKey || !byClick {
		t.Errorf("help opened by ? %v, by a click on the button %v", byKey, byClick)
	}
}

func TestHelp_InAWidePaneShowsTheShortcutsBesideTheScreenGuide(t *testing.T) {
	u := open(t, "one")
	u.resize(100, 48)

	u.press("?")

	u.wantOnScreen(
		"Keyboard shortcuts", "↑↓ j k", "move between pins", "r enter", "turn the bell on/off",
		"turn copy on select on/off", "show newest/oldest pin first", "?", "this help",
		"Mouse", "click a pin", "focus it", "click Resolve", "resolve that pin", "click the ID", "click Pin number",
		"click pins above", "go to the first pin", "drag on text", "wheel",
		"Full pin controls (checkboxes)", "turn controls on/off", "toggle it while controls on",
		"cymbal ⧉", "1 selected", "3 open · 1 watcher", "Sort  [ Pin number ↑ ]", "↑ 1 pin above, click to go to top",
		"Which database?", "✓ #3", "Approve the schema", "[✓] add users.email", "[ ? Help ]", toggles,
		" 1 Session ID: click it or press c to copy", " 5 Sort: click Pin number or press O",
		" 6 Pins above the view, once you scroll down", "10 Checkboxes: a ticked one is dimmed",
		"11 Footer: this help", "12 A pin shows up to",
	)
	if line, _ := u.lineWith("Keyboard shortcuts"); !strings.Contains(line, "Screen guide") {
		t.Errorf("line %q: want the shortcuts and the screen guide side by side", line)
	}
}

func TestHelp_InANarrowPaneShowsOnePageAtATimeAndTabSwitchesThem(t *testing.T) {
	u := open(t, "one")

	u.press("?")
	first := u.screen()
	u.press("tab")
	second := u.screen()
	u.press("tab")
	third := u.screen()

	if !strings.Contains(first, "Help: Keyboard shortcuts") || strings.Contains(first, "Session ID: click") ||
		!strings.Contains(first, "Tab next page") {
		t.Errorf("first page:\n%s", first)
	}
	if !strings.Contains(second, "Help: Screen guide") || !strings.Contains(second, "1 Session ID: click it") ||
		strings.Contains(second, "move between pins") {
		t.Errorf("second page:\n%s", second)
	}
	if third != first {
		t.Errorf("a second Tab didn't go back to the first page:\n%s", third)
	}
}

func TestHelp_ScrollsWhenThePaneIsTooShort(t *testing.T) {
	u := open(t, "one")
	u.press("b")
	u.resize(60, 19)

	u.press("?")
	before := u.screen()
	for range 20 {
		u.press("j")
	}
	after := u.screen()

	if !strings.Contains(before, "↑↓ scroll") || !strings.Contains(before, "turn the bell on/off") || strings.Contains(before, "wheel") {
		t.Errorf("before scrolling, want the scroll hint, the bell's state and no mouse lines:\n%s", before)
	}
	if !strings.Contains(after, "wheel") || strings.Contains(after, "↑↓ j k") {
		t.Errorf("after scrolling down, want the last lines in view:\n%s", after)
	}
}

func TestHelp_ClosesOnEscQuestionMarkOrQWithoutActing(t *testing.T) {
	u := open(t, "one")

	var quit bool
	for _, k := range []string{"esc", "?", "q"} {
		u.press("?")
		quit = quit || quits(u.press(k))
		if u.helpOpen() {
			t.Errorf("%s left the help open", k)
		}
	}
	u.press("?", "r", "space", "j")
	stillOpen := u.helpOpen()

	if quit {
		t.Error("q in the help quit pins")
	}
	if !stillOpen || !u.isOpen(1) || u.selected(1) {
		t.Errorf("keys under the help acted: help open %v, #1 open %v, selected %v", stillOpen, u.isOpen(1), u.selected(1))
	}
}

func TestCopy_CopiesTheSessionIDOrTheFocusedPinNumber(t *testing.T) {
	u := open(t, "one", "two")

	u.press("c")
	u.wantOnScreen("Copied " + u.id)
	u.press("j", "y")
	u.wantOnScreen("Copied #2")

	want := []string{u.id, "#2"}
	if !slices.Equal(u.fx.copied, want) {
		t.Errorf("copied %q, want %q", u.fx.copied, want)
	}
}

func TestBell_ToggleIsShownAndRemembered(t *testing.T) {
	u := open(t)

	u.press("b")
	u.wantOnScreen("Bell on")
	saved, err := u.store.LoadSettings()
	if err != nil {
		t.Fatal(err)
	}

	reopened, err := newModel(u.store, u.store.Session(u.id), u.fx)
	if err != nil {
		t.Fatal(err)
	}
	u.m = reopened
	u.resize(80, 30)

	if !saved.Bell {
		t.Error("bell setting not saved")
	}
	if footer := u.footer(); !strings.HasSuffix(footer, " · bell: on ") {
		t.Errorf("footer after reopening = %q, want the bell's state on at the right edge", footer)
	}
}

func TestFooter_GivesALongConfirmationTheBellsPlaceUntilItTimesOut(t *testing.T) {
	u := open(t, "one")
	// Wide enough for " [ ? Help ]  Copied <id>" alone, not for the bell's state beside it, whatever the ID.
	u.resize(ansi.StringWidth(" "+helpButton+"  Copied "+u.id)+1, 20)

	u.press("c")
	during := u.footer()
	u.expireFooter(u.m.footerSeq)
	after := u.footer()

	if !strings.Contains(during, "Copied "+u.id) || strings.Contains(during, "bell:") {
		t.Errorf("footer while a confirmation too long for both shows = %q, want it whole and no bell state", during)
	}
	if !strings.HasSuffix(after, "  bell: off ") {
		t.Errorf("footer after it timed out = %q, want the bell's state back", after)
	}
}

func TestHelp_DescribesTheBellKeyWithoutItsState(t *testing.T) {
	u := open(t, "one")
	u.press("b")

	u.press("?")

	if line, _ := u.lineWith("turn the bell on/off"); strings.Contains(line, "bell: on") {
		t.Errorf("help line %q shows the bell's state; the footer shows it", line)
	}
}

func (u *ui) refresh() { u.send(refresh{}) }

func TestRefresh_ShowsNewPinsWithoutMovingFocus(t *testing.T) {
	u := open(t, "one", "two")
	u.press("j")

	u.addPin("three")
	u.refresh()

	if !u.hasPin(3) {
		t.Fatalf("new pin #3 not shown:\n%s", u.screen())
	}
	if !u.focused(2) {
		t.Errorf("focus left pin #2:\n%s", u.screen())
	}
	u.wantOnScreen("3 open")
}

func TestRefresh_RingsTheBellForNewPinsOnlyWhenOn(t *testing.T) {
	u := open(t, "one")
	u.addPin("two")
	u.refresh()
	if u.fx.bells != 0 {
		t.Fatalf("bell rang %d times while off", u.fx.bells)
	}

	u.press("b")
	u.addPin("three")
	u.refresh()
	u.refresh()

	if u.fx.bells != 1 {
		t.Errorf("bell rang %d times for one new pin, want 1", u.fx.bells)
	}
}

func TestRefresh_DropsPinsResolvedElsewhereAndRefocuses(t *testing.T) {
	u := open(t, "one", "two", "three")
	u.press("j")

	if _, _, err := u.store.Resolve(u.id, 2); err != nil {
		t.Fatal(err)
	}
	u.refresh()

	if u.hasPin(2) {
		t.Errorf("pin #2 still shown:\n%s", u.screen())
	}
	if !u.focused(3) {
		t.Errorf("pin #3 not focused:\n%s", u.screen())
	}
}

func TestRefresh_ShowsSessionDeletedAfterPurge(t *testing.T) {
	u := open(t, "one")

	if err := u.store.Purge(); err != nil {
		t.Fatal(err)
	}
	u.refresh()

	u.wantOnScreen("Session deleted")
	if u.hasPin(1) {
		t.Errorf("pin #1 still shown after purge:\n%s", u.screen())
	}
}

// short opens three one-line pins in a pane whose body fits only two pins (3 lines each).
func short(t *testing.T) *ui {
	t.Helper()
	u := open(t, "one", "two", "three")
	u.resize(60, 10)
	return u
}

func TestFocus_ScrollsTheFocusedPinIntoView(t *testing.T) {
	u := short(t)
	if u.hasPin(3) {
		t.Fatalf("pin #3 visible before scrolling:\n%s", u.screen())
	}

	u.press("j", "j")

	if !u.hasPin(3) || !u.focused(3) {
		t.Errorf("focused pin #3 not in view:\n%s", u.screen())
	}
}

func TestScroll_JumpsAndPagesThroughPins(t *testing.T) {
	tests := []struct {
		keys          []string
		shown, hidden int
	}{
		{[]string{"G"}, 3, 1},
		{[]string{"end", "g"}, 1, 3},
		{[]string{"G", "home"}, 1, 3},
		{[]string{"end"}, 3, 1},
		{[]string{"pgdown"}, 3, 1},
		{[]string{"pgdown", "pgup"}, 1, 3},
	}
	for _, tt := range tests {
		u := short(t)
		u.press(tt.keys...)
		if !u.hasPin(tt.shown) || u.hasPin(tt.hidden) {
			t.Errorf("after %v: want #%d shown and #%d hidden:\n%s", tt.keys, tt.shown, tt.hidden, u.screen())
		}
	}
}

func TestScroll_JumpsMoveFocusToTheFirstOrLastPin(t *testing.T) {
	u := short(t)

	u.press("G")
	last := u.focused(3)
	u.press("g")

	if !last || !u.focused(1) {
		t.Errorf("G focused #3: %v, then g focused #1: %v", last, u.focused(1))
	}
}

func TestUndo_ScrollsTheRestoredPinIntoView(t *testing.T) {
	u := short(t)
	u.press("G", "r", "g")

	u.press("u")

	if !u.hasPin(3) || !u.focused(3) {
		t.Errorf("restored pin #3 not in view and focused:\n%s", u.screen())
	}
}

func TestScroll_WheelScrollsThreeLines(t *testing.T) {
	u := short(t)

	u.send(tea.MouseWheelMsg{Button: tea.MouseWheelDown})

	if u.hasPin(1) || !u.hasPin(3) {
		t.Errorf("after wheel down: want #1 scrolled away and #3 shown:\n%s", u.screen())
	}
	u.send(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	if !u.hasPin(1) {
		t.Errorf("after wheel up: #1 not back:\n%s", u.screen())
	}
}

func TestScroll_PinsAboveLineCountsThePinsAboveTheView(t *testing.T) {
	u := short(t)
	line := func() string { return strings.TrimSpace(strings.Split(u.screen(), "\n")[pinsAboveY]) }

	atTop := line()
	u.send(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	oneCut := line()
	u.press("G")
	atEnd := line()

	if atTop != "" || !strings.Contains(oneCut, "↑ 1 pin above, click to go to top") ||
		!strings.Contains(atEnd, "↑ 2 pins above") {
		t.Errorf("pins-above line at the top %q, after a wheel notch %q, at the end %q; "+
			"want blank, then 1 pin above, then 2 pins above", atTop, oneCut, atEnd)
	}
}

func TestScroll_PinsAboveLineIsCutWithAnEllipsisInANarrowPane(t *testing.T) {
	u := short(t)
	u.resize(20, 10)
	u.press("G")

	line, _ := u.lineWith("↑")

	if ansi.StringWidth(line) != 20 || !strings.HasSuffix(line, "…") {
		t.Errorf("pins-above line in a 20-column pane = %q, want it cut to 20 columns, ending in …", line)
	}
}

// click left-clicks the first cell of target on the screen line that contains lineText.
func (u *ui) click(lineText, target string) {
	u.t.Helper()
	line, y := u.lineWith(lineText)
	i := strings.Index(line, target)
	if i < 0 {
		u.t.Fatalf("line %q has no %q", line, target)
	}
	u.send(tea.MouseClickMsg{X: ansi.StringWidth(line[:i]), Y: y, Button: tea.MouseLeft})
}

func TestClick_OnResolveResolvesThatPin(t *testing.T) {
	u := open(t, "one", "two", "three")

	u.click("#2 ", "[ Resolve ]")

	if u.isOpen(2) || !u.isOpen(1) || !u.isOpen(3) {
		t.Errorf("open pins after clicking #2's Resolve: 1=%v 2=%v 3=%v", u.isOpen(1), u.isOpen(2), u.isOpen(3))
	}
}

func TestClick_OnResolveWorksInAScrolledView(t *testing.T) {
	u := short(t)
	u.press("G")

	u.click("#3 ", "[ Resolve ]")

	if u.isOpen(3) || !u.isOpen(2) {
		t.Errorf("after clicking #3's Resolve: 2=%v 3=%v, want only #3 resolved", u.isOpen(2), u.isOpen(3))
	}
}

func TestClick_OnAPinNumberOrTheSessionIDCopiesIt(t *testing.T) {
	u := open(t, "one", "two")

	u.click("#2 ", "#2")
	u.click(u.id, u.id)
	u.click(u.id, "⧉")

	want := []string{"#2", u.id, u.id}
	if !slices.Equal(u.fx.copied, want) {
		t.Errorf("copied %q, want %q", u.fx.copied, want)
	}
}

func TestClick_OnThePinsAboveLineGoesToTheFirstPin(t *testing.T) {
	u := short(t)
	u.press("G")

	u.click("pins above", "pins above")

	if !u.hasPin(1) || !u.focused(1) {
		t.Errorf("after clicking the pins-above line: want #1 in view and focused:\n%s", u.screen())
	}
}

func TestClick_OnThePinsAboveLineDoesNothingWhileItIsBlank(t *testing.T) {
	u := open(t, "one", "two", "three")
	u.press("j")

	u.send(tea.MouseClickMsg{X: 30, Y: pinsAboveY, Button: tea.MouseLeft})

	if !u.focused(2) {
		t.Errorf("a click on the blank pins-above line moved focus off #2:\n%s", u.screen())
	}
}

func TestClick_OnThePinsAboveLineDoesNothingUnderAPromptOrADialog(t *testing.T) {
	quitting := openMemory(t, "one", "two", "three")
	quitting.resize(60, 10)
	quitting.press("G", "q")
	helping := short(t)
	helping.press("G", "?")

	for name, u := range map[string]*ui{"the quit question": quitting, "the help": helping} {
		u.send(tea.MouseClickMsg{X: 30, Y: pinsAboveY, Button: tea.MouseLeft})
		u.press("esc")
		if !u.focused(3) || u.hasPin(1) {
			t.Errorf("a click on the pins-above line under %s went to the first pin:\n%s", name, u.screen())
		}
	}
}

func TestClick_OnTheBlankLineOrTheFooterDoesNothing(t *testing.T) {
	u := open(t, "one", "two", "three")
	u.resize(60, 8)

	u.send(tea.MouseClickMsg{X: 50, Y: 1, Button: tea.MouseLeft})
	u.send(tea.MouseClickMsg{X: 50, Y: 7, Button: tea.MouseLeft})

	if !u.isOpen(1) || !u.isOpen(2) || !u.isOpen(3) || len(u.fx.copied) != 0 {
		t.Errorf("clicks off the pins acted: open %v %v %v, copied %q", u.isOpen(1), u.isOpen(2), u.isOpen(3), u.fx.copied)
	}
}

// withIdleSessions opens the TUI on a fresh session, next to two sessions that count as idle:
// one holding two pins, one empty. It returns their IDs.
func withIdleSessions(t *testing.T) (*ui, string, string) {
	t.Helper()
	root := t.TempDir()
	st := store.New(root)
	full, empty := newSession(t, st), newSession(t, st)
	for _, text := range []string{"a", "b"} {
		if _, err := st.Add(full, text); err != nil {
			t.Fatal(err)
		}
	}
	// A session's last change is its directory's mtime.
	then := time.Now().Add(-idleAge - time.Hour)
	for _, idle := range []string{full, empty} {
		if err := os.Chtimes(filepath.Join(root, "sessions", idle), then, then); err != nil {
			t.Fatal(err)
		}
	}
	id := newSession(t, st)
	u := &ui{t: t, store: st, id: id, fx: &fakeEffects{}}
	var err error
	if u.m, err = newModel(st, st.Session(id), u.fx); err != nil {
		t.Fatal(err)
	}
	u.resize(60, 30)
	return u, full, empty
}

func newSession(t *testing.T, st *store.Store) string {
	t.Helper()
	id, err := st.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (u *ui) exists(id string) bool {
	_, err := u.store.List(id)
	return err == nil
}

func TestExpiry_AsksAboutIdleSessionsListingTheirPins(t *testing.T) {
	u, full, empty := withIdleSessions(t)

	u.wantOnScreen("2 sessions have been idle for over 30 days", "Delete them? [y/N]")
	if line, _ := u.lineWith(full); !strings.Contains(line, "2 open pins") {
		t.Errorf("line for %s = %q, want 2 open pins", full, line)
	}
	if line, _ := u.lineWith(empty); !strings.Contains(line, "no open pins") {
		t.Errorf("line for %s = %q, want no open pins", empty, line)
	}
	if got := strings.Count(u.screen(), u.id); got != 1 {
		t.Errorf("the open session %s appears %d times, want only in the header:\n%s", u.id, got, u.screen())
	}
}

func TestExpiry_YesDeletesTheIdleSessions(t *testing.T) {
	u, full, empty := withIdleSessions(t)

	u.press("y")

	if u.exists(full) || u.exists(empty) {
		t.Error("idle sessions still exist after y")
	}
	u.wantOnScreen("No pins yet")
}

func TestExpiry_NoOrEnterKeepsTheIdleSessions(t *testing.T) {
	for _, key := range []string{"n", "enter"} {
		u, full, empty := withIdleSessions(t)

		u.press(key)

		if !u.exists(full) || !u.exists(empty) {
			t.Errorf("%s: idle sessions deleted", key)
		}
		u.wantOnScreen("No pins yet")
	}
}

// quits reports whether cmd, run, asks the program to quit.
func quits(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

func TestQuit_WorksFromTheSessionAndThePrompt(t *testing.T) {
	u := open(t, "one")
	p, _, _ := withIdleSessions(t)

	if !quits(u.press("q")) {
		t.Error("q does not quit")
	}
	if !quits(u.send(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})) {
		t.Error("ctrl+c does not quit")
	}
	if !quits(p.press("q")) {
		t.Error("q does not quit from the idle-sessions prompt")
	}
}

func TestBackground_LightTerminalSwitchesMarkdownColours(t *testing.T) {
	u := open(t, "# Heading\n\nSome **bold** text")
	dark := u.m.View().Content
	plain := u.screen()

	u.send(tea.BackgroundColorMsg{Color: color.White})

	if u.m.View().Content == dark {
		t.Error("rendering unchanged on a light background")
	}
	if u.screen() != plain {
		t.Errorf("text changed with the background:\n%s\nvs\n%s", plain, u.screen())
	}
}

func TestView_TurnsOnMouseClicksAndTheWheel(t *testing.T) {
	if got := open(t).m.View().MouseMode; got != tea.MouseModeCellMotion {
		t.Errorf("MouseMode = %v, want cell motion", got)
	}
}

func TestNotice_IsShownInTheHeader(t *testing.T) {
	st := store.New(t.TempDir())
	id := newSession(t, st)
	m, err := newModel(st, st.Session(id), &fakeEffects{}, WithNotice("Agent skill outdated: run pins update"))
	if err != nil {
		t.Fatal(err)
	}
	u := &ui{t: t, m: m, store: st, id: id}
	u.resize(80, 20)

	header, _ := u.lineWith(id)

	if !strings.Contains(header, "Agent skill outdated: run pins update") {
		t.Errorf("header = %q", header)
	}
}

func TestHeader_PutsTheCountsAtTheRightEdgeAndTheRestAfterTheSessionID(t *testing.T) {
	u := open(t, "one", "two")
	u.press("space")

	header := strings.SplitN(u.screen(), "\n", 2)[0]

	if want := "  " + u.id + " ⧉  · 1 selected"; !strings.HasPrefix(header, want) {
		t.Errorf("header = %q, want it to start with %q", header, want)
	}
	if want := "2 open · 1 watcher "; !strings.HasSuffix(header, want) || ansi.StringWidth(header) != 60 {
		t.Errorf("header = %q, want it to end with %q at the pane's width", header, want)
	}
}

func TestHeader_KeepsTheCountsWhenANoticeIsTooLong(t *testing.T) {
	st := store.New(t.TempDir())
	id := newSession(t, st)
	m, err := newModel(st, st.Session(id), &fakeEffects{}, WithNotice(strings.Repeat("long notice ", 10)), WithWatchers(func() int { return 1 }))
	if err != nil {
		t.Fatal(err)
	}
	u := &ui{t: t, m: m, store: st, id: id}
	u.resize(60, 20)

	header := strings.SplitN(u.screen(), "\n", 2)[0]

	if !strings.HasSuffix(header, "0 open · 1 watcher ") || ansi.StringWidth(header) > 60 {
		t.Errorf("header = %q, want it cut before the counts and no wider than 60", header)
	}
}

func TestView_PutsTheSortBarBetweenBlankLinesUnderTheHeader(t *testing.T) {
	u := open(t, "one")

	lines := strings.Split(u.screen(), "\n")

	if strings.TrimSpace(lines[1]) != "" || !strings.Contains(lines[2], "Sort  [ Pin number ↑ ]") ||
		strings.TrimSpace(lines[3]) != "" || !strings.Contains(lines[4], "#1") {
		t.Errorf("lines under the header = %q; want a blank line, the sort bar, a blank line, then pin #1", lines[1:5])
	}
}

func TestEmptySession_ShowsHeaderAndNoPinsYet(t *testing.T) {
	u := open(t)

	header := strings.SplitN(u.screen(), "\n", 2)[0]

	if !strings.Contains(header, u.id) || !strings.Contains(header, "0 open") {
		t.Errorf("header = %q, want session %q and 0 open", header, u.id)
	}
	u.wantOnScreen("No pins yet")
}

func TestSelect_SpaceSelectsPinsAndResolveTakesThemTogether(t *testing.T) {
	u := open(t, "one", "two", "three")

	u.press("space", "j", "j", "space")
	u.wantOnScreen("2 selected")
	selectedBefore := u.selected(1) && !u.selected(2) && u.selected(3)
	u.press("r")

	if !selectedBefore {
		t.Errorf("selected before resolving: 1=%v 2=%v 3=%v, want 1 and 3", u.selected(1), u.selected(2), u.selected(3))
	}
	if u.isOpen(1) || !u.isOpen(2) || u.isOpen(3) {
		t.Errorf("open after r: 1=%v 2=%v 3=%v, want only #2", u.isOpen(1), u.isOpen(2), u.isOpen(3))
	}
	u.wantOnScreen("Resolved #1, #3, u to undo", " 1 open")
	if strings.Contains(u.screen(), "selected") {
		t.Errorf("selection count still shown after resolving:\n%s", u.screen())
	}
	if !u.focused(2) {
		t.Errorf("focus after resolving #1 and #3 is not on #2:\n%s", u.screen())
	}
	if got := u.events(); !slices.Equal(got, []string{"resolved 1 3"}) {
		t.Errorf("events = %q, want one action resolving 1 and 3", got)
	}
}

func TestSelect_SpaceAgainDeselectsAndEscClearsAll(t *testing.T) {
	u := open(t, "one", "two", "three")

	u.press("space", "space")
	deselected := !u.selected(1)
	u.press("space", "j", "space", "esc", "r")

	if !deselected {
		t.Error("a second space did not deselect #1")
	}
	if !u.isOpen(1) || u.isOpen(2) || !u.isOpen(3) {
		t.Errorf("after esc, r resolved: 1=%v 2=%v 3=%v, want only the focused #2", !u.isOpen(1), !u.isOpen(2), !u.isOpen(3))
	}
}

func TestUndo_StepsBackThroughResolveActionsNewestFirst(t *testing.T) {
	u := open(t, "one", "two", "three")
	u.press("r")                        // resolves #1
	u.press("space", "j", "space", "r") // resolves #2 and #3

	u.press("u")
	afterFirst := !u.isOpen(1) && u.isOpen(2) && u.isOpen(3)
	u.wantOnScreen("Restored #2, #3")
	u.press("u")
	afterSecond := u.isOpen(1)
	u.press("u")

	if !afterFirst {
		t.Error("the first u did not restore exactly #2 and #3")
	}
	if !afterSecond {
		t.Error("the second u did not restore #1")
	}
	want := []string{"resolved 1", "resolved 2 3", "restored 2 3", "restored 1"}
	if got := u.events(); !slices.Equal(got, want) {
		t.Errorf("events = %q, want %q", got, want)
	}
}

func TestClick_OnResolveIgnoresTheSelectionOfOtherPins(t *testing.T) {
	u := open(t, "one", "two", "three")
	u.press("space")

	u.click("#2 ", "[ Resolve ]")

	if !u.isOpen(1) || u.isOpen(2) {
		t.Errorf("after clicking #2's Resolve with #1 selected: 1 open=%v, 2 open=%v", u.isOpen(1), u.isOpen(2))
	}
	if !u.selected(1) {
		t.Errorf("#1 is no longer selected:\n%s", u.screen())
	}
}

func TestClick_OnASelectedPinsNumberCopiesIt(t *testing.T) {
	u := open(t, "one", "two")
	u.press("j", "space")

	u.click("#2 ", "#2")

	if !slices.Equal(u.fx.copied, []string{"#2"}) {
		t.Errorf("copied %q, want #2", u.fx.copied)
	}
}

func TestRefresh_DeselectsAPinResolvedElsewhere(t *testing.T) {
	u := open(t, "one", "two")
	u.press("space", "j", "space")

	if _, _, err := u.store.Resolve(u.id, 1); err != nil {
		t.Fatal(err)
	}
	u.send(refresh{})

	u.wantOnScreen("1 selected")
	if got := u.events(); len(got) != 0 {
		t.Errorf("a resolve made elsewhere was recorded as the user's: %q", got)
	}
}

// openMemory starts the TUI on a memory session holding the given pins.
func openMemory(t *testing.T, pins ...string) *ui {
	t.Helper()
	st := store.New(t.TempDir())
	s, err := memory.Start(st, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	for _, p := range pins {
		if _, err := s.Add(p); err != nil {
			t.Fatal(err)
		}
	}
	u := &ui{t: t, store: st, id: s.ID(), fx: &fakeEffects{}}
	if u.m, err = newModel(st, s, u.fx); err != nil {
		t.Fatal(err)
	}
	u.resize(60, 30)
	return u
}

func TestMemorySession_IsLabelledInTheHeader(t *testing.T) {
	mem, disk := openMemory(t, "one"), open(t, "one")

	memHeader := strings.SplitN(mem.screen(), "\n", 2)[0]
	diskHeader := strings.SplitN(disk.screen(), "\n", 2)[0]

	if !strings.Contains(memHeader, "in memory only") {
		t.Errorf("memory session header = %q, want a memory label", memHeader)
	}
	if strings.Contains(diskHeader, "memory") {
		t.Errorf("disk session header = %q, want no memory label", diskHeader)
	}
}

func TestQuit_FromAMemorySessionWithOpenPinsAsksFirst(t *testing.T) {
	u := openMemory(t, "one", "two")

	asked := !quits(u.press("q"))
	u.wantOnScreen("Discard 2 open pins? y/n")
	stayed := !quits(u.press("n"))
	back := u.hasPin(1)
	u.press("q")
	confirmed := quits(u.press("y"))

	if !asked || !stayed || !back {
		t.Errorf("q asked first: %v; n stayed: %v; pins back after n: %v", asked, stayed, back)
	}
	if !confirmed {
		t.Error("y after q does not quit")
	}
	if empty := openMemory(t); !quits(empty.press("q")) {
		t.Error("q in an empty memory session asks instead of quitting")
	}
}

// typeText types text into the TUI one key at a time.
func (u *ui) typeText(text string) {
	u.t.Helper()
	for _, r := range text {
		u.send(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

var (
	altEnter = tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt}
	ctrlR    = tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl}
)

func TestMessage_EnterSendsOneMessageAboutTheSelectedPinsAndKeepsThemOpen(t *testing.T) {
	u := open(t, "one", "two", "three")
	u.press("space", "j", "space")

	u.press("a")
	u.wantOnScreen("Message about #1, #2", "Enter send", "ctrl+r send and resolve", "alt+enter new line", "Esc cancel")
	u.typeText("Use Postgres")
	u.press("enter")

	if got := u.events(); !slices.Equal(got, []string{"message 1 2: Use Postgres"}) {
		t.Errorf("events = %q, want one message about #1 and #2", got)
	}
	if !u.isOpen(1) || !u.isOpen(2) || !u.isOpen(3) {
		t.Error("sending a message resolved pins")
	}
	u.wantOnScreen("Message sent about #1, #2")
	if s := u.screen(); strings.Contains(s, "Message about") || strings.Contains(s, "selected") {
		t.Errorf("dialog or selection still shown after sending:\n%s", s)
	}
}

func TestMessage_CtrlRSendsItAndResolvesThePinsInOneAction(t *testing.T) {
	u := open(t, "one", "two")
	u.press("j")

	u.press("a")
	u.wantOnScreen("Message about #2")
	u.typeText("Approved")
	u.send(ctrlR)
	resolved := !u.isOpen(2) && u.isOpen(1)
	u.wantOnScreen("Resolved #2 with a message, u to undo")
	u.press("u")

	if !resolved {
		t.Error("ctrl+r did not resolve exactly #2")
	}
	if got := u.events(); !slices.Equal(got, []string{"resolved 2: Approved", "restored 2"}) {
		t.Errorf("events = %q, want one resolve carrying the message, then the restore", got)
	}
}

func TestMessage_KeepsNewLinesFromAltEnterAndFromPastes(t *testing.T) {
	u := open(t, "one")

	u.press("a")
	u.typeText("line one")
	u.send(altEnter)
	u.typeText("line two")
	u.send(tea.PasteMsg{Content: "\npasted\nlines"})
	u.press("enter")

	want := "message 1: line one\nline two\npasted\nlines"
	if got := u.events(); !slices.Equal(got, []string{want}) {
		t.Errorf("events = %q, want %q", got, want)
	}
}

func TestMessage_EscOrAnEmptyBoxSendsNothing(t *testing.T) {
	u := open(t, "one")

	u.press("a")
	u.typeText("never mind")
	u.press("esc")
	closed := !strings.Contains(u.screen(), "Message about")
	u.press("a")
	u.typeText("   ")
	u.press("enter")
	u.send(ctrlR)
	stillOpen := strings.Contains(u.screen(), "Message about")

	if !closed {
		t.Error("Esc did not close the dialog")
	}
	if !stillOpen {
		t.Error("an empty message closed the dialog")
	}
	if got := u.events(); len(got) != 0 || !u.isOpen(1) {
		t.Errorf("events = %q, #1 open = %v; want nothing sent or resolved", got, u.isOpen(1))
	}
}

func TestMessage_KeysTypeIntoTheBoxWhileItIsOpen(t *testing.T) {
	u := open(t, "one")

	u.press("a")
	quit := quits(u.press("q"))
	u.typeText("r u y")
	u.press("enter")

	if quit {
		t.Error("q quit the TUI while typing a message")
	}
	if got := u.events(); !slices.Equal(got, []string{"message 1: qr u y"}) {
		t.Errorf("events = %q, want the typed keys as the message", got)
	}
	if len(u.fx.copied) != 0 {
		t.Errorf("y copied %q while typing", u.fx.copied)
	}
}

func TestMessage_DialogSitsInTheMiddleOfThePane(t *testing.T) {
	u := open(t, "one")
	u.resize(80, 30)

	u.press("a")

	line, y := u.lineWith("Message about #1")
	left := len(line) - len(strings.TrimLeft(line, " "))
	right := 80 - ansi.StringWidth(strings.TrimRight(line, " "))
	if diff := left - right; diff < -1 || diff > 1 {
		t.Errorf("dialog top border %q: %d columns left, %d right; want it centred", line, left, right)
	}
	if y < 5 || y > 25 {
		t.Errorf("dialog top border on line %d of 30, want it near the middle", y)
	}
}

func TestMessage_NeedsAPin(t *testing.T) {
	u := open(t)

	u.press("a")

	if strings.Contains(u.screen(), "Message about") {
		t.Errorf("a opened the dialog in an empty session:\n%s", u.screen())
	}
}

func TestWatchers_AreCountedInTheHeader(t *testing.T) {
	u := open(t, "one")
	header := func() string { return strings.SplitN(u.screen(), "\n", 2)[0] }

	one := header()
	u.watchers = 2
	u.send(refresh{})
	two := header()
	u.watchers = 0
	u.send(refresh{})
	none := header()

	if !strings.Contains(one, "1 watcher") || !strings.Contains(two, "2 watchers") || !strings.Contains(none, "0 watchers") {
		t.Errorf("headers with 1, 2 and 0 watchers = %q, %q, %q", one, two, none)
	}
}

func TestMessage_IsRefusedWhileNoWatcherFollows(t *testing.T) {
	u := open(t, "one")
	u.watchers = 0
	u.send(refresh{})

	u.press("a")
	refusedOpen := !strings.Contains(u.screen(), "Message about")
	u.wantOnScreen("No watchers, so a message would reach no one")
	u.watchers = 1
	u.send(refresh{})
	u.press("a")
	u.typeText("still there?")
	u.watchers = 0
	u.send(refresh{})
	u.press("enter")
	keptText := strings.Contains(u.screen(), "still there?")

	if !refusedOpen {
		t.Error("a opened the dialog with no watchers")
	}
	if !keptText {
		t.Errorf("sending once the last watcher left closed the dialog or lost the text:\n%s", u.screen())
	}
	if got := u.events(); len(got) != 0 {
		t.Errorf("events = %q, want no message sent", got)
	}
}

// clickResolve clicks where pin n's Resolve button is laid out, whatever is drawn over it.
func (u *ui) clickResolve(n int) {
	u.t.Helper()
	l := u.m.layoutBody()
	for _, r := range l.regions {
		if r.action == (action{resolvePin, n}) {
			y := u.m.bodyTop() + r.line - u.m.visibleStart(len(l.lines))
			u.send(tea.MouseClickMsg{X: r.x0, Y: y, Button: tea.MouseLeft})
			return
		}
	}
	u.t.Fatalf("pin #%d has no Resolve button", n)
}

func TestClick_DoesNothingToPinsHiddenBehindAPrompt(t *testing.T) {
	idle, _, _ := withIdleSessions(t)
	idle.addPin("one")
	idle.refresh()
	quitting := openMemory(t, "one")
	quitting.press("q")

	idle.clickResolve(1)
	quitting.clickResolve(1)

	if !idle.isOpen(1) || len(idle.events()) > 0 {
		t.Errorf("a click under the idle-sessions prompt resolved #1:\n%s", idle.screen())
	}
	if pins, err := quitting.m.sess.List(); err != nil || len(pins) != 1 {
		t.Errorf("a click under the quit question left pins %v, err %v; want #1 open", pins, err)
	}
}

func TestMessage_CtrlRStillSendsTheMessageWhenThePinWasResolvedElsewhere(t *testing.T) {
	// Whether or not the TUI reread the session since, the pin is gone by the time the user sends.
	for _, reread := range []bool{false, true} {
		u := open(t, "one")
		u.press("a")
		u.typeText("Thanks")
		if _, _, err := u.store.Resolve(u.id, 1); err != nil {
			t.Fatal(err)
		}
		if reread {
			u.refresh()
		}

		u.send(ctrlR)

		if got := u.events(); !slices.Equal(got, []string{"message 1: Thanks"}) {
			t.Errorf("reread %v: events = %q, want the message on its own", reread, got)
		}
		u.wantOnScreen("Message sent about #1 (already resolved)")
	}
}

func TestDialogs_AreNeverWiderThanThePane(t *testing.T) {
	for _, keys := range []string{"a", "o", "?"} {
		u := open(t, "one")
		u.resize(20, 30)

		u.press(keys)

		// The focused pin behind has a heavy border, so light border lines belong to the dialog.
		for _, l := range strings.Split(u.screen(), "\n") {
			if w := ansi.StringWidth(l); strings.ContainsAny(l, "╭│╰") && w > 20 {
				t.Errorf("%s: dialog line %q is %d columns wide in a 20-column pane", keys, l, w)
			}
		}
	}
}

func TestHelp_ListsTheClickOnItsButton(t *testing.T) {
	u := open(t, "one")
	u.resize(100, 40)

	u.press("?")

	if line, _ := u.lineWith("click Help"); !strings.Contains(line, "this help") {
		t.Errorf("help line = %q, want the Help button's click described", line)
	}
}

func TestHelp_ScrollsWithTheWheel(t *testing.T) {
	u := open(t, "one")
	u.resize(60, 18)
	u.press("?")

	for range 6 {
		u.send(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	}

	if s := u.screen(); !strings.Contains(s, "wheel") || strings.Contains(s, "↑↓ j k") {
		t.Errorf("after scrolling the help with the wheel, want its last lines in view:\n%s", s)
	}
}

func TestClick_OnAPinsTextFocusesIt(t *testing.T) {
	u := open(t, "one", "two")

	u.click("two", "two")

	if !u.focused(2) {
		t.Errorf("a click on #2's text didn't focus it:\n%s", u.screen())
	}
}

func TestRefresh_MarksAPinEditedElsewhereAndShowsItsNewText(t *testing.T) {
	u := open(t, "one", "two")

	if err := u.store.Edit(u.id, 2, "two, revised"); err != nil {
		t.Fatal(err)
	}
	u.refresh()

	u.wantOnScreen("#2 edited ", "two, revised")
	if strings.Contains(u.screen(), "#1 edited") {
		t.Errorf("#1 is marked edited:\n%s", u.screen())
	}
}

func TestFooter_DropsTheStateOfCopyOnSelectBeforeTheBells(t *testing.T) {
	u := open(t, "one")

	u.resize(60, 30)
	wide := u.footer()
	u.resize(40, 30)
	narrow := u.footer()

	if !strings.HasSuffix(wide, "  "+toggles+" ") {
		t.Errorf("footer in 60 columns = %q, want both states", wide)
	}
	if !strings.HasSuffix(narrow, "  bell: off ") || strings.Contains(narrow, "copy on select") {
		t.Errorf("footer in 40 columns = %q, want only the bell's state", narrow)
	}
}

func TestUndo_RestoresTheTextAnAgentGaveThePinJustBeforeItWasResolvedAndMarksItEdited(t *testing.T) {
	u := open(t, "original")

	// The edit lands between two rereads, so the TUI still holds the original text when the user resolves.
	if err := u.store.Edit(u.id, 1, "edited by an agent"); err != nil {
		t.Fatal(err)
	}
	u.press("r", "u")

	pins, err := u.store.List(u.id)
	if err != nil {
		t.Fatal(err)
	}
	if len(pins) != 1 || pins[0].Text != "edited by an agent" {
		t.Errorf("pins after undo = %v, want #1 with the agent's text", pins)
	}
	u.wantOnScreen("#1 edited ", "edited by an agent")
}
