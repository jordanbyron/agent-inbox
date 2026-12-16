// Package luasnippet writes the Lua that gives Rex its agent-inbox actions:
// the module agent-inbox installs beside init.lua, the block in init.lua
// that loads it, and the same actions as one snippet to paste by hand.
package luasnippet

import (
	_ "embed"
	"fmt"
	"strconv"
	"strings"
)

//go:embed snippet.lua
var snippet string

// ModuleName is what init.lua requires, and ModuleFile the file beside
// init.lua that Rex finds under that name.
const (
	ModuleName = "agent_inbox"
	ModuleFile = ModuleName + ".lua"
)

const binLine = "local agent_inbox = "

const moduleHeader = `-- agent-inbox wrote this file, and rewrites it when it upgrades, so an edit
-- here will not last. Bind keys in init.lua instead. To take it out, run
-- "agent-inbox lua uninstall".

`

// Module is the file init.lua requires, whose actions run the agent-inbox
// binary at bin.
func Module(bin string) string {
	return moduleHeader + body(bin)
}

// ModuleBin is the binary a Module was written for.
func ModuleBin(module string) (string, bool) {
	for line := range strings.Lines(module) {
		if quoted, ok := strings.CutPrefix(strings.TrimRight(line, "\r\n"), binLine); ok {
			return unquote(quoted)
		}
	}
	return "", false
}

// Open and Close are the first and last lines of Block. A line that starts
// with OpenPrefix or ClosePrefix is one of them, whatever follows it.
const (
	OpenPrefix  = "-- >>> agent-inbox"
	ClosePrefix = "-- <<< agent-inbox"
	Open        = OpenPrefix + " >>>"
	Close       = ClosePrefix + " <<<"
)

// Block is the part of init.lua that agent-inbox owns. It loads the module
// under pcall so that an init.lua shared with a machine that has no
// agent-inbox still loads, and the menu's key says what went wrong.
const Block = Open + `
-- agent-inbox owns the lines down to its closing marker and rewrites them when
-- it upgrades. Its actions are in ` + ModuleFile + `, beside this file. Bind keys
-- to them below the block. "agent-inbox lua uninstall" takes the block out.
local agent_inbox_loaded, agent_inbox = pcall(require, "` + ModuleName + `")
if not agent_inbox_loaded then
  local why = "agent-inbox: " .. tostring(agent_inbox)
  rex.action{ name = "agent_inbox_menu", title = "Agent Inbox", run = function() error(why, 0) end }
  rex.action{ name = "agent_inbox_close", title = "Agent Inbox: Hide Agent or Close Pane", run = function() rex.client.queue("client.close") end }
  agent_inbox = { left_arrow = function() return false end }
end
` + Close + "\n"

// MenuKey is the key a new install binds to the command list.
const MenuKey = "cmd+i"

// LeftArrow binds the left arrow to the inbox, live or commented out.
func LeftArrow(live bool) string {
	return `-- The left arrow opens the inbox where Claude Code or Codex would take it to
-- their own agents view, and stays a cursor key everywhere else:
` + comment(!live) + `rex.bind("left", agent_inbox.left_arrow)
`
}

// Keys are the bindings a new install starts with, which are the user's
// from then on. bindMenu leaves the command list's key live.
func Keys(bindMenu bool) string {
	return `-- agent-inbox's keys are yours to change. One key for the command list:
` + comment(!bindMenu) + `rex.bind("` + MenuKey + `", "agent_inbox_menu")
-- Or a key each:
-- rex.bind("cmd+shift+i", "agent_inbox_modal")
-- rex.bind("cmd+shift+n", "agent_inbox_new")
-- Hide a focused agent in the background on Cmd+W instead of killing it:
-- rex.bind("cmd+w", "agent_inbox_close")

` + LeftArrow(false)
}

func comment(out bool) string {
	if out {
		return "-- "
	}
	return ""
}

const inlineHeader = `-- agent-inbox's actions for Rex, for an init.lua you keep by hand: paste
-- this in, choose keys at the bottom, then run "rex config reload".
-- "agent-inbox lua install" does all of that, and keeps it current.

local agent_inbox = (function()
`

// Inline is the module and its keys as one snippet to paste into init.lua.
func Inline(bin string) string {
	return inlineHeader + body(bin) + "end)()\n\n" + Keys(false)
}

func body(bin string) string {
	return strings.Replace(snippet, "AGENT_INBOX", quote(bin), 1)
}

// quote writes s as a Lua 5.1 string, which has decimal escapes and no \x
// or \u, so Go's own quoting won't do.
func quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := range len(s) {
		switch c := s[i]; {
		case c == '"' || c == '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c < 0x20 || c == 0x7f:
			fmt.Fprintf(&b, "\\%03d", c)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// unquote reads back what quote wrote.
func unquote(quoted string) (string, bool) {
	if len(quoted) < 2 || quoted[0] != '"' || quoted[len(quoted)-1] != '"' {
		return "", false
	}
	inner := quoted[1 : len(quoted)-1]
	var b strings.Builder
	for i := 0; i < len(inner); i++ {
		c := inner[i]
		if c == '"' {
			return "", false
		}
		if c != '\\' {
			b.WriteByte(c)
			continue
		}
		rest := inner[i+1:]
		switch {
		case strings.HasPrefix(rest, `"`), strings.HasPrefix(rest, `\`):
			b.WriteByte(rest[0])
			i++
		case len(rest) >= 3:
			code, err := strconv.ParseUint(rest[:3], 10, 8)
			if err != nil {
				return "", false
			}
			b.WriteByte(byte(code))
			i += 3
		default:
			return "", false
		}
	}
	return b.String(), true
}
