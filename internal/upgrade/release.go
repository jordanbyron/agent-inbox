package upgrade

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// TapRepo is the Homebrew tap agent-inbox's formulas live in.
const TapRepo = "jordanbyron/homebrew-tap"

// NightlyFormulaPath is the nightly formula in TapRepo, which Tap reads.
const NightlyFormulaPath = "Formula/agent-inbox-nightly.rb"

const (
	latestReleaseURL  = "https://api.github.com/repos/jordanbyron/agent-inbox/releases/latest"
	nightlyFormulaURL = "https://raw.githubusercontent.com/" + TapRepo + "/main/" + NightlyFormulaPath
)

// Releases says what the newest build on one channel is.
type Releases interface {
	Latest(ctx context.Context) (string, error)
}

// For is where a build of running hears of newer builds on its own
// channel: the nightly formula for a nightly, the latest release otherwise.
func For(running string) Releases {
	if _, ok := nightly(running); ok {
		return Tap{}
	}
	return GitHub{}
}

// GitHub asks GitHub for agent-inbox's latest release.
type GitHub struct {
	// URL is the latest-release endpoint; empty is agent-inbox's own.
	URL    string
	Client *http.Client
}

// Latest is the tag of the newest release.
func (g GitHub) Latest(ctx context.Context) (string, error) {
	url := g.URL
	if url == "" {
		url = latestReleaseURL
	}
	body, err := ask(ctx, g.Client, url, "application/vnd.github+json", "the latest release")
	if err != nil {
		return "", err
	}
	defer func() { _ = body.Close() }()
	var release struct {
		Tag string `json:"tag_name"`
	}
	if err := json.NewDecoder(body).Decode(&release); err != nil {
		return "", fmt.Errorf("reading the latest release: %w", err)
	}
	return release.Tag, nil
}

// Tap reads the newest nightly from the nightly formula, the version brew
// will install. It is fetched rather than read from brew's copy of the tap,
// which is as old as brew's last update.
type Tap struct {
	// URL is the formula's raw contents; empty is agent-inbox-nightly's own.
	URL    string
	Client *http.Client
}

var formulaVersion = regexp.MustCompile(`(?m)^\s*version "([^"]+)"$`)

// Latest is the nightly formula's version, as the binary it builds reports it.
func (t Tap) Latest(ctx context.Context) (string, error) {
	url := t.URL
	if url == "" {
		url = nightlyFormulaURL
	}
	body, err := ask(ctx, t.Client, url, "", "the latest nightly")
	if err != nil {
		return "", err
	}
	defer func() { _ = body.Close() }()
	formula, err := io.ReadAll(io.LimitReader(body, 64<<10))
	if err != nil {
		return "", fmt.Errorf("reading the nightly formula: %w", err)
	}
	m := formulaVersion.FindSubmatch(formula)
	if m == nil {
		return "", errors.New("the nightly formula has no version")
	}
	return "v" + string(m[1]), nil
}

// ask GETs url as agent-inbox, failing on any status but 200. accept, when
// set, is the media type to ask for; what names the thing in its errors.
func ask(ctx context.Context, client *http.Client, url, accept, what string) (io.ReadCloser, error) {
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("asking for %s: %w", what, err)
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	req.Header.Set("User-Agent", "agent-inbox")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("asking for %s: %w", what, err)
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("asking for %s: %s", what, resp.Status)
	}
	return resp.Body, nil
}

// Newer reports whether latest is a later build than running on the same
// channel. Plain vX.Y.Z tags compare with each other, and nightlies by
// when they were built, so neither channel is offered the other's builds
// and a build from a checkout is offered none.
func Newer(latest, running string) bool {
	if l, ok := nightly(latest); ok {
		r, ok := nightly(running)
		return ok && l > r
	}
	l, ok := ParseStable(latest)
	if !ok {
		return false
	}
	r, ok := ParseStable(running)
	if !ok {
		return false
	}
	return slices.Compare(l[:], r[:]) > 0
}

