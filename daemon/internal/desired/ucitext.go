package desired

import (
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
)

// This file is the text form that "uci export" prints and "uci import" takes.

type section struct {
	typ, name string // name is empty for most
	options   []option
}

// option is one line. A UCI list is several with the same name.
type option struct {
	name, value string
	list        bool
}

func (s section) find(name string) int {
	return slices.IndexFunc(s.options, func(o option) bool { return o.name == name })
}

func (s section) has(name string) bool { return s.find(name) >= 0 }

func (s section) get(name string) string {
	if i := s.find(name); i >= 0 {
		return s.options[i].value
	}
	return ""
}

// with returns a copy with one option set.
func (s section) with(name, value string) section {
	s.options = slices.Clone(s.options)
	if i := s.find(name); i >= 0 {
		s.options[i] = option{name: name, value: value}
	} else {
		s.options = append(s.options, option{name: name, value: value})
	}
	return s
}

// about reports whether a section belongs to a switch. The MAC may have been
// typed in another style.
func (s section) about(mac string) bool {
	key := map[string]string{"switch": "mac", "port": "switch", "mirror": "switch"}[s.typ]
	if key == "" {
		return false
	}
	m, err := net.ParseMAC(strings.TrimSpace(s.get(key)))
	return err == nil && m.String() == mac
}

func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func format(all []section) string {
	var b strings.Builder
	for _, s := range all {
		b.WriteString("\nconfig " + quote(s.typ))
		if s.name != "" {
			b.WriteString(" " + quote(s.name))
		}
		b.WriteString("\n")
		for _, o := range s.options {
			kind := "option"
			if o.list {
				kind = "list"
			}
			fmt.Fprintf(&b, "\t%s %s %s\n", kind, quote(o.name), quote(o.value))
		}
	}
	return b.String()
}

func parseExport(text string) ([]section, error) {
	lines, err := words(text)
	if err != nil {
		return nil, err
	}
	out := []section{}
	for _, w := range lines {
		switch {
		case w[0] == "package" && len(w) == 2:
		case w[0] == "config" && (len(w) == 2 || len(w) == 3):
			s := section{typ: w[1]}
			if len(w) == 3 {
				s.name = w[2]
			}
			out = append(out, s)
		case (w[0] == "option" || w[0] == "list") && len(w) == 3 && len(out) > 0:
			s := &out[len(out)-1]
			s.options = append(s.options, option{name: w[1], value: w[2], list: w[0] == "list"})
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
