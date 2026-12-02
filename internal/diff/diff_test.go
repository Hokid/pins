package diff

import (
	"strings"
	"testing"
)

func TestUnified(t *testing.T) {
	tests := []struct {
		name     string
		old, new string
		want     []string
	}{
		{
			name: "shows a changed line between one line of context on each side",
			old:  "Approve\n\n- [ ] add email\n- [ ] drop legacy\n- [ ] backfill\n",
			new:  "Approve\n\n- [ ] add email\n- [x] drop legacy\n- [ ] backfill\n",
			want: []string{
				"@@ -3,3 +3,3 @@",
				" - [ ] add email",
				"-- [ ] drop legacy",
				"+- [x] drop legacy",
				" - [ ] backfill",
			},
		},
		{
			name: "has no context line before a change to the first line",
			old:  "one\ntwo\nthree",
			new:  "ONE\ntwo\nthree",
			want: []string{"@@ -1,2 +1,2 @@", "-one", "+ONE", " two"},
		},
		{
			name: "counts lines added at the end",
			old:  "one\ntwo",
			new:  "one\ntwo\nthree\nfour",
			want: []string{"@@ -2 +2,3 @@", " two", "+three", "+four"},
		},
		{
			name: "counts a removed line",
			old:  "one\ntwo\nthree",
			new:  "one\nthree",
			want: []string{"@@ -1,3 +1,2 @@", " one", "-two", " three"},
		},
		{
			name: "names the line before an empty range",
			old:  "",
			new:  "one",
			want: []string{"@@ -0,0 +1 @@", "+one"},
		},
		{
			name: "puts changes far apart in separate hunks",
			old:  "a\nb\nc\nd\ne\nf\ng",
			new:  "A\nb\nc\nd\ne\nf\nG",
			want: []string{"@@ -1,2 +1,2 @@", "-a", "+A", " b", "@@ -6,2 +6,2 @@", " f", "-g", "+G"},
		},
		{
			name: "joins changes whose context would touch",
			old:  "a\nb\nc\nd",
			new:  "A\nb\nc\nD",
			want: []string{"@@ -1,4 +1,4 @@", "-a", "+A", " b", " c", "-d", "+D"},
		},
		{
			name: "is empty when the lines are the same",
			old:  "one\ntwo\n",
			new:  "one\ntwo",
			want: nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, want := Unified(tt.old, tt.new), strings.Join(tt.want, "\n"); got != want {
				t.Errorf("Unified:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}
