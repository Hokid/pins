// Package diff describes how a text changed, line by line, in the unified diff format.
package diff

import (
	"fmt"
	"strings"
)

// context is how many unchanged lines a hunk shows around a change.
const context = 1

// Unified returns the changes from old to new as unified diff hunks, without the file header, or "" when the two
// have the same lines.
func Unified(old, new string) string {
	ops := script(lines(old), lines(new))
	var b strings.Builder
	for i := 0; i < len(ops); {
		if ops[i].kind == same {
			i++
			continue
		}
		// Changes with no more than 2*context unchanged lines between them share a hunk, as their context would
		// touch.
		start := max(i-context, 0)
		end := i
		for j := i; j < len(ops); j++ {
			if ops[j].kind == same {
				continue
			}
			if j-end-1 > 2*context {
				break
			}
			end = j
		}
		end = min(end+context+1, len(ops))
		writeHunk(&b, ops[start:end])
		i = end
	}
	return strings.TrimSuffix(b.String(), "\n")
}

type kind byte

const (
	same    kind = ' '
	removed kind = '-'
	added   kind = '+'
)

// op is one line of the edit script, with its line numbers in the old and the new text, counted from 1.
type op struct {
	kind       kind
	line       string
	oldN, newN int
}

func writeHunk(b *strings.Builder, ops []op) {
	var oldCount, newCount int
	for _, o := range ops {
		if o.kind != added {
			oldCount++
		}
		if o.kind != removed {
			newCount++
		}
	}
	fmt.Fprintf(b, "@@ -%s +%s @@\n", span(ops[0].oldN, oldCount), span(ops[0].newN, newCount))
	for _, o := range ops {
		b.WriteByte(byte(o.kind))
		b.WriteString(o.line)
		b.WriteByte('\n')
	}
}

// span is a hunk's range in one text: its first line and its length, which is left out when it is 1. An empty range
// names the line before it, as diff does.
func span(first, count int) string {
	switch count {
	case 0:
		return fmt.Sprintf("%d,0", first-1)
	case 1:
		return fmt.Sprint(first)
	}
	return fmt.Sprintf("%d,%d", first, count)
}

func lines(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

// script is the shortest edit script from a to b, found by longest common subsequence. The common head and tail
// are taken off first, so the usual small edit costs no more than a pass over the lines.
func script(a, b []string) []op {
	head := 0
	for head < len(a) && head < len(b) && a[head] == b[head] {
		head++
	}
	tail := 0
	for tail < len(a)-head && tail < len(b)-head && a[len(a)-1-tail] == b[len(b)-1-tail] {
		tail++
	}
	midA, midB := a[head:len(a)-tail], b[head:len(b)-tail]

	// lcs[i][j] is the length of the longest common subsequence of midA[i:] and midB[j:].
	lcs := make([][]int, len(midA)+1)
	for i := range lcs {
		lcs[i] = make([]int, len(midB)+1)
	}
	for i := len(midA) - 1; i >= 0; i-- {
		for j := len(midB) - 1; j >= 0; j-- {
			if midA[i] == midB[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}

	var ops []op
	oldN, newN := 1, 1
	emit := func(k kind, line string) {
		ops = append(ops, op{k, line, oldN, newN})
		if k != added {
			oldN++
		}
		if k != removed {
			newN++
		}
	}
	for _, l := range a[:head] {
		emit(same, l)
	}
	i, j := 0, 0
	for i < len(midA) || j < len(midB) {
		switch {
		case i < len(midA) && j < len(midB) && midA[i] == midB[j]:
			emit(same, midA[i])
			i, j = i+1, j+1
		case j == len(midB) || i < len(midA) && lcs[i+1][j] >= lcs[i][j+1]:
			emit(removed, midA[i])
			i++
		default:
			emit(added, midB[j])
			j++
		}
	}
	for _, l := range a[len(a)-tail:] {
		emit(same, l)
	}
	return ops
}
