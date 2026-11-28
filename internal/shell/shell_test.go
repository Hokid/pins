package shell

import (
	"os/exec"
	"testing"
)

func TestQuote_KeepsAnyTextOneWordForTheShell(t *testing.T) {
	for _, s := range []string{"plain", "with space", "it's", `"$HOME" and \n`, ""} {
		out, err := exec.Command("sh", "-c", "printf %s "+Quote(s)).Output()
		if err != nil {
			t.Fatal(err)
		}
		if string(out) != s {
			t.Errorf("the shell read %s as %q, want %q", Quote(s), out, s)
		}
	}
}
