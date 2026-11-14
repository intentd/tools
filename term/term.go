package term

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"
)

// IsTerminal reports whether stdin is an interactive terminal. False in CI,
func IsTerminal() bool {
	return term.IsTerminal(int(os.Stdin.Fd()))
}

// Confirm prints question followed by a y/N prompt and reads one line from
// stdin. Returns true for "y"/"yes" (case-insensitive), false for anything
// else, including empty input and EOF. The default is "no".
//
//	ok := term.Confirm("Push anyway?")
//	if !ok { return fmt.Errorf("aborted") }
func Confirm(question string) (bool, error) {
	return ConfirmFrom(question, os.Stdin, os.Stdout)
}

// ConfirmFrom is Confirm with explicit reader and writer, so it is testable
// without a real terminal.
func ConfirmFrom(question string, in io.Reader, out io.Writer) (bool, error) {
	fmt.Fprintf(out, "%s [y/N]: ", question)

	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && err != io.EOF {
		return false, err
	}

	answer := strings.ToLower(strings.TrimSpace(line))
	return answer == "y" || answer == "yes", nil
}

// Width is the terminal's width in columns: stdout's, 80 when it isn't a
// terminal or can't say.
func Width() int {
	if w, _, err := term.GetSize(int(os.Stdout.Fd())); err == nil && w > 0 {
		return w
	}
	return 80
}

// Fit is s cut to n visible characters, ending in "…" when it was longer:
// characters, not bytes, and ANSI color codes don't count. A line that fits
// the terminal is redrawn in place; one that wraps is not.
func Fit(s string, n int) string {
	if n <= 0 {
		return ""
	}
	var b strings.Builder
	visible := 0
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == '\x1b' {
			// An escape sequence, up to its final letter: kept, not counted.
			j := i
			for j < len(runes) && !(runes[j] >= 'A' && runes[j] <= 'Z' || runes[j] >= 'a' && runes[j] <= 'z') {
				j++
			}
			if j < len(runes) {
				b.WriteString(string(runes[i : j+1]))
			}
			i = j
			continue
		}
		if visible == n-1 && visibleLen(runes[i:]) > 1 {
			b.WriteString("…")
			if strings.Contains(s, "\x1b[") {
				b.WriteString(ColorReset)
			}
			return b.String()
		}
		b.WriteRune(r)
		visible++
	}
	return b.String()
}

// visibleLen is how many characters of rs show: escape sequences don't.
func visibleLen(rs []rune) int {
	n := 0
	for i := 0; i < len(rs); i++ {
		if rs[i] == '\x1b' {
			for i < len(rs) && !(rs[i] >= 'A' && rs[i] <= 'Z' || rs[i] >= 'a' && rs[i] <= 'z') {
				i++
			}
			continue
		}
		n++
	}
	return n
}
