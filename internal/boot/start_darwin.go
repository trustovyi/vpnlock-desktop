package boot

import (
	"encoding/binary"
	"syscall"
)

func start() int64 {
	// kern.boottime is a timeval. Sysctl may trim a trailing NUL.
	raw, err := syscall.Sysctl("kern.boottime")
	if err != nil || len(raw) < 8 {
		return 0
	}
	return int64(binary.NativeEndian.Uint64([]byte(raw[:8])))
}
