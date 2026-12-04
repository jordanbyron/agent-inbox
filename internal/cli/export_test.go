package cli

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/jordanbyron/agent-inbox/internal/verbs"
)

// NewWithInbox is New with the verbs run against inbox instead of the real
// Rex server and state.
func NewWithInbox(inbox *verbs.Inbox) *cobra.Command {
	root := &cobra.Command{Use: "agent-inbox", SilenceUsage: true}
	root.AddCommand(verbCommands(func(context.Context) (*verbs.Inbox, error) { return inbox, nil })...)
	return root
}

// FormOptions is how new opens the form for a request its flags made.
var FormOptions = formOptions

// RememberDir is how new keeps the form's directory for the next form.
var RememberDir = rememberDir

// FromForm is how new turns the form's result back into a request.
var FromForm = fromForm

// TrustRoot is how new has the harness trust the root the form agreed to.
var TrustRoot = trustRoot

// InRexEnv is how a pane Rex starts runs this binary: the form, the parked inbox.
var InRexEnv = inRexEnv

// NewInbox builds an Inbox for a state directory without calling findServer or
// ensureWatcher.
func NewInbox(stateDir string) (*verbs.Inbox, error) {
	return newInbox(server{dir: stateDir})
}

// LooksInstalled is whether a binary may install the Rex actions unasked.
var LooksInstalled = looksInstalled

// RexActionsOffer is what the list says of a config the watcher left.
var RexActionsOffer = offer