// ParseStable reads a stable release tag, a plain vX.Y.Z, into its three
// numbers. It reports false for any other tag, such as a nightly's.
func ParseStable(tag string) ([3]int, bool) {
	var v [3]int
	if _, err := fmt.Sscanf(tag, "v%d.%d.%d", &v[0], &v[1], &v[2]); err != nil {
		return v, false
	}
	return v, fmt.Sprintf("v%d.%d.%d", v[0], v[1], v[2]) == tag
}

// NightlyVersion is the version a nightly build of commit stamps, after the latest stable tag.
// The time of day keeps two nightlies of one day in order, which brew upgrade needs and the
// short sha alone would not give.
func NightlyVersion(stableTag string, built time.Time, commit string) string {
	stable := strings.TrimPrefix(stableTag, "v")
	if stable == "" {
		stable = "0.0.0"
	}
	return fmt.Sprintf("%s-nightly.%s.%s", stable, built.UTC().Format("20060102.1504"), commit[:min(7, len(commit))])
}

// nightlyVersion matches NightlyVersion's output with the v a build stamps in front.
var nightlyVersion = regexp.MustCompile(`^v\d+\.\d+\.\d+-nightly\.(\d{8})\.(\d{4})\.[0-9a-f]+$`)

// nightly is when the nightly version was built, as YYYYMMDDHHMM, which
// orders as text. The commit says nothing about order.
func nightly(version string) (string, bool) {
	m := nightlyVersion.FindStringSubmatch(version)
	if m == nil {
		return "", false
	}
	return m[1] + m[2], true
}

// Name is version as a person reads it. A nightly goes by when it was
// built, in UTC like its version, since the whole of it is too long for a
// narrow list.
func Name(version string) string {
	stamp, ok := nightly(version)
	if !ok {
		return version
	}
	built, err := time.Parse("200601021504", stamp)
	if err != nil {
		return version
	}
	return "nightly " + built.Format("Jan 2 15:04")
}

// Homebrew returns the brew that installed the binary at exe, and the
// formula it installed it from, if one did. Brew is found from the keg's
// own prefix, since a list Rex starts may not have brew on its PATH.
func Homebrew(exe string) (brew, formula string, ok bool) {
	resolved, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return "", "", false
	}
	prefix, keg, ok := strings.Cut(resolved, "/Cellar/")
	if !ok {
		return "", "", false
	}
	name, _, _ := strings.Cut(keg, "/")
	if name != "agent-inbox" && name != "agent-inbox-nightly" {
		return "", "", false
	}
	return filepath.Join(prefix, "bin", "brew"), "jordanbyron/tap/" + name, true
}

// Brew runs a brew subcommand, failing with brew's own last word.
type Brew func(args ...string) error

// RunBrew runs the brew at path.
func RunBrew(path string) Brew {
	return func(args ...string) error {
		out, err := exec.Command(path, args...).CombinedOutput()
		if err != nil {
			return fmt.Errorf("brew %s: %s", args[0], lastLine(out, err))
		}
		return nil
	}
}

// BrewUpgrade upgrades formula with brew, and fails unless installed
// then reports a different version. Brew trusts its copy of the tap until
// it next updates itself, which HOMEBREW_AUTO_UPDATE_SECS can put off for
// days, and upgrades nothing without error meanwhile; so when the first
// try changes nothing, it updates brew and tries once more. Brew can't
// update a single tap.
func BrewUpgrade(brew Brew, formula string, installed func() (string, error)) error {
	before, err := installed()
	if err != nil {
		return err
	}
	upgraded := func() (bool, error) {
		if err := brew("upgrade", formula); err != nil {
			return false, err
		}
		after, err := installed()
		return after != before, err
	}
	if ok, err := upgraded(); ok || err != nil {
		return err
	}
	if err := brew("update"); err != nil {
		return err
	}
	if ok, err := upgraded(); ok || err != nil {
		return err
	}
	return errors.New("failed to update")
}

func lastLine(out []byte, err error) string {
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if last := lines[len(lines)-1]; last != "" {
		return last
	}
	return err.Error()
}
