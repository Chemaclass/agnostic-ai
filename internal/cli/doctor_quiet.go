package cli

import "github.com/spf13/cobra"

// doctorSection prints one section of the doctor report: a blank line,
// its header, then its lines. Under --quiet the header waits for the
// first finding and passing lines are left out, so a section that passed
// prints nothing. The section printers decide what is a finding; no
// printed text is read back.
type doctorSection struct {
	cmd    *cobra.Command
	title  string
	quiet  bool
	opened bool
}

func newDoctorSection(cmd *cobra.Command, title string) *doctorSection {
	s := &doctorSection{cmd: cmd, title: title, quiet: outputFor(cmd).verbosity < levelDefault}
	if !s.quiet {
		s.open()
	}
	return s
}

// open prints the header once. A printer calls it before the first
// finding line it writes itself.
func (s *doctorSection) open() {
	if s.opened {
		return
	}
	s.opened = true
	s.cmd.Println()
	s.cmd.Println(s.title)
}

// passf prints a passing line, which --quiet leaves out.
func (s *doctorSection) passf(format string, a ...any) {
	if !s.quiet {
		s.cmd.Printf(format, a...)
	}
}

// findingf prints a finding or one of its detail lines.
func (s *doctorSection) findingf(format string, a ...any) {
	s.open()
	s.cmd.Printf(format, a...)
}
