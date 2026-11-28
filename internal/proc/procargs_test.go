package proc

import (
	"encoding/binary"
	"slices"
	"testing"
)

func TestParseProcArgs_ReadsTheArgumentsAfterTheExecutablePath(t *testing.T) {
	// The layout of macOS's kern.procargs2: argc, the executable's path, NUL padding, the arguments, the environment.
	buf := binary.NativeEndian.AppendUint32(nil, 3)
	buf = append(buf, "/Users/me/.local/share/agent/versions/2.1.332\x00\x00\x00\x00"...)
	buf = append(buf, "agent\x00--resume\x00abc\x00HOME=/Users/me\x00"...)

	got := parseProcArgs(buf)

	if want := []string{"agent", "--resume", "abc"}; !slices.Equal(got, want) {
		t.Errorf("parseProcArgs = %q, want %q", got, want)
	}
}

func TestParseProcArgs_ReturnsNothingForATruncatedBuffer(t *testing.T) {
	for _, buf := range [][]byte{nil, {3, 0}, binary.NativeEndian.AppendUint32(nil, 2)} {
		if got := parseProcArgs(buf); got != nil {
			t.Errorf("parseProcArgs(%q) = %q, want nil", buf, got)
		}
	}
}
