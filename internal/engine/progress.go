package engine

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// progress collects a running command's output: it keeps all of it (shown if
// the step fails), copies it to log, and tracks the latest line for the live
// view.
type progress struct {
	mu      sync.Mutex
	all     bytes.Buffer
	log     io.Writer
	partial []byte // the line being written, not yet ended
	last    string // the latest complete, non-empty line
}

func (p *progress) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.all.Write(b)
	if p.log != nil {
		p.log.Write(b)
	}
	for _, c := range b {
		// \r ends a line too: progress bars redraw themselves with it
		if c == '\n' || c == '\r' {
			if l := clean(string(p.partial)); l != "" {
				p.last = l
			}
			p.partial = p.partial[:0]
			continue
		}
		p.partial = append(p.partial, c)
	}
	return len(b), nil
}

// latest is the line the command is on: the one being written, or else the
// last one it finished.
func (p *progress) latest() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if l := clean(string(p.partial)); l != "" {
		return l
	}
	return p.last
}

// tail is the last n lines of all output.
func (p *progress) tail(n int) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var lines []string
	for _, l := range strings.Split(strings.ReplaceAll(p.all.String(), "\r", "\n"), "\n") {
		if l = clean(l); l != "" {
			lines = append(lines, l)
		}
	}
	return lines[max(0, len(lines)-n):]
}

var ansi = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)

// clean removes color codes and surrounding space from an output line.
func clean(s string) string {
	return strings.TrimSpace(ansi.ReplaceAllString(s, ""))
}

var count = regexp.MustCompile(`\((\d+)/(\d+)\)`)

// percent finds a count like pacman's "(23/61) installing ..." in line.
func percent(line string) (int, bool) {
	m := count.FindStringSubmatch(line)
	if m == nil {
		return 0, false
	}
	n, _ := strconv.Atoi(m[1])
	total, _ := strconv.Atoi(m[2])
	if total == 0 || n > total {
		return 0, false
	}
	return n * 100 / total, true
}

var spinner = []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")

// runLive runs script, shown as cmd, with its output going to p, while
// redrawing two lines in place: the command with a spinner and the time
// taken, and under it the latest line of output. Both lines are cleared when
// it ends.
func (e *Engine) runLive(ctx context.Context, cmd, script string, p *progress) error {
	stop := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		start := time.Now()
		tick := time.NewTicker(100 * time.Millisecond)
		defer tick.Stop()
		for frame := 0; ; frame++ {
			if frame > 0 {
				fmt.Fprint(e.Out, "\x1b[2A") // back to the first of our two lines
			}
			e.drawLive(cmd, p.latest(), spinner[frame%len(spinner)], time.Since(start))
			select {
			case <-stop:
				fmt.Fprint(e.Out, "\x1b[2A\x1b[J") // clear both lines
				return
			case <-tick.C:
			}
		}
	}()
	err := e.Shell.Run(ctx, script, p)
	close(stop)
	<-stopped
	return err
}

func (e *Engine) drawLive(cmd, latest string, spin rune, took time.Duration) {
	width := e.Width
	if width <= 0 {
		width = 80
	}
	first, _, more := strings.Cut(cmd, "\n")
	if more {
		first += " …"
	}
	elapsed := fmt.Sprintf("%d:%02d", int(took.Minutes()), int(took.Seconds())%60)
	status := e.paint(yellow, fmt.Sprintf("%-11s", string(spin)+" run"))
	first = truncate(first, width-15-len(elapsed)-3)
	fmt.Fprintf(e.Out, "\r\x1b[2K  %s  %s  %s\n", status, first, e.paint(dim, elapsed))

	if pct, ok := percent(latest); ok {
		latest = fmt.Sprintf("[%3d%%] %s", pct, latest)
	}
	fmt.Fprintf(e.Out, "\r\x1b[2K%s%s\n", strings.Repeat(" ", 15), e.paint(dim, truncate(latest, width-15-1)))
}

// truncate cuts s to at most n characters, marking the cut with "…".
func truncate(s string, n int) string {
	r := []rune(s)
	if n < 1 {
		return ""
	}
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
