package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"

	"github.com/spf13/cobra"
)

type rootOptions struct {
	repo       string
	dryRun     bool
	yes        bool
	showHidden bool
}

func Execute() error {
	return newRootCommand().Execute()
}

// ExitCode preserves a deployment process's exit status for the CLI entrypoint.
func ExitCode(err error) int {
	var exitError *exec.ExitError
	if errors.As(err, &exitError) {
		return exitError.ExitCode()
	}
	return 1
}

func newRootCommand() *cobra.Command {
	options := &rootOptions{}
	command := &cobra.Command{
		Use:     "deploy [target-or-query]",
		Short:   "Discover, inspect, and run local deployments",
		Version: fmt.Sprintf("%s (%s)", buildVersion, buildCommit),
		Args:    cobra.MaximumNArgs(1),
		ValidArgsFunction: func(command *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			if len(args) > 0 {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			catalog, err := openCatalog(options)
			if err != nil {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			ids := sortedTargetIDs(catalog)
			for alias := range catalog.Aliases {
				ids = append(ids, alias)
			}
			sort.Strings(ids)
			return ids, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(command *cobra.Command, args []string) error {
			catalog, err := openCatalog(options)
			if err != nil {
				return err
			}
			if len(args) == 1 {
				target, group, resolveErr := catalog.Resolve(args[0])
				if resolveErr == nil {
					return deploySelection(command.Context(), catalog, target, group, options)
				}
				if !stdinIsTTY() {
					return fmt.Errorf("%s is not an exact target; use deploy list or run an exact target with --yes", args[0])
				}
				return chooseAndDeploy(command.Context(), catalog, args[0], options)
			}
			if !stdinIsTTY() {
				return fmt.Errorf("interactive selection requires a terminal; use deploy list or an exact target with --yes")
			}
			return chooseAndDeploy(command.Context(), catalog, "", options)
		},
	}
	command.PersistentFlags().StringVar(&options.repo, "repo", "", "monorepo root override")
	command.PersistentFlags().BoolVar(&options.dryRun, "dry-run", false, "show preflight without deploying")
	command.PersistentFlags().BoolVar(&options.yes, "yes", false, "skip confirmation after preflight")
	command.PersistentFlags().BoolVar(&options.showHidden, "show-hidden", false, "include hidden targets")

	command.AddCommand(newListCommand(options))
	command.AddCommand(newLastCommand(options))
	command.AddCommand(newHistoryCommand())
	command.AddCommand(newCompletionCommand())
	return command
}

func openCatalog(options *rootOptions) (*Catalog, error) {
	root, err := resolveRepoRoot(options.repo)
	if err != nil {
		return nil, err
	}
	return buildCatalog(root)
}

func chooseAndDeploy(ctx context.Context, catalog *Catalog, query string, options *rootOptions) error {
	item, err := pickTarget(catalog, query, options.showHidden)
	if err != nil || item == nil {
		return err
	}
	return deploySelection(ctx, catalog, item.Target, item.Group, options)
}

func deploySelection(ctx context.Context, catalog *Catalog, target *Target, group *Group, options *rootOptions) error {
	var (
		flight Preflight
		err    error
	)
	if target != nil {
		flight, err = preflightTarget(ctx, catalog, target)
	} else {
		flight, err = preflightGroup(ctx, catalog, group)
	}
	if err != nil {
		return err
	}
	printPreflight(os.Stdout, catalog, flight)
	if options.dryRun {
		fmt.Fprintln(os.Stdout, "\nDry run complete; no deployment started.")
		return nil
	}
	if !options.yes {
		if !stdinIsTTY() {
			return fmt.Errorf("confirmation requires a terminal; pass --yes only when intentional")
		}
		confirmed, err := confirm(os.Stdin, os.Stdout)
		if err != nil {
			return err
		}
		if !confirmed {
			fmt.Fprintln(os.Stdout, "Cancelled.")
			return nil
		}
	}
	if target != nil {
		return runTarget(ctx, catalog, target, flight.Git, flight.AWS)
	}
	return runGroup(ctx, catalog, group, flight.Git, flight.AWS)
}

func newListCommand(options *rootOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "list [query]",
		Short: "List discovered deployments",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			catalog, err := openCatalog(options)
			if err != nil {
				return err
			}
			query := ""
			if len(args) == 1 {
				query = strings.ToLower(args[0])
			}
			for _, item := range catalog.VisibleItems(options.showHidden) {
				if query != "" && !strings.Contains(strings.ToLower(item.FilterValue()), query) {
					continue
				}
				if item.Target != nil {
					target := item.Target
					fmt.Printf("%-42s %-16s %s\n", target.ID, target.Kind, target.Title())
				} else {
					fmt.Printf("%-42s %-16s %s\n", item.Group.ID, "group", item.Group.Label)
				}
			}
			for _, warning := range catalog.Warnings {
				fmt.Fprintln(os.Stderr, "warning:", warning)
			}
			return nil
		},
	}
}

func newLastCommand(options *rootOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "last",
		Short: "Repeat the most recently executed target or group",
		RunE: func(command *cobra.Command, args []string) error {
			entries, err := loadHistory()
			if err != nil {
				return err
			}
			if len(entries) == 0 {
				return fmt.Errorf("no deployment history is available")
			}
			catalog, err := openCatalog(options)
			if err != nil {
				return err
			}
			target, group, err := catalog.Resolve(entries[0].TargetID)
			if err != nil {
				return fmt.Errorf("last deployment %q is no longer available: %w", entries[0].TargetID, err)
			}
			return deploySelection(command.Context(), catalog, target, group, options)
		},
	}
}

func newHistoryCommand() *cobra.Command {
	var limit int
	command := &cobra.Command{
		Use:   "history",
		Short: "Show recent deployment history",
		RunE: func(command *cobra.Command, args []string) error {
			entries, err := loadHistory()
			if err != nil {
				return err
			}
			if limit < 1 {
				limit = 20
			}
			if len(entries) > limit {
				entries = entries[:limit]
			}
			for _, entry := range entries {
				result := "ok"
				if entry.ExitCode != 0 {
					result = fmt.Sprintf("failed (%d)", entry.ExitCode)
				}
				fmt.Printf("%s  %-42s %-12s %s\n", entry.StartedAt.Local().Format("2006-01-02 15:04"), entry.TargetID, result, entry.Branch)
			}
			return nil
		},
	}
	command.Flags().IntVar(&limit, "limit", 20, "maximum history rows")
	return command
}

func newCompletionCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "completion [bash|fish|zsh]",
		Short: "Generate shell completion",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			switch args[0] {
			case "bash":
				return command.Root().GenBashCompletion(os.Stdout)
			case "fish":
				return command.Root().GenFishCompletion(os.Stdout, true)
			case "zsh":
				return command.Root().GenZshCompletion(os.Stdout)
			default:
				return fmt.Errorf("unsupported shell %q; supported: bash, fish, zsh", args[0])
			}
		},
	}
}

func sortedTargetIDs(catalog *Catalog) []string {
	ids := make([]string, 0, len(catalog.Targets)+len(catalog.Groups))
	for id := range catalog.Targets {
		ids = append(ids, id)
	}
	for id := range catalog.Groups {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}
