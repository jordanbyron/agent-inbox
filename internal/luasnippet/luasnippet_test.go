package luasnippet_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/golden"
	"github.com/jordanbyron/agent-inbox/internal/luasnippet"
)

const bin = "/Users/me/go/bin/agent-inbox"

func TestModule(t *testing.T) {
	golden.Require(t, "module", luasnippet.Module(bin))
}

func TestInline(t *testing.T) {
	golden.Require(t, "inline", luasnippet.Inline(bin))
}

func TestBlock(t *testing.T) {
	lines := strings.Split(strings.TrimSuffix(luasnippet.Block, "\n"), "\n")
	require.Equal(t, luasnippet.Open, lines[0])
	require.Equal(t, luasnippet.Close, lines[len(lines)-1])
	require.Contains(t, luasnippet.Block, `require, "agent_inbox"`)
}

func TestKeys(t *testing.T) {
	t.Run("a free menu key is bound", func(t *testing.T) {
		require.Contains(t, luasnippet.Keys(true), "\nrex.bind(\"cmd+i\", \"agent_inbox_menu\")\n")
	})
	t.Run("a taken one is left as a suggestion", func(t *testing.T) {
		require.Contains(t, luasnippet.Keys(false), "\n-- rex.bind(\"cmd+i\", \"agent_inbox_menu\")\n")
	})
	t.Run("the left arrow is bound only on request", func(t *testing.T) {
		require.Contains(t, luasnippet.LeftArrow(false), "\n-- rex.bind(\"left\", agent_inbox.left_arrow)\n")
		require.Contains(t, luasnippet.LeftArrow(true), "\nrex.bind(\"left\", agent_inbox.left_arrow)\n")
	})
}

func TestModuleBin(t *testing.T) {
	cases := []struct {
		name, module, bin string
		ok                bool
	}{
		{"a module names its binary", luasnippet.Module(bin), bin, true},
		{"one with a path that needed escapes", luasnippet.Module("/Users/o\"brien/my\tbin\\x"), "/Users/o\"brien/my\tbin\\x", true},
		{"one saved with CRLF", strings.ReplaceAll(luasnippet.Module(bin), "\n", "\r\n"), bin, true},
		{"a file that is not a module", "rex.bind(\"cmd+i\", \"x\")\n", "", false},
		{"a path cut short", "local agent_inbox = \"/usr/bin\n", "", false},
		{"no file", "", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := luasnippet.ModuleBin(c.module)
			require.Equal(t, c.ok, ok)
			require.Equal(t, c.bin, got)
		})
	}
}

func TestQuote(t *testing.T) {
	cases := []struct{ in, want string }{
		{"/usr/local/bin/agent-inbox", `"/usr/local/bin/agent-inbox"`},
		{`/Users/o"brien/bin/agent-inbox`, `"/Users/o\"brien/bin/agent-inbox"`},
		{`C:\bin`, `"C:\\bin"`},
		{"/tmp/new\nline", `"/tmp/new\010line"`},
		{"/Users/zoë/bin", `"/Users/zoë/bin"`},
	}
	for _, c := range cases {
		t.Run(c.in, func(t *testing.T) {
			require.Equal(t, c.want, luasnippet.Quote(c.in))
			back, ok := luasnippet.Unquote(c.want)
			require.True(t, ok)
			require.Equal(t, c.in, back)
		})
	}
}

func TestUnquoteRefuses(t *testing.T) {
	for _, in := range []string{``, `"`, `no quotes`, `"a"b"`, `"a\"`, `"\9"`, `"\999"`, `"\x41"`} {
		t.Run(in, func(t *testing.T) {
			_, ok := luasnippet.Unquote(in)
			require.False(t, ok)
		})
	}
}
