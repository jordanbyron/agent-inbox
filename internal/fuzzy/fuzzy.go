// Package fuzzy ranks a few hundred candidates against a typed query by how
// well they match and how often and lately each was picked.
package fuzzy

import (
	"math"
	"sort"
	"strings"
	"time"
	"unicode"
)

// Use is how a candidate was picked before: how many times, and last when.
type Use struct {
	Uses int
	Last time.Time
}

// Field is one part of a candidate the query can match, such as a path's
// last segment. Weight scales how much a match in it counts.
type Field struct {
	Text   string
	Weight int
}

// Candidate is something to rank: the fields a query matches against, and
// how it was used.
type Candidate struct {
	Fields []Field
	Use    Use
}

// Match is a ranked candidate: its index in the list given, its score, and
// for each field the rune positions the query matched, to highlight.
type Match struct {
	Index int
	Score float64
	Hits  [][]int
}

// The quality of a word's match in a field, before its weight.
const (
	exact       = 100
	prefix      = 80
	wordStart   = 70
	substring   = 55
	subsequence = 35
	// maxBoost caps what use adds, so a clearly better match still wins
	// over a candidate picked often.
	maxBoost = 30
	halfLife = 7 * 24 * time.Hour
)

// Rank orders the candidates that match every word of query, best first.
// Each word may match any field, in any order. An empty query keeps every
// candidate, the most used and latest first, then in the order given.
func Rank(query string, candidates []Candidate, now time.Time) []Match {
	words := strings.Fields(strings.ToLower(query))
	var out []Match
	for i, c := range candidates {
		m := Match{Index: i, Hits: make([][]int, len(c.Fields))}
		matched := true
		for _, w := range words {
			score, field, hits := best(w, c.Fields)
			if score == 0 {
				matched = false
				break
			}
			m.Score += score
			m.Hits[field] = append(m.Hits[field], hits...)
		}
		if matched {
			m.Score += boost(c.Use, now)
			out = append(out, m)
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Score > out[b].Score })
	return out
}

func boost(u Use, now time.Time) float64 {
	if u.Uses == 0 && u.Last.IsZero() {
		return 0
	}
	often := math.Log2(1 + float64(max(u.Uses, 1)))
	lately := 1.0
	if !u.Last.IsZero() {
		lately = math.Pow(0.5, now.Sub(u.Last).Hours()/halfLife.Hours())
	}
	return math.Min(maxBoost, 10+5*often+15*lately)
}

func best(word string, fields []Field) (float64, int, []int) {
	top, at := 0.0, 0
	var hits []int
	for i, f := range fields {
		quality, positions := match(word, strings.ToLower(f.Text))
		if score := quality * float64(max(f.Weight, 1)); score > top {
			top, at, hits = score, i, positions
		}
	}
	return top, at, hits
}

func match(word, text string) (float64, []int) {
	runes, want := []rune(text), []rune(word)
	if len(want) == 0 || len(want) > len(runes) {
		return 0, nil
	}
	span := func(from int) []int {
		out := make([]int, len(want))
		for i := range out {
			out[i] = from + i
		}
		return out
	}
	switch {
	case text == word:
		return exact, span(0)
	case strings.HasPrefix(text, word):
		return prefix, span(0)
	}
	if before, _, found := strings.Cut(text, word); found {
		at := len([]rune(before))
		if !unicode.IsLetter(runes[at-1]) && !unicode.IsDigit(runes[at-1]) {
			return wordStart, span(at)
		}
		return substring - math.Min(float64(at), 10), span(at)
	}
	var hits []int
	gaps, last := 0, -1
	for i, r := range runes {
		if len(hits) < len(want) && r == want[len(hits)] {
			if last >= 0 {
				gaps += i - last - 1
			}
			hits, last = append(hits, i), i
		}
	}
	if len(hits) < len(want) {
		return 0, nil
	}
	return math.Max(subsequence-float64(gaps), 5), hits
}
