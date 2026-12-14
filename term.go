package main

import (
	"os"
	"syscall"
	"unsafe"
)

// isTerminal reports whether f is a terminal.
func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

// colorFor reports whether to use colors on f: only on a terminal, and not
// when NO_COLOR is set (https://no-color.org).
func colorFor(f *os.File) bool {
	return isTerminal(f) && os.Getenv("NO_COLOR") == ""
}

// termWidth is f's width in columns, or 0 when unknown.
func termWidth(f *os.File) int {
	var ws struct{ rows, cols, x, y uint16 }
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), syscall.TIOCGWINSZ, uintptr(unsafe.Pointer(&ws)))
	if errno != 0 {
		return 0
	}
	return int(ws.cols)
}
