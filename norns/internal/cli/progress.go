package cli

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/Ghr07h/norns/norns/internal/app"
	"github.com/Ghr07h/norns/norns/internal/output"
)

func progressCommand(s *app.Service, out io.Writer) *cobra.Command {
	cmd := &cobra.Command{Use: "progress", Short: "Observe the current open Task's progress", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() }}
	for _, status := range []string{"todo", "running"} {
		cmd.AddCommand(&cobra.Command{Use: status + "-explorations", Short: "List " + status + " Explorations in the current open Task", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
			items, err := s.ListExplorations(cmd.Context(), status)
			if err != nil {
				return err
			}
			return output.WriteSuccess(out, items, nil, status+" Explorations")
		}})
	}
	var cognitionSeconds, explorationSeconds, quietSeconds int64
	var runningOnly bool
	cognitions := &cobra.Command{Use: "new-cognitions", Short: "List recently created Cognitions in the current open Task", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		r, err := s.NewCognitions(cmd.Context(), cognitionSeconds)
		return emit(out, r, err)
	}}
	cognitions.Flags().Int64Var(&cognitionSeconds, "seconds", 600, "observation window in positive integer seconds")
	explorations := &cobra.Command{Use: "new-explorations", Short: "List recently assigned Explorations in the current open Task", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		r, err := s.NewExplorations(cmd.Context(), explorationSeconds)
		return emit(out, r, err)
	}}
	explorations.Flags().Int64Var(&explorationSeconds, "seconds", 600, "assignment window in positive integer seconds")
	quiet := &cobra.Command{Use: "quiet-explorations", Short: "List Explorations with no new derived Cognitions for the specified duration", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		r, err := s.QuietExplorations(cmd.Context(), quietSeconds, runningOnly)
		return emit(out, r, err)
	}}
	quiet.Flags().Int64Var(&quietSeconds, "seconds", 1200, "minimum quiet duration and recent finish window in positive integer seconds")
	quiet.Flags().BoolVar(&runningOnly, "running-only", false, "include only running Explorations")
	cmd.AddCommand(cognitions, explorations, quiet)
	// Cobra sorts commands alphabetically. Keep the documented observation order
	// for this group without changing command sorting globally or in child help.
	defaultHelp := cmd.HelpFunc()
	cmd.SetHelpFunc(func(current *cobra.Command, args []string) {
		if current != cmd {
			defaultHelp(current, args)
			return
		}
		fmt.Fprintf(current.OutOrStdout(), "%s\n\nUsage:\n  %s [command]\n\nAvailable Commands:\n", cmd.Short, cmd.CommandPath())
		for _, name := range []string{"todo-explorations", "running-explorations", "new-cognitions", "new-explorations", "quiet-explorations"} {
			for _, child := range cmd.Commands() {
				if child.Name() == name {
					fmt.Fprintf(current.OutOrStdout(), "  %-22s %s\n", name, child.Short)
				}
			}
		}
		fmt.Fprintf(current.OutOrStdout(), "\nFlags:\n  -h, --help   help for progress\n\nUse \"%s [command] --help\" for more information about a command.\n", cmd.CommandPath())
	})
	return cmd
}

func cognitionMetaCommand(s *app.Service, out io.Writer) *cobra.Command {
	var keys, matches []string
	cmd := &cobra.Command{Use: "meta", Short: "Filter the current open Task's Cognitions by domain metadata", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		r, err := s.CognitionsByMeta(cmd.Context(), keys, matches)
		return emit(out, r, err)
	}}
	cmd.Flags().StringArrayVar(&keys, "key", nil, "required metadata key (repeatable, AND)")
	cmd.Flags().StringArrayVar(&matches, "match", nil, "exact metadata KEY=VALUE match (repeatable, AND)")
	cmd.MarkFlagsMutuallyExclusive("key", "match")
	cmd.MarkFlagsOneRequired("key", "match")
	return cmd
}
