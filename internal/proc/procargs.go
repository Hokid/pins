package proc

import (
	"bytes"
	"encoding/binary"
)

// parseProcArgs reads a process's arguments from macOS's kern.procargs2 sysctl: argc, then the executable's path,
// NUL padding, the arguments and the environment. It returns nil when the buffer ends early.
func parseProcArgs(buf []byte) []string {
	if len(buf) < 4 {
		return nil
	}
	argc := int(binary.NativeEndian.Uint32(buf))
	path, rest, ok := bytes.Cut(buf[4:], []byte{0})
	if !ok || len(path) == 0 {
		return nil
	}
	rest = bytes.TrimLeft(rest, "\x00")
	args := make([]string, 0, argc)
	for len(args) < argc {
		arg, tail, ok := bytes.Cut(rest, []byte{0})
		if !ok {
			return nil
		}
		args = append(args, string(arg))
		rest = tail
	}
	return args
}
