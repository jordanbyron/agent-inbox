package cli

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/state"
)

func newLsCommand() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "ls",
		Short: "Print the inbox's rows, for other tools",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !asJSON {
				return errors.New("ls needs --json; it has no other format yet")
			}
			srv, err := findServer(cmd.Context())
			if err != nil {
				return err
			}
			if err := ensureWatcher(cmd.Context(), srv); err != nil {
				return err
			}
			var snap snapshot.Snapshot
			if _, err := state.New(srv.dir).ReadSnapshot(&snap); err != nil {
				return err
			}
			out, err := snap.MarshalRowsJSON()
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), string(out))
			return err
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the rows as a JSON array")
	return cmd
}
