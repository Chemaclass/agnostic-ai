package cli

import (
	"bytes"
	"io"
	"strings"

	"github.com/spf13/cobra"
)

// doctorQuietWriter filters the doctor report for --quiet. It drops each
// passing line (✓) with the lines indented under it, and each section
// left with no line. Findings, their detail and the next step pass
// through unchanged.
type doctorQuietWriter struct {
	out io.Writer
	// partial is a line still waiting for its newline.
	partial []byte
	// pending holds the blank line and the header of a section that has
	// printed nothing yet.
	pending []string
	// afterBlank means the previous line was blank, so a line at
	// column 0 is a section header.
	afterBlank bool
	// dropBelow is the indent of the passing line being dropped, or -1.
	dropBelow int
}

func newDoctorQuietWriter(out io.Writer) *doctorQuietWriter {
	return &doctorQuietWriter{out: out, dropBelow: -1}
}

func (w *doctorQuietWriter) Write(p []byte) (int, error) {
	w.partial = append(w.partial, p...)
	for {
		i := bytes.IndexByte(w.partial, '\n')
		if i < 0 {
			return len(p), nil
		}
		line := string(w.partial[:i])
		w.partial = w.partial[i+1:]
		if err := w.line(line, "\n"); err != nil {
			return len(p), err
		}
	}
}

// flush writes a last line that had no newline.
func (w *doctorQuietWriter) flush() error {
	if len(w.partial) == 0 {
		return nil
	}
	line := string(w.partial)
	w.partial = nil
	return w.line(line, "")
}

func (w *doctorQuietWriter) line(line, end string) error {
	body := strings.TrimLeft(line, " ")
	indent := len(line) - len(body)
	if body == "" {
		// A blank line ends a section: forget a header nothing followed.
		w.pending, w.afterBlank, w.dropBelow = []string{line + end}, true, -1
		return nil
	}
	header := w.afterBlank && indent == 0
	w.afterBlank = false
	if header {
		w.pending = append(w.pending, line+end)
		return nil
	}
	if w.dropBelow >= 0 && indent > w.dropBelow {
		return nil
	}
	w.dropBelow = -1
	if strings.HasPrefix(body, "✓") {
		w.dropBelow = indent
		return nil
	}
	for _, held := range append(w.pending, line+end) {
		if _, err := io.WriteString(w.out, held); err != nil {
			return err
		}
	}
	w.pending = nil
	return nil
}

// quietDoctorReport runs the text report. Under --quiet it sends the
// report and the drift lines, which go to the log sink, through a
// doctorQuietWriter. Prompts and warnings go to stderr and are not
// filtered.
func quietDoctorReport(cmd *cobra.Command, run func() error) error {
	if verbosity >= levelDefault {
		return run()
	}
	out, log := cmd.OutOrStdout(), logOut
	w := newDoctorQuietWriter(out)
	cmd.SetOut(w)
	logOut = w
	err := run()
	cmd.SetOut(out)
	logOut = log
	if flushErr := w.flush(); err == nil {
		err = flushErr
	}
	return err
}
