package rexconfig

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/jordanbyron/agent-inbox/internal/luasnippet"
)

// State is how init.lua stands with agent-inbox's actions.
type State int

// The states of an init.lua.
const (
	// Absent is an init.lua, or none, with nothing of agent-inbox's.
	Absent State = iota
	// Pasted has the snippet `agent-inbox lua` used to print, untouched
	// since it was pasted in.
	Pasted
	// Installed has agent-inbox's block.
	Installed
	// ByHand has agent-inbox's actions as the user wrote or pasted them,
	// which is their choice, so agent-inbox leaves the file alone.
	ByHand
	// Damaged has something of agent-inbox's that it can't prove is its
	// own to replace: half a block, an edited paste, the actions twice.
	// It leaves the file alone until the user has put it right.
	Damaged
)

func (s State) String() string {
	return [...]string{"absent", "pasted", "installed", "by hand", "damaged"}[s]
}

// A HandsOffError says why agent-inbox won't edit an init.lua, and what the
// user can do to it so that it will.
type HandsOffError struct {
	Reason string
}

func (e *HandsOffError) Error() string {
	return e.Reason
}

func handsOff(format string, args ...any) *HandsOffError {
	return &HandsOffError{Reason: fmt.Sprintf(format, args...)}
}

// survey is where agent-inbox's part of an init.lua is.
type survey struct {
	state State
	// lines are the file's, each with its line ending.
	lines []string
	// from and to bound the lines agent-inbox owns: its block, or a pasted
	// snippet with its keys.
	from, to int
	// keys are a pasted snippet's key lines, kept as they are.
	keys []string
	// leftArrow is whether a pasted snippet's left arrow was bound.
	leftArrow bool
}

var (
	defines  = regexp.MustCompile(`name\s*=\s*["']agent_inbox_\w+["']`)
	requires = regexp.MustCompile(`require\s*\(?\s*["']` + luasnippet.ModuleName + `["']`)
)

// look finds agent-inbox's part of an init.lua. It returns a HandsOffError
// for a file whose agent-inbox lines it can't tell from the user's own.
func look(text string) (survey, error) {
	s := survey{lines: strings.SplitAfter(text, "\n")}
	if last := len(s.lines) - 1; s.lines[last] == "" {
		s.lines = s.lines[:last]
	}
	var opens, closes []int
	for i, line := range s.lines {
		switch trimmed := strings.TrimSpace(line); {
		case strings.HasPrefix(trimmed, luasnippet.OpenPrefix):
			opens = append(opens, i)
		case strings.HasPrefix(trimmed, luasnippet.ClosePrefix):
			closes = append(closes, i)
		}
	}
	switch {
	case len(opens) == 1 && len(closes) == 1 && opens[0] < closes[0]:
		s.state, s.from, s.to = Installed, opens[0], closes[0]+1
	case len(opens)+len(closes) > 0:
		s.state = Damaged
		return s, handsOff("its agent-inbox block is damaged: it opens on %s and closes on %s. "+
			"Put back the missing marker, or delete what is left of the block, then run `agent-inbox lua install`",
			lineNumbers(opens), lineNumbers(closes))
	default:
		if err := s.lookForPaste(); err != nil {
			return s, err
		}
	}
	if i := s.definedOutside(); i >= 0 {
		if s.from < s.to {
			s.state = Damaged
			return s, handsOff("line %d defines agent-inbox's actions a second time, outside lines %d to %d that "+
				"agent-inbox would replace. Delete the copy you don't want, then run `agent-inbox lua install`",
				i+1, s.from+1, s.to)
		}
		s.state = ByHand
		return s, handsOff("line %d defines agent-inbox's actions by hand. To have agent-inbox keep them "+
			"current instead, delete them and run `agent-inbox lua install`", i+1)
	}
	return s, nil
}

