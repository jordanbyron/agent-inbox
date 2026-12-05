package fuzzy_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/fuzzy"
)

var now = time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)

type item struct {
	text string
	use  fuzzy.Use
}

func lastSegmentDouble(p string) []fuzzy.Field {
	i := strings.LastIndex(p, "/")
	return []fuzzy.Field{{Text: p[:i+1], Weight: 1}, {Text: p[i+1:], Weight: 2}}
}

func words(text string) []fuzzy.Field {
	var out []fuzzy.Field
	for part := range strings.SplitSeq(text, "|") {
		out = append(out, fuzzy.Field{Text: part, Weight: 1})
	}
	return out
}

func ranked(query string, fields func(string) []fuzzy.Field, items ...item) []string {
	candidates := make([]fuzzy.Candidate, len(items))
	for i, it := range items {
		candidates[i] = fuzzy.Candidate{Fields: fields(it.text), Use: it.use}
	}
	var out []string
	for _, m := range fuzzy.Rank(query, candidates, now) {
		out = append(out, items[m.Index].text)
	}
	return out
}

func TestRank(t *testing.T) {
	often := fuzzy.Use{Uses: 9, Last: now.Add(-time.Hour)}
	once := fuzzy.Use{Uses: 1, Last: now.Add(-60 * 24 * time.Hour)}
	lately := fuzzy.Use{Uses: 1, Last: now.Add(-time.Hour)}
	cases := []struct {
		name   string
		query  string
		fields func(string) []fuzzy.Field
		items  []item
		want   []string
	}{
		{
			"exact beats prefix beats subsequence", "web", lastSegmentDouble,
			[]item{{text: "~/code/w-e-b"}, {text: "~/code/webapp"}, {text: "~/code/web"}},
			[]string{"~/code/web", "~/code/webapp", "~/code/w-e-b"},
		},
		{
			"the last segment counts most", "bil", lastSegmentDouble,
			[]item{{text: "~/bills/app"}, {text: "~/code/billing"}},
			[]string{"~/code/billing", "~/bills/app"},
		},
		{
			"a word may match any field, in any order", "hi op", words,
			[]item{{text: "claude|opus 5.5|high effort"}, {text: "claude|haiku|low effort"}, {text: "codex|gpt-6-luna|high effort"}},
			[]string{"claude|opus 5.5|high effort"},
		},
		{
			"the words in the other order find the same", "op hi", words,
			[]item{{text: "claude|haiku|low effort"}, {text: "claude|opus 5.5|high effort"}},
			[]string{"claude|opus 5.5|high effort"},
		},
		{
			"every word must match", "cod zz", words,
			[]item{{text: "codex|default|default"}},
			nil,
		},
		{
			"a pick used before beats one never used that matches as well", "app", lastSegmentDouble,
			[]item{{text: "~/a/app"}, {text: "~/b/app", use: once}},
			[]string{"~/b/app", "~/a/app"},
		},
		{
			"a clearly better match beats a pick used often", "billing", lastSegmentDouble,
			[]item{{text: "~/code/bill-reporting", use: often}, {text: "~/code/billing"}},
			[]string{"~/code/billing", "~/code/bill-reporting"},
		},
		{
			"more uses rank higher", "app", lastSegmentDouble,
			[]item{{text: "~/a/app", use: fuzzy.Use{Uses: 1, Last: now.Add(-time.Hour)}}, {text: "~/b/app", use: often}},
			[]string{"~/b/app", "~/a/app"},
		},
		{
			"a recent use ranks higher than an old one", "app", lastSegmentDouble,
			[]item{{text: "~/a/app", use: once}, {text: "~/b/app", use: lately}},
			[]string{"~/b/app", "~/a/app"},
		},
		{
			"an empty query keeps everything, past picks first, then in order", "", lastSegmentDouble,
			[]item{{text: "~/x"}, {text: "~/y", use: once}, {text: "~/z", use: often}, {text: "~/w"}},
			[]string{"~/z", "~/y", "~/x", "~/w"},
		},
		{
			"case is ignored", "BIL", lastSegmentDouble,
			[]item{{text: "~/code/Billing"}},
			[]string{"~/code/Billing"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, ranked(tc.query, tc.fields, tc.items...))
		})
	}
}

func TestRankSaysWhichLettersMatched(t *testing.T) {
	got := fuzzy.Rank("bl hi", []fuzzy.Candidate{{Fields: words("billing|high effort")}}, now)
	require.Len(t, got, 1)
	require.Equal(t, [][]int{{0, 2}, {0, 1}}, got[0].Hits)
}
