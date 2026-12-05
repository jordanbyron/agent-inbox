# Contributing

## Setup

```sh
asdf install                                  # the Go in .tool-versions
gh extension install basecamp/gh-signoff
```

The linters are Go programs pinned in `tools/go.mod`. The first `bin/ci`
builds them, which takes a minute; after that they come from Go's build cache.

## Running from a checkout

```sh
go run ./cmd/agent-inbox version
```

Against the live Rex server, keep your real state and config out of it:

```sh
export XDG_STATE_HOME=$(mktemp -d) XDG_CONFIG_HOME=$(mktemp -d)
go build -o /tmp/agent-inbox ./cmd/agent-inbox
/tmp/agent-inbox                              # starts a watcher on the scratch state
pkill -f '/tmp/agent-inbox watch'             # stop it when you're done
```

The watcher outlives the command that started it, and a list opened in a
Rex pane runs in the login shell's environment, without these variables.

To draw the list with no Rex at all:

```sh
go run ./cmd/agent-inbox list --fixture internal/snapshot/testdata/fixture.json
```

Two test suites talk to real services and are skipped unless asked for:

```sh
AGENT_INBOX_LIVE_REX=1 go test ./internal/rex  # a throwaway Rex session
AGENT_INBOX_LIVE_GH=1 go test ./internal/pulls # this repository on GitHub
```

## Changing state.json

The stable and nightly builds read and write the same `state.json`, and each
writes back the fields it doesn't know. So a change to the file only adds
fields. Never rename a field, remove one or give it a new meaning, since the
other build keeps reading it the old way. Raising `state.Version` locks the
other build out of the file. A new kind of object in the file gets an
`unknown.Fields` and the same `MarshalJSON` and `UnmarshalJSON` as
`state.Record`; a test fails until it does.

## Local CI and signoff

