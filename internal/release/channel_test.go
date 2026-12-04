package release_test

import (
	"bytes"
	"errors"
	"io"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/release"
)

func TestParseArgs(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want release.Options
		err  string
	}{
		{name: "every channel", args: nil, want: release.Options{Channels: []string{"stable", "nightly"}}},
		{name: "one channel", args: []string{"stable"}, want: release.Options{Channels: []string{"stable"}}},
		{name: "flag after the channel", args: []string{"nightly", "--dry-run"}, want: release.Options{DryRun: true, Channels: []string{"nightly"}}},
		{name: "flag before", args: []string{"--dry-run", "nightly", "stable"}, want: release.Options{DryRun: true, Channels: []string{"nightly", "stable"}}},
		{name: "a channel twice", args: []string{"stable", "stable"}, want: release.Options{Channels: []string{"stable"}}},
		{name: "formula alone", args: []string{"--formula", "v0.2.0"}, want: release.Options{FormulaTag: "v0.2.0", Channels: []string{"stable"}}},
		{name: "formula for nightly", args: []string{"--formula", "v0.2.0", "nightly"}, err: "--formula moves the stable formula only"},
		{name: "unknown channel", args: []string{"beta"}, err: `no channel "beta"`},
		{name: "unknown flag", args: []string{"--force"}, err: "usage: bin/release"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := release.ParseArgs(c.args)
			if c.err != "" {
				require.ErrorContains(t, err, c.err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, c.want, got)
		})
	}
}

func TestRunChannelsCarriesOnPastAFailure(t *testing.T) {
	var ran []string
	channels := map[string]release.Channel{
		"stable": func(io.Writer) error {
			ran = append(ran, "stable")
			return errors.New("release from main, not topic")
		},
		"nightly": func(out io.Writer) error {
			ran = append(ran, "nightly")
			_, err := io.WriteString(out, "nothing new for nightly\n")
			return err
		},
	}
	var out bytes.Buffer

	err := release.RunChannels(&out, release.Channels, channels)

	require.ErrorContains(t, err, "stable failed: stable: release from main, not topic")
	require.Equal(t, []string{"stable", "nightly"}, ran)
	require.Equal(t, `== stable
stable failed: release from main, not topic

== nightly
nothing new for nightly

stable: FAILED
nightly: done
`, out.String())
}

func TestRunChannelsOneChannel(t *testing.T) {
	var out bytes.Buffer
	channels := map[string]release.Channel{"nightly": func(io.Writer) error { return nil }}

	require.NoError(t, release.RunChannels(&out, []string{"nightly"}, channels))

	require.Equal(t, "== nightly\n", out.String())
}
