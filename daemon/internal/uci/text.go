// Package uci reads and writes the text form of OpenWrt settings, the one that
// "uci export" prints and "uci import" takes.
package uci

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Section is one "config" block.
type Section struct {
	Type, Name string // Name is empty for most
	Options    []Option
}

// Option is one line. A UCI list is several with the same name.
type Option struct {
	Name, Value string
	List        bool
}

func (s Section) find(name string) int {
	return slices.IndexFunc(s.Options, func(o Option) bool { return o.Name == name })
}

// Has reports whether an option is there, even an empty one.
func (s Section) Has(name string) bool { return s.find(name) >= 0 }

// Get returns the first value of an option, or nothing.
func (s Section) Get(name string) string {
	if i := s.find(name); i >= 0 {
		return s.Options[i].Value
	}
	return ""
}

// With returns a copy with one option set.
func (s Section) With(name, value string) Section {
	s.Options = slices.Clone(s.Options)
	if i := s.find(name); i >= 0 {
		s.Options[i] = Option{Name: name, Value: value}
	} else {
		s.Options = append(s.Options, Option{Name: name, Value: value})
	}
	return s
}

// Without returns a copy that lacks one option.
func (s Section) Without(name string) Section {
	s.Options = slices.DeleteFunc(slices.Clone(s.Options), func(o Option) bool { return o.Name == name })
	return s
}

// Words returns every value of an option. OpenWrt takes a list and an option
// with spaces in it to mean the same.
func (s Section) Words(name string) []string {
	var out []string
	for _, o := range s.Options {
		if o.Name == name {
			out = append(out, strings.Fields(o.Value)...)
		}
	}
	return out
}

// Bool takes the words OpenWrt's own scripts take. ok is false for anything else.
func Bool(v string) (on, ok bool) {
	switch v {
	case "1", "on", "true", "yes", "enabled":
		return true, true
	case "0", "off", "false", "no", "disabled":
		return false, true
	}
	return false, false
}

func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// Format is the text that "uci import" takes.
func Format(all []Section) string {
	var b strings.Builder
	for _, s := range all {
		b.WriteString("\nconfig " + quote(s.Type))
		if s.Name != "" {
			b.WriteString(" " + quote(s.Name))
		}
		b.WriteString("\n")
		for _, o := range s.Options {
			kind := "option"
			if o.List {
				kind = "list"
			}
			fmt.Fprintf(&b, "\t%s %s %s\n", kind, quote(o.Name), quote(o.Value))
		}
	}
	return b.String()
}

// Parse reads what "uci export" prints.
func Parse(text string) ([]Section, error) {
	lines, err := words(text)
	if err != nil {
		return nil, err
	}
	out := []Section{}
	for _, w := range lines {
		switch {
		case w[0] == "package" && len(w) == 2:
		case w[0] == "config" && (len(w) == 2 || len(w) == 3):
			s := Section{Type: w[1]}
			if len(w) == 3 {
				s.Name = w[2]
			}
			out = append(out, s)
		case (w[0] == "option" || w[0] == "list") && len(w) == 3 && len(out) > 0:
			s := &out[len(out)-1]
			s.Options = append(s.Options, Option{Name: w[1], Value: w[2], List: w[0] == "list"})
		default:
			return nil, fmt.Errorf("cannot read the line %q", strings.Join(w, " "))
		}
	}
	return out, nil
}

// words splits text into lines of words. uci quotes values as 'a'\”b', and a
// quoted value may hold a line break.
func words(text string) ([][]string, error) {
	var lines [][]string
	var line []string
	var word strings.Builder
	in, quoted := false, false
	endWord := func() {
		if in {
			line = append(line, word.String())
			word.Reset()
			in = false
		}
	}
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch {
		case quoted && c == '\'':
			quoted = false
		case quoted:
			word.WriteByte(c)
		case c == '\'':
			in, quoted = true, true
		case c == '\\' && i+1 < len(text):
			i++
			in = true
			word.WriteByte(text[i])
		case c == ' ' || c == '\t':
			endWord()
		case c == '\n':
			endWord()
			if line != nil {
				lines, line = append(lines, line), nil
			}
		default:
			in = true
			word.WriteByte(c)
		}
	}
	if quoted {
		return nil, errors.New("a quote is not closed")
	}
	endWord()
	if line != nil {
		lines = append(lines, line)
	}
	return lines, nil
}