There's no hosted CI. `bin/ci` runs on your machine and reports back with
[gh-signoff](https://github.com/basecamp/gh-signoff).

1. Push your branch and open the PR, its title a conventional commit
   (`feat: …`, `fix: …`) like every commit on it.
2. Run `bin/ci`. It checks formatting, lints, checks `go.mod` is tidy, audits
   dependencies with `govulncheck`, runs the tests with the race detector and
   builds the binary.
3. If every step passes and HEAD is on the remote, it runs `gh signoff`,
   which sets a green `signoff` status on the PR.
4. Squash-merge. The squashed commit takes the PR's title, or a lone
   commit's own subject.

With HEAD not pushed yet, `bin/ci` skips the signoff and says so, so it's
fine to run mid-work. gh-signoff also refuses a dirty working tree, since it
can't vouch for commits that don't match what you tested.

While iterating:

```sh
go test ./...
go test ./internal/cli -run TestVersion       # one test
go tool -modfile=tools/go.mod golangci-lint fmt        # fix formatting
go tool -modfile=tools/go.mod golangci-lint run --fix  # lint, fixing what it can
gh signoff status                             # is HEAD signed off?
```

## Cutting a release

There are two channels. Stable is a tagged release from `main`. Nightly is
`main` plus the open PRs labeled `nightly`, for trying changes out before
they're merged. `bin/release` runs both in turn, or only the channels you name:

```sh
bin/release --dry-run          # show what each channel would do, change nothing
bin/release                    # stable, then nightly
bin/release stable             # what bin/release did before there were channels
bin/release nightly --dry-run
```

A channel with nothing new says so and does nothing. If one fails, the other
still runs, and the summary at the end names the one that failed.

### Stable

Releases are git tags; there's no version file. Go stamps the tag into the
binary, so `agent-inbox version` prints it for a build of a tagged, clean
checkout, or for `go install …@vX.Y.Z`. Run it on `main` with a clean tree
that matches `origin/main`.

The commit it tags must have passed `bin/ci` and carry its own green
`signoff` status, as each PR in a nightly must. A squash merge makes a new
commit, so the PR's signoff doesn't count. When there's something to
release and `main`'s HEAD has no signoff, `bin/release` runs `bin/ci` on that
commit in a scratch worktree and signs it off. If `bin/ci` fails, there's no
release until a fix lands on `main`. The tag goes on the commit that was
checked, even if your checkout moves meanwhile.

The version comes from the conventional-commit prefixes since the last `v*`
tag: `feat` is a minor bump, `fix` a patch, and `!` or a `BREAKING CHANGE:`
footer a major bump (a minor one while we're on 0.x). With no `feat` or `fix`,
there's nothing to release. The first release is `v0.1.0`.

GitHub generates the notes and groups them by label, as `.github/release.yml`
lays out. Before tagging, `bin/release` gives every PR merged since the last
tag the label its title's prefix calls for. A title with no prefix, such as
one GitHub filled in from the branch, takes the label of its commits'
highest-ranked prefix. Then it pushes the tag, runs `gh release create --generate-notes`, and
moves the Homebrew formula in
[jordanbyron/homebrew-tap](https://github.com/jordanbyron/homebrew-tap) to
the new tag's source tarball. A tarball has no git metadata, so the formula
sets the version with `-ldflags -X …/internal/cli.stampedVersion=vX.Y.Z`.
If the tap step fails after the release is out, finish it with:

```sh
bin/release --formula vX.Y.Z
```

### Nightly

Label a PR `nightly` to put it in the next nightly. Removing the label drops
it from the next one. The label is not enough on its own: the PR's head commit
must also have the green `signoff` status, so run `bin/ci` on it first. A
label says a PR may go in, and anyone who can push to its branch, a fork's
author included, can add commits after it. A signoff is on one commit and
takes write access to set, so a commit pushed later is left out until someone
with access has run the checks on it. The nightly merges exactly the commit it
saw signed off. Promoting a change to stable is what it always was:
merge its PR to `main`, and it goes out with the next stable release.

The nightly channel works in a scratch worktree, so it doesn't matter which
branch you're on. It rebuilds the `next` branch from scratch every time:
`origin/main`, then a merge commit for the head of each labeled PR in PR-number
order. A stacked PR merges like any other, after the PR below it. A PR whose
merge conflicts is left out. Nobody commits to `next` by hand; it is
force-pushed.

Then it runs `bin/ci --no-signoff` on the result, the same checks without a
signoff. If they fail, it checks `main` alone and adds the PRs back one at a
time, leaving out each one that breaks them. If `main` alone fails, there's no
nightly. When the tree is the one the nightly formula already builds, it
stops there. Otherwise it force-pushes `next` and points
`agent-inbox-nightly` in the tap at that commit's tarball, versioned like
`0.13.2-nightly.20261204.2105.4f2a9c1`: the latest stable version, the UTC
date and time, and the commit. The time is there because Homebrew compares the
short sha as text, so two nightlies of one day would otherwise upgrade in no
particular order.

There is one GitHub release for the nightly channel, tagged `nightly`. Each
nightly deletes it and its tag and makes it again at the new commit, titled
`Nightly <version>`, so it always describes the build `brew upgrade` installs.
Its notes list the PRs in, each with its author and the commit merged, the
ones left out and why, and link to what `main` has merged since the last
stable release. It's a prerelease that is never marked latest, and its tag
has no `v`, so the stable version never counts it and Go doesn't read it as a
module version. A stable release starts its notes at the last `v` tag, not at
the nightly. The report at the end lists the same PRs, the commit, the
version and the release's URL.

Both formulas install the `agent-inbox` binary and declare
`conflicts_with` each other, so only one is linked at a time:

```sh
brew unlink agent-inbox && brew install jordanbyron/tap/agent-inbox-nightly  # to nightly
brew unlink agent-inbox-nightly && brew link agent-inbox                     # back to stable
```

`brew upgrade` keeps the unlinked one up to date without linking it, so rolling
back is instant. Once both are installed, switching either way is an unlink
and a link.

Both channels read and write the same state directory, and someone may switch
back and forth, so a state change must only add fields: the other channel's
build still reads and writes the same files.