// definedOutside is the first line outside agent-inbox's own that defines
// one of its actions or loads its module, or -1.
func (s *survey) definedOutside() int {
	for i, line := range s.lines {
		if i >= s.from && i < s.to || strings.HasPrefix(strings.TrimSpace(line), "--") {
			continue
		}
		if defines.MatchString(line) || requires.MatchString(line) {
			return i
		}
	}
	return -1
}

func lineNumbers(indexes []int) string {
	if len(indexes) == 0 {
		return "no line"
	}
	numbers := make([]string, len(indexes))
	for i, index := range indexes {
		numbers[i] = fmt.Sprint(index + 1)
	}
	if len(numbers) == 1 {
		return "line " + numbers[0]
	}
	return "lines " + strings.Join(numbers, ", ")
}

// eol is the line ending text uses.
func eol(text string) string {
	if strings.Contains(text, "\r\n") {
		return "\r\n"
	}
	return "\n"
}

func content(line string) string {
	return strings.TrimRight(line, "\r\n")
}

// installed is the init.lua with agent-inbox's block in it: in place of the
// one there or of a pasted snippet, else ahead of the first line that uses
// it, else at the end.
func (s *survey) installed() string {
	text := strings.Join(s.lines, "")
	nl := eol(text)
	local := func(lua string) string { return strings.ReplaceAll(lua, "\n", nl) }
	var b strings.Builder
	write := func(lines []string) { b.WriteString(strings.Join(lines, "")) }
	switch s.state {
	case Installed:
		write(s.lines[:s.from])
		b.WriteString(local(luasnippet.Block))
		write(s.lines[s.to:])
	case Pasted:
		write(s.lines[:s.from])
		b.WriteString(local(luasnippet.Block) + nl)
		if len(s.keys) > 0 {
			write(s.keys)
			b.WriteString(nl)
		}
		b.WriteString(local(luasnippet.LeftArrow(s.leftArrow)))
		write(s.lines[s.to:])
	default:
		at := s.firstUse()
		write(s.lines[:at])
		if at > 0 {
			if !strings.HasSuffix(s.lines[at-1], "\n") {
				b.WriteString(nl)
			}
			if at == len(s.lines) && strings.TrimSpace(s.lines[at-1]) != "" {
				b.WriteString(nl)
			}
		}
		b.WriteString(local(luasnippet.Block))
		if at == len(s.lines) {
			menuKeyFree := !strings.Contains(text, `"`+luasnippet.MenuKey+`"`)
			b.WriteString(nl + local(luasnippet.Keys(menuKeyFree)))
		} else {
			b.WriteString(nl)
		}
		write(s.lines[at:])
	}
	return b.String()
}

// firstUse is the first line that names an agent-inbox action or its
// module's table, as keys left behind by an uninstall do. With none it is
// the end of the file.
func (s *survey) firstUse() int {
	for i, line := range s.lines {
		if strings.Contains(line, "agent_inbox") {
			for i > 0 && strings.HasPrefix(strings.TrimSpace(s.lines[i-1]), "--") {
				i--
			}
			return i
		}
	}
	return len(s.lines)
}

var boundLeftArrow = regexp.MustCompile(`^(\s*)(rex\.bind\(\s*"left"\s*,\s*agent_inbox\.left_arrow\s*\)\s*)$`)

// uninstalled is the init.lua without agent-inbox's block. A left arrow
// bound to the module's function is commented out, since it would stop the
// file loading; keys bound to an action by name are harmless and stay.
func (s *survey) uninstalled() string {
	var b strings.Builder
	rest := s.lines[s.to:]
	blankBefore := s.from == 0 || strings.TrimSpace(s.lines[s.from-1]) == ""
	if blankBefore && len(rest) > 0 && strings.TrimSpace(rest[0]) == "" {
		rest = rest[1:]
	}
	for _, line := range append(s.lines[:s.from:s.from], rest...) {
		b.WriteString(boundLeftArrow.ReplaceAllString(line, "$1-- $2"))
	}
	return b.String()
}
