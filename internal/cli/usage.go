// Parts of this file are adapted from github.com/spf13/cobra v1.10.2
// (Apache License 2.0, Copyright 2013-2023 The Cobra Authors) and
// github.com/spf13/pflag v1.0.9 (BSD 3-Clause, Copyright 2012 Alex Ogier
// and The Go Authors). See LICENSE-third-party at the repository root.

package cli

import (
	"fmt"
	"io"
	"reflect"
	"strings"
	"unicode"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// setUsage gives every command the usage text cobra 1.10.2 prints, with
// flag lines rendered as pflag 1.0.9 rendered them. pflag 1.1.0 adds
// [=true|false] to every bool flag, as if it took a value, and offers no
// way to turn that off. Cobra's usage template would do it too, but it
// links text/template into the binary (2.7 MB).
func setUsage(root *cobra.Command) {
	root.SetUsageFunc(func(c *cobra.Command) error {
		_, err := io.WriteString(c.OutOrStderr(), usageText(c))
		return err
	})
}

// usageText mirrors cobra 1.10.2's defaultUsageFunc line for line.
func usageText(c *cobra.Command) string {
	// Cobra merges the parents' persistent flags into c.Flags() before
	// its usage function runs, so UseLine adds [flags]. LocalFlags does
	// that merge; mergePersistentFlags itself is unexported.
	c.LocalFlags()

	var w strings.Builder
	printf := func(format string, a ...any) { _, _ = fmt.Fprintf(&w, format, a...) }
	w.WriteString("Usage:")
	if c.Runnable() {
		printf("\n  %s", c.UseLine())
	}
	if c.HasAvailableSubCommands() {
		printf("\n  %s [command]", c.CommandPath())
	}
	if len(c.Aliases) > 0 {
		w.WriteString("\n\nAliases:\n")
		printf("  %s", c.NameAndAliases())
	}
	if c.HasExample() {
		w.WriteString("\n\nExamples:\n")
		w.WriteString(c.Example)
	}
	if c.HasAvailableSubCommands() {
		listed := func(sub *cobra.Command) bool {
			return sub.IsAvailableCommand() || sub.Name() == "help"
		}
		line := func(sub *cobra.Command) {
			printf("\n  %-*s %s", sub.NamePadding(), sub.Name(), sub.Short)
		}
		cmds := c.Commands()
		if len(c.Groups()) == 0 {
			w.WriteString("\n\nAvailable Commands:")
			for _, sub := range cmds {
				if listed(sub) {
					line(sub)
				}
			}
		} else {
			for _, group := range c.Groups() {
				w.WriteString("\n\n" + group.Title)
				for _, sub := range cmds {
					if sub.GroupID == group.ID && listed(sub) {
						line(sub)
					}
				}
			}
			if !c.AllChildCommandsHaveGroup() {
				w.WriteString("\n\nAdditional Commands:")
				for _, sub := range cmds {
					if sub.GroupID == "" && listed(sub) {
						line(sub)
					}
				}
			}
		}
	}
	if c.HasAvailableLocalFlags() {
		w.WriteString("\n\nFlags:\n")
		w.WriteString(trimRightSpace(flagUsages(c.LocalFlags(), 0)))
	}
	if c.HasAvailableInheritedFlags() {
		w.WriteString("\n\nGlobal Flags:\n")
		w.WriteString(trimRightSpace(flagUsages(c.InheritedFlags(), 0)))
	}
	if c.HasHelpSubCommands() {
		w.WriteString("\n\nAdditional help topics:")
		for _, sub := range c.Commands() {
			if sub.IsAdditionalHelpTopicCommand() {
				printf("\n  %-*s %s", sub.CommandPathPadding(), sub.CommandPath(), sub.Short)
			}
		}
	}
	if c.HasAvailableSubCommands() {
		printf("\n\nUse \"%s [command] --help\" for more information about a command.", c.CommandPath())
	}
	w.WriteString("\n")
	return w.String()
}

func trimRightSpace(s string) string {
	return strings.TrimRightFunc(s, unicode.IsSpace)
}

// flagUsages is pflag 1.0.9's FlagSet.FlagUsagesWrapped: one line per
// visible flag, usage text aligned in one column and wrapped to cols
// columns (0 for no wrapping).
func flagUsages(fs *pflag.FlagSet, cols int) string {
	var lines []string
	maxlen := 0
	fs.VisitAll(func(flag *pflag.Flag) {
		if flag.Hidden {
			return
		}
		line := "      --" + flag.Name
		if flag.Shorthand != "" && flag.ShorthandDeprecated == "" {
			line = "  -" + flag.Shorthand + ", --" + flag.Name
		}

		varname, usage := unquoteUsage(flag)
		if varname != "" {
			line += " " + varname
		}
		if flag.NoOptDefVal != "" {
			switch flag.Value.Type() {
			case "string":
				line += fmt.Sprintf("[=\"%s\"]", flag.NoOptDefVal)
			case "bool", "boolfunc":
				if flag.NoOptDefVal != "true" {
					line += fmt.Sprintf("[=%s]", flag.NoOptDefVal)
				}
			case "count":
				if flag.NoOptDefVal != "+1" {
					line += fmt.Sprintf("[=%s]", flag.NoOptDefVal)
				}
			default:
				line += fmt.Sprintf("[=%s]", flag.NoOptDefVal)
			}
		}

		// A NUL marks where the padding goes once the widest flag is known.
		line += "\x00"
		maxlen = max(maxlen, len(line))

		line += usage
		if !defaultIsZeroValue(flag) {
			if flag.Value.Type() == "string" {
				line += fmt.Sprintf(" (default %q)", flag.DefValue)
			} else {
				line += fmt.Sprintf(" (default %s)", flag.DefValue)
			}
		}
		if flag.Deprecated != "" {
			line += fmt.Sprintf(" (DEPRECATED: %s)", flag.Deprecated)
		}
		lines = append(lines, line)
	})

	var b strings.Builder
	for _, line := range lines {
		sidx := strings.Index(line, "\x00")
		spacing := strings.Repeat(" ", maxlen-sidx)
		// maxlen+2: one for the NUL and one for pflag's deliberate
		// off-by-one in maxlen-sidx. The spaces around spacing are the
		// ones pflag's fmt.Fprintln put between its operands.
		b.WriteString(line[:sidx] + " " + spacing + " " + wrapUsage(maxlen+2, cols, line[sidx+1:]) + "\n")
	}
	return b.String()
}

// unquoteUsage is pflag 1.0.9's UnquoteUsage. Version 1.1.0 drops the
// type name of any flag that needs no value, which the help of
// --gitignore (on|off) shows.
func unquoteUsage(flag *pflag.Flag) (name, usage string) {
	usage = flag.Usage
	for i := 0; i < len(usage); i++ {
		if usage[i] == '`' {
			for j := i + 1; j < len(usage); j++ {
				if usage[j] == '`' {
					name = usage[i+1 : j]
					usage = usage[:i] + name + usage[j+1:]
					return name, usage
				}
			}
			break // Only one back quote; use the type name.
		}
	}

	name = flag.Value.Type()
	switch name {
	case "bool", "boolfunc":
		name = ""
	case "func":
		name = "value"
	case "float64":
		name = "float"
	case "int64":
		name = "int"
	case "uint64":
		name = "uint"
	case "stringSlice":
		name = "strings"
	case "intSlice":
		name = "ints"
	case "uintSlice":
		name = "uints"
	case "boolSlice":
		name = "bools"
	}
	return name, usage
}

// boolFlag is pflag's interface for a flag that needs no value.
type boolFlag interface {
	pflag.Value
	IsBoolFlag() bool
}

// defaultIsZeroValue is pflag 1.0.9's Flag.defaultIsZeroValue, which
// decides whether help shows "(default ...)". pflag switches on its own
// unexported value types, so this matches them by name.
func defaultIsZeroValue(f *pflag.Flag) bool {
	if _, ok := f.Value.(boolFlag); ok {
		return f.DefValue == "false" || f.DefValue == ""
	}
	switch pflagValueType(f.Value) {
	case "durationValue":
		return f.DefValue == "0" || f.DefValue == "0s"
	case "intValue", "int8Value", "int32Value", "int64Value", "uintValue", "uint8Value", "uint16Value", "uint32Value", "uint64Value", "countValue", "float32Value", "float64Value":
		return f.DefValue == "0"
	case "stringValue":
		return f.DefValue == ""
	case "ipValue", "ipMaskValue", "ipNetValue":
		return f.DefValue == "<nil>"
	case "intSliceValue", "stringSliceValue", "stringArrayValue":
		return f.DefValue == "[]"
	}
	switch f.DefValue {
	case "false", "<nil>", "", "0":
		return true
	}
	return false
}

// pflagValueType names the type behind v when pflag defines it, and
// returns "" for any other type. It looks through the blank-occurrence
// check wrapped around every list flag.
func pflagValueType(v pflag.Value) string {
	if w, ok := v.(*blankCheckedList); ok {
		v = w.Value
	}
	t := reflect.TypeOf(v)
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.PkgPath() != "github.com/spf13/pflag" {
		return ""
	}
	return t.Name()
}

// wrapUsage is pflag 1.0.9's wrap: it wraps s to width w with indent i.
// The caller indents the first line. w == 0 means no wrapping.
func wrapUsage(i, w int, s string) string {
	if w == 0 {
		return strings.ReplaceAll(s, "\n", "\n"+strings.Repeat(" ", i))
	}

	// Space between the indent and the end of the line.
	width := w - i
	var b strings.Builder

	// Not enough room to wrap sensibly: wrap as a block on the next line.
	if width < 24 {
		i = 16
		width = w - i
		b.WriteString("\n" + strings.Repeat(" ", i))
	}
	// Still not enough room: do not wrap at all.
	if width < 24 {
		return strings.ReplaceAll(s, "\n", b.String())
	}

	// Let a line run a few columns over to avoid a short orphan word on
	// the last line.
	slop := 5
	width -= slop
	indent := strings.Repeat(" ", i)

	var l string
	l, s = wrapUsageN(width, slop, s)
	b.WriteString(strings.ReplaceAll(l, "\n", "\n"+indent))
	for s != "" {
		l, s = wrapUsageN(width, slop, s)
		b.WriteString("\n" + indent + strings.ReplaceAll(l, "\n", "\n"+indent))
	}
	return b.String()
}

// wrapUsageN is pflag 1.0.9's wrapN: it splits s on whitespace into a
// first part up to i bytes, or i+slop when that takes the whole string,
// and the rest.
func wrapUsageN(i, slop int, s string) (string, string) {
	if i+slop > len(s) {
		return s, ""
	}
	w := strings.LastIndexAny(s[:i], " \t\n")
	if w <= 0 {
		return s, ""
	}
	nlPos := strings.LastIndex(s[:i], "\n")
	if nlPos > 0 && nlPos < w {
		return s[:nlPos], s[nlPos+1:]
	}
	return s[:w], s[w+1:]
}
