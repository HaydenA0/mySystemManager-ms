// Package prompt reads answers typed in the terminal. It edits the line
// itself (Backspace, arrows, Ctrl+U, Ctrl+W), whatever the terminal's erase
// key is, and Ctrl+C stops the question instead of being ignored.
package prompt

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"
	"unicode"
	"unsafe"
)

// ErrInterrupted is returned when Ctrl+C is pressed at a question.
var ErrInterrupted = errors.New("interrupted")

// Reader reads answers from In, writing the question and the line being
// typed to Out.
type Reader struct {
	In  *os.File
	Out io.Writer
	buf *bufio.Reader
}

// ReadLine shows question and returns the answer, trimmed. When In is not a
// terminal, it reads a plain line.
func (r *Reader) ReadLine(question string) (string, error) {
	if r.buf == nil {
		r.buf = bufio.NewReader(r.In)
	}
	restore, err := rawMode(r.In)
	if err != nil { // not a terminal: piped answers
		fmt.Fprint(r.Out, question)
		s, err := r.buf.ReadString('\n')
		if err != nil && s == "" {
			fmt.Fprintln(r.Out)
			return "", io.EOF
		}
		return strings.TrimSpace(s), nil
	}
	defer restore()
	return edit(r.buf, r.Out, question)
}

// edit reads keys from in and keeps the line drawn on out, until Enter.
func edit(in *bufio.Reader, out io.Writer, question string) (string, error) {
	var line []rune
	pos := 0
	draw := func() {
		fmt.Fprintf(out, "\r\x1b[2K%s%s", question, string(line))
		if back := len(line) - pos; back > 0 {
			fmt.Fprintf(out, "\x1b[%dD", back)
		}
	}
	draw()
	for {
		r, _, err := in.ReadRune()
		if err != nil {
			fmt.Fprint(out, "\r\n")
			return "", io.EOF
		}
		switch r {
		case '\r', '\n':
			fmt.Fprint(out, "\r\n")
			return strings.TrimSpace(string(line)), nil
		case 3: // Ctrl+C
			fmt.Fprint(out, "^C\r\n")
			return "", ErrInterrupted
		case 4: // Ctrl+D: end of input on an empty line
			if len(line) == 0 {
				fmt.Fprint(out, "\r\n")
				return "", io.EOF
			}
		case 127, 8: // Backspace, whichever code the terminal sends
			if pos > 0 {
				line = append(line[:pos-1], line[pos:]...)
				pos--
			}
		case 21: // Ctrl+U: clear the line
			line, pos = line[:0], 0
		case 23: // Ctrl+W: delete the word before the cursor
			start := pos
			for start > 0 && line[start-1] == ' ' {
				start--
			}
			for start > 0 && line[start-1] != ' ' {
				start--
			}
			line = append(line[:start], line[pos:]...)
			pos = start
		case 1: // Ctrl+A
			pos = 0
		case 5: // Ctrl+E
			pos = len(line)
		case 27: // escape sequences: arrows, Home, End, Delete
			pos, line = escape(in, line, pos)
		default:
			if unicode.IsPrint(r) {
				line = append(line[:pos], append([]rune{r}, line[pos:]...)...)
				pos++
			}
		}
		draw()
	}
}

// escape handles the key sequence after ESC.
func escape(in *bufio.Reader, line []rune, pos int) (int, []rune) {
	if b, err := in.ReadByte(); err != nil || (b != '[' && b != 'O') {
		return pos, line
	}
	var seq []byte
	for {
		b, err := in.ReadByte()
		if err != nil {
			return pos, line
		}
		seq = append(seq, b)
		if b >= 0x40 && b <= 0x7e { // the final byte
			break
		}
	}
	switch string(seq) {
	case "D": // ←
		if pos > 0 {
			pos--
		}
	case "C": // →
		if pos < len(line) {
			pos++
		}
	case "H", "1~", "7~": // Home
		pos = 0
	case "F", "4~", "8~": // End
		pos = len(line)
	case "3~": // Delete
		if pos < len(line) {
			line = append(line[:pos], line[pos+1:]...)
		}
	}
	return pos, line
}

// rawMode makes f send each key as it is pressed, without echo and without
// turning Ctrl+C into a signal. It fails when f is not a terminal.
func rawMode(f *os.File) (restore func(), err error) {
	var old syscall.Termios
	if err := ioctl(f, syscall.TCGETS, &old); err != nil {
		return nil, err
	}
	raw := old
	raw.Lflag &^= syscall.ICANON | syscall.ECHO | syscall.ISIG | syscall.IEXTEN
	raw.Iflag &^= syscall.ICRNL | syscall.IXON
	raw.Cc[syscall.VMIN], raw.Cc[syscall.VTIME] = 1, 0
	if err := ioctl(f, syscall.TCSETS, &raw); err != nil {
		return nil, err
	}
	return func() { ioctl(f, syscall.TCSETS, &old) }, nil
}

func ioctl(f *os.File, req uintptr, t *syscall.Termios) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), req, uintptr(unsafe.Pointer(t)))
	if errno != 0 {
		return errno
	}
	return nil
}
