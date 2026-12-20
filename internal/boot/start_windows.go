package boot

import (
	"syscall"
	"time"
)

func start() int64 {
	ms, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetTickCount64").Call()
	return time.Now().Add(-time.Duration(ms) * time.Millisecond).Unix()
}
