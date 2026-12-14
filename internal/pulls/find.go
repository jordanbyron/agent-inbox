package pulls

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/jordanbyron/agent-inbox/internal/state"
)

var (
	pullURL  = regexp.MustCompile(`https://github\.com/([A-Za-z0-9-]+)/([A-Za-z0-9_.-]+)/pull/(\d+)\b`)
	linkURL  = regexp.MustCompile(`^https://github\.com/([A-Za-z0-9-]+)/([A-Za-z0-9_.-]+)/pull/(\d+)(?:[/?#]\S*)?$`)
	linkRef  = regexp.MustCompile(`^([A-Za-z0-9-]+)/([A-Za-z0-9_.-]+)#(\d+)$`)
	linkBare = regexp.MustCompile(`^#?(\d+)$`)
)

// FindByBranch returns the pull requests of the given branches in the
// repository checked out at dir, newest first within each branch, asking gh
// once for all of them.
func FindByBranch(ctx context.Context, gh Runner, dir string, branches []string) ([]state.PullRequest, error) {
	if len(branches) == 0 {
		return nil, nil
	}
	// gh fills {owner} and {repo} from the repository at dir.
	args := []string{"api", "graphql", "-F", "owner={owner}", "-F", "name={repo}"}
	for i, b := range branches {
		args = append(args, "-f", fmt.Sprintf("b%d=%s", i, b))
	}
	args = append(args, "-f", "query="+branchQuery(len(branches)))

	viewer, fields, err := runQuery(ctx, gh, dir, args)
	if err != nil {
		return nil, fmt.Errorf("finding pull requests for branches in %s: %w", dir, err)
	}
	var found []state.PullRequest
	seen := map[string]bool{}
	for i := range branches {
		var conn struct {
			Nodes []prNode `json:"nodes"`
		}
		if raw, ok := fields[fmt.Sprintf("b%d", i)]; ok {
			if err := json.Unmarshal(raw, &conn); err != nil {
				return nil, fmt.Errorf("reading pull requests for %s: %w", branches[i], err)
			}
		}
		for _, n := range conn.Nodes {
			if !seen[n.URL] {
				seen[n.URL] = true
				pr := n.pullRequest(viewer)
				pr.Source = state.SourceBranch
				found = append(found, pr)
			}
		}
	}
	return found, nil
}

// FindInText returns the GitHub pull request links in text, such as a
// plain or VT terminal capture, in the order they first appear.
func FindInText(text string) []state.PullRequest {
	var found []state.PullRequest
	seen := map[string]bool{}
	for _, m := range pullURL.FindAllStringSubmatch(searchableText(text), -1) {
		pr, ok := linkTo(m[1], m[2], m[3], state.SourceCapture)
		if ok && !seen[pr.URL] {
			seen[pr.URL] = true
			found = append(found, pr)
		}
	}
	return found
}

// searchableText strips terminal styling while splicing OSC 8 pull request
// destinations at the point they appear and turning cursor-movement gaps
// into spaces so word boundaries hold.
func searchableText(text string) string {
	if !strings.Contains(text, "\x1b") {
		return text
	}
	var b strings.Builder
	b.Grow(len(text))
	p := ansi.NewParser()
	p.SetHandler(ansi.Handler{
		Print: func(r rune) { b.WriteRune(r) },
		Execute: func(c byte) {
			switch c {
			case '\n', '\r', '\t':
				b.WriteByte(c)
			default:
				b.WriteByte(' ')
			}
		},
		HandleCsi: func(cmd ansi.Cmd, _ ansi.Params) {
			// SGR styles can split a plain URL without breaking the word;
			// cursor movement such as CUF stands in for empty cells.
			if cmd != 'm' {
				b.WriteByte(' ')
			}
		},
		HandleOsc: func(cmd int, data []byte) {
			if url, ok := oscHyperlinkPullURL(cmd, data); ok {
				b.WriteByte(' ')
				b.WriteString(url)
				b.WriteByte(' ')
			}
		},
	})
	for i := range len(text) {
		p.Advance(text[i])
	}
	return b.String()
}

func oscHyperlinkPullURL(cmd int, data []byte) (string, bool) {
	if cmd != 8 {
		return "", false
	}
	// OSC 8 payloads have the form "8;params;URI".
	_, rest, ok := strings.Cut(string(data), ";")
	if !ok {
		return "", false
	}
	_, uri, ok := strings.Cut(rest, ";")
	if !ok {
		return "", false
	}
	m := linkURL.FindStringSubmatch(uri)
	if m == nil {
		return "", false
	}
	pr, ok := linkTo(m[1], m[2], m[3], state.SourceCapture)
	if !ok {
		return "", false
	}
	return pr.URL, true
}

// Link reads a pull request typed by hand: a link, owner/repo#n, or #n or n
// in the repository checked out at dir.
func Link(ctx context.Context, gh Runner, dir, input string) (state.PullRequest, error) {
	input = strings.TrimSpace(input)
	if m := linkURL.FindStringSubmatch(input); m != nil {
		return checkedLink(m[1], m[2], m[3], input)
	}
	if m := linkRef.FindStringSubmatch(input); m != nil {
		return checkedLink(m[1], m[2], m[3], input)
	}
	m := linkBare.FindStringSubmatch(input)
	if m == nil {
		return state.PullRequest{}, fmt.Errorf("reading %q: %w", input, ErrNotALink)
	}
	out, err := gh.Run(ctx, dir, "repo", "view", "--json", "nameWithOwner", "--jq", ".nameWithOwner")
	if err != nil {
		return state.PullRequest{}, fmt.Errorf("finding the repository for %q: %w", input, err)
	}
	owner, repo, ok := strings.Cut(strings.TrimSpace(string(out)), "/")
	if !ok {
		return state.PullRequest{}, fmt.Errorf("finding the repository for %q: gh said %q", input, out)
	}
	return checkedLink(owner, repo, m[1], input)
}

// ErrNotALink is what Link returns for input that names no pull request.
var ErrNotALink = errors.New("not a pull request link")

func checkedLink(owner, repo, number, input string) (state.PullRequest, error) {
	pr, ok := linkTo(owner, repo, number, state.SourceLinked)
	if !ok {
		return state.PullRequest{}, fmt.Errorf("reading %q: %w", input, ErrNotALink)
	}
	return pr, nil
}

func linkTo(owner, repo, number string, source state.Source) (state.PullRequest, bool) {
	n, err := strconv.Atoi(number)
	if err != nil || n <= 0 {
		return state.PullRequest{}, false
	}
	return state.PullRequest{
		URL:    fmt.Sprintf("https://github.com/%s/%s/pull/%d", owner, repo, n),
		Number: n,
		Source: source,
	}, true
}
