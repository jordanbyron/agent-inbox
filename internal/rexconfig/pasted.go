package rexconfig

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"regexp"
	"strings"
)

// pasteStart began every snippet `agent-inbox lua` printed before
// agent-inbox installed its actions itself.
const pasteStart = "-- agent-inbox's actions for Rex. Paste this into init.lua"

const pastedBin = "local agent_inbox = "

// pastes are the action parts of each of those snippets, from pasteStart
// to the end of the last action: how many lines, and the SHA-256 of them
// joined by "\n" with the binary's path cut off its line. A paste that
// matches one is agent-inbox's own text, safe to replace.
var pastes = []struct {
	lines int
	sum   string
}{
	{107, "ea35e84b3b809f9efc36143a8eacdad2cf584d1f8b0eea007a1387fbb042e095"}, // 2694f35
	{124, "8420c18f159cf34c086f42ba085f45b77283590748ecef82ae618082de1d3ad9"}, // 8aad6dd
	{184, "33c1e5cb7b701350e77fc3bc14cf4bfabf044aea9ce836d9b550432be048c980"}, // fcb65c7
	{207, "7d954fe260f877392265c4f66bbeec19a2cc38408736edc788ad86d9e68c23e3"}, // 9e5311e
	{208, "2c732a70059d76a66b81f2bfd684d39856a4d1eb262de9b273f866e43eb26764"}, // 4d36767
	{224, "fd4d663db79f0b2eb0e26d2eb23ce27875d875f5dc00112f606f6b5e77d56042"}, // 185e3b9
	{225, "730375e5f8a421d3c7327f1a7dd1cffdd3394fada85bad7f0be68347a940cbc7"}, // e99edeb
	{225, "305a17c25a7e84e30c9d258efc3f63ae3086e208eb861322b5849c1c1c3ed0d2"}, // ab36949
	{249, "1f7106f30db6990af68448e5f0041f7ff2ecaecb128f129f828914fae014c641"}, // 268dd0d
}

// pastedKeys holds every line that followed the actions in those snippets,
// with its comment markers and indentation taken off, since they were there
// for the user to uncomment.
//
//go:embed pasted_keys.txt
var pastedKeys string

var keyLines = func() map[string]bool {
	set := map[string]bool{}
	for line := range strings.Lines(pastedKeys) {
		set[strings.TrimSpace(line)] = true
	}
	return set
}()

var (
	bindsAction = regexp.MustCompile(`^rex\.bind\("[^"]*", "agent_inbox_\w+"(, \{[^{}]*\})?\)$`)
	keysComment = regexp.MustCompile(`^(The keys are yours to choose\.|Or a key each:)`)
	bindsLeft   = regexp.MustCompile(`^\s*rex\.bind\("left"`)
)

// uncommented is line as the user would have it after uncommenting it.
func uncommented(line string) string {
	line = strings.TrimSpace(line)
	for strings.HasPrefix(line, "--") {
		line = strings.TrimSpace(line[2:])
	}
	return line
}

// lookForPaste finds a pasted snippet, and the keys under it that are still
// the snippet's own lines, commented or not.
func (s *survey) lookForPaste() error {
	start := -1
	for i, line := range s.lines {
		if strings.HasPrefix(line, pasteStart) {
			start = i
			break
		}
	}
	if start < 0 {
		return nil
	}
	end := s.pastedActionsEnd(start)
	if end < 0 {
		s.state = Damaged
		return handsOff("the agent-inbox snippet pasted at line %d has been edited, or is from a version this "+
			"agent-inbox doesn't know, so it won't replace it. Delete it, from that line to the end of its last "+
			"rex.action, then run `agent-inbox lua install`", start+1)
	}
	keysEnd := end
	for keysEnd < len(s.lines) {
		line := uncommented(s.lines[keysEnd])
		if line != "" && !keyLines[line] && !bindsAction.MatchString(line) {
			break
		}
		keysEnd++
	}
	for keysEnd > end && strings.TrimSpace(s.lines[keysEnd-1]) == "" {
		keysEnd--
	}
	s.state, s.from, s.to = Pasted, start, keysEnd

	// The keys bound to actions by name stay; the left arrow's function,
	// which used the snippet's locals, becomes the module's.
	left := end
	for left < keysEnd {
		line := uncommented(s.lines[left])
		if line != "" && !bindsAction.MatchString(line) && !keysComment.MatchString(line) {
			break
		}
		left++
	}
	for _, line := range s.lines[left:keysEnd] {
		s.leftArrow = s.leftArrow || bindsLeft.MatchString(line)
	}
	s.keys = s.lines[end:left]
	for len(s.keys) > 0 && strings.TrimSpace(s.keys[0]) == "" {
		s.keys = s.keys[1:]
	}
	for len(s.keys) > 0 && strings.TrimSpace(s.keys[len(s.keys)-1]) == "" {
		s.keys = s.keys[:len(s.keys)-1]
	}
	return nil
}

// pastedActionsEnd is the line after the actions of the snippet pasted at
// start, or -1 if they match no snippet agent-inbox printed.
func (s *survey) pastedActionsEnd(start int) int {
	for _, paste := range pastes {
		end := start + paste.lines
		if end > len(s.lines) {
			continue
		}
		hash := sha256.New()
		for i, line := range s.lines[start:end] {
			line = content(line)
			if strings.HasPrefix(line, pastedBin) {
				line = pastedBin
			}
			if i > 0 {
				hash.Write([]byte("\n"))
			}
			hash.Write([]byte(line))
		}
		if hex.EncodeToString(hash.Sum(nil)) == paste.sum {
			return end
		}
	}
	return -1
}
