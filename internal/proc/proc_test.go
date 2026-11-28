package proc

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestMain(m *testing.M) {
	// ancestorOf runs this binary again as a grandchild, which prints what Ancestor finds above it.
	if name := os.Getenv("PROC_TEST_ANCESTOR"); name != "" {
		key, err := Ancestor(os.Getpid(), name)
		if err != nil {
			fmt.Print("error: " + err.Error())
		} else {
			fmt.Print(key.String())
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// ancestorOf runs this test binary under a shell started as argv0, and returns what Ancestor(name) found from inside
// it and the shell's PID.
func ancestorOf(t *testing.T, argv0, name string) (found, shell string) {
	t.Helper()
	cmd := exec.Command("sh", "-c", `"$0"; echo " shell=$$"`, os.Args[0])
	cmd.Args[0] = argv0
	cmd.Env = append(os.Environ(), "PROC_TEST_ANCESTOR="+name)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	found, shell, _ = strings.Cut(strings.TrimSpace(string(out)), " shell=")
	return found, shell
}

func TestLookup_DescribesThisProcessAndItsParent(t *testing.T) {
	me, err := Lookup(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}

	if me.PPID != os.Getppid() {
		t.Errorf("PPID = %d, want %d", me.PPID, os.Getppid())
	}
	if me.Start == "" || me.Name == "" {
		t.Errorf("Lookup(self) = %+v, want a name and a start time", me)
	}
}

func TestAncestor_FindsTheNearestProcessWithTheName(t *testing.T) {
	found, shell := ancestorOf(t, "sh", "sh")

	if pid, _, _ := strings.Cut(found, "-"); pid != shell {
		t.Errorf("Ancestor found %q, want the sh process %s", found, shell)
	}
}

func TestAncestor_FindsAProcessByItsCommandLineWhenItsNameDiffers(t *testing.T) {
	// The shell's process name stays sh; only its command line says agent, as with a program started through a
	// link to a file with another name.
	found, shell := ancestorOf(t, "agent", "agent")

	if pid, _, _ := strings.Cut(found, "-"); pid != shell {
		t.Errorf("Ancestor found %q, want the shell started as agent, %s", found, shell)
	}
}

func TestKey_IsAliveOnlyWhileItsProcessRuns(t *testing.T) {
	cmd := exec.Command("sleep", "60")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	stop := func() {
		cmd.Process.Kill()
		cmd.Wait()
	}
	t.Cleanup(stop)
	info, err := Lookup(cmd.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	key := info.Key()
	reused := Key{PID: info.PID, Start: info.Start + "0"}

	running := key.Alive()
	stop()

	if !running {
		t.Error("key of a running process is not alive")
	}
	if key.Alive() {
		t.Error("key is still alive after its process ended")
	}
	if reused.Alive() {
		t.Error("a key with another start time counts as alive")
	}
}

func TestParseKey_ReadsWhatStringWrites(t *testing.T) {
	k := Key{PID: 4242, Start: "987654"}

	got, ok := ParseKey(k.String())

	if !ok || got != k {
		t.Errorf("ParseKey(%q) = %+v, %v", k.String(), got, ok)
	}
	if _, ok := ParseKey("4242"); ok {
		t.Error("ParseKey accepted a name without a start time")
	}
}
