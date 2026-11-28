package store

import (
	_ "embed"
	"strings"
)

// EFF short word list 2: every word has a unique 3-letter prefix and any two words are at least 3 edits apart,
// so a mistyped session ID never names another session. See: https://www.eff.org/dice
//
//go:embed eff_short_wordlist_2_0.txt
var wordList string

// words holds the list's words; each line is "<dice roll>\t<word>".
var words = parseWords(wordList)

var wordSet = func() map[string]bool {
	set := make(map[string]bool, len(words))
	for _, w := range words {
		set[w] = true
	}
	return set
}()

// IsSessionID reports whether id can be a session ID: a word from the list. Only those can, which also keeps IDs
// path-safe.
func IsSessionID(id string) bool { return wordSet[id] }

func parseWords(list string) []string {
	var out []string
	for line := range strings.Lines(list) {
		_, word, _ := strings.Cut(strings.TrimSpace(line), "\t")
		out = append(out, word)
	}
	return out
}
