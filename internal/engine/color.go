package engine

// ANSI styles, used only when Engine.Color is set.
const (
	bold   = "1"
	dim    = "2"
	red    = "31"
	green  = "32"
	yellow = "33"
	cyan   = "36"
)

// paint wraps s in an ANSI style when e.Color is set.
func (e *Engine) paint(style, s string) string {
	if !e.Color {
		return s
	}
	return "\x1b[" + style + "m" + s + "\x1b[0m"
}

// Red is s in red, when e.Color is set.
func (e *Engine) Red(s string) string {
	return e.paint(red, s)
}
