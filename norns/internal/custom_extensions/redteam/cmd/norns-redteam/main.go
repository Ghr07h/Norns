package main

import (
	"context"
	"errors"
	"io"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/Ghr07h/norns/norns/internal/custom_extensions/redteam"
	"github.com/Ghr07h/norns/norns/internal/domain"
	"github.com/Ghr07h/norns/norns/internal/output"
)

func main() {
	root := os.Getenv("NORNS_WORKSPACE")
	if root == "" {
		var err error
		root, err = os.Getwd()
		if err != nil {
			os.Exit(output.WriteError(os.Stderr, domain.Wrap("IO_ERROR", "cannot resolve workspace", err)))
		}
	}
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, root))
}

func run(args []string, stdout, stderr io.Writer, workspace string) int {
	store := redteam.Store{Root: workspace}
	root := &cobra.Command{
		Use: "redteam", Short: "Track Redteam assets and Web URI test coverage",
		Annotations:  map[string]string{cobra.CommandDisplayNameAnnotation: "norns redteam"},
		SilenceUsage: true, SilenceErrors: true, Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	root.SetOut(stdout)
	root.SetErr(stderr)
	root.SetArgs(args)
	asset := &cobra.Command{Use: "asset", Short: "Register and inspect assets; coverage marks testing, not exhaustion", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() }}
	root.AddCommand(asset)
	asset.AddCommand(mutationCommand("add", store, stdout), mutationCommand("cover", store, stdout))
	var host, service, uri string
	list := &cobra.Command{Use: "list", Short: "List Host / Service / URI groups; --uri includes asset info", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		var err error
		if cmd.Flags().Changed("host") {
			host, err = redteam.NormalizeHost(host)
		} else if cmd.Flags().Changed("service") {
			service, err = redteam.NormalizeService(service)
		} else if cmd.Flags().Changed("uri") {
			var parsed redteam.URI
			parsed, err = redteam.ParseURI(uri)
			uri = parsed.URI
		}
		if err != nil {
			return err
		}
		assets, err := store.Read(cmd.Context())
		if err != nil {
			return err
		}
		if uri != "" {
			for _, a := range assets {
				if a.URI.URI == uri {
					return output.WriteSuccess(stdout, a, nil, "Asset retrieved")
				}
			}
			return domain.NewError("ASSET_NOT_FOUND", "asset is not registered")
		}
		return output.WriteSuccess(stdout, redteam.Group(assets, host, service), nil, "Assets listed")
	}}
	list.Flags().StringVar(&host, "host", "", "filter by IP address or domain")
	list.Flags().StringVar(&service, "service", "", "filter by host:port")
	list.Flags().StringVar(&uri, "uri", "", "retrieve one asset including accumulated info")
	list.MarkFlagsMutuallyExclusive("host", "service", "uri")
	asset.AddCommand(list)
	var full bool
	coverage := &cobra.Command{Use: "coverage-rate", Short: "Report HTTP/HTTPS asset coverage as a percentage; the minimum is 70%", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		assets, err := store.Read(cmd.Context())
		if err != nil {
			return err
		}
		return output.WriteSuccess(stdout, redteam.CoverageRate(assets, full), nil, "Asset coverage calculated")
	}}
	coverage.Flags().BoolVar(&full, "full", false, "also list covered and uncovered Web URI assets")
	asset.AddCommand(coverage)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := root.ExecuteContext(ctx); err != nil {
		var de *domain.Error
		if !errors.As(err, &de) {
			err = domain.Wrap("INVALID_ARGUMENT", err.Error(), err)
		}
		return output.WriteError(stderr, err)
	}
	return 0
}

func mutationCommand(name string, store redteam.Store, out io.Writer) *cobra.Command {
	var uri, filename, info string
	cmd := &cobra.Command{Use: name, Short: name + " assets by URI or CSV file (atomic batch)", Args: cobra.NoArgs}
	cmd.Flags().StringVar(&uri, "uri", "", "[protocol://]host:port[/path]; protocol and nullable is_web are recorded separately")
	cmd.Flags().StringVar(&filename, "file", "", "CSV file with uri and optional info columns")
	cmd.MarkFlagsOneRequired("uri", "file")
	cmd.MarkFlagsMutuallyExclusive("uri", "file")
	if name == "add" {
		cmd.Flags().StringVar(&info, "info", "", "append asset information; identical snippets are deduplicated")
		cmd.MarkFlagsMutuallyExclusive("file", "info")
	}
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		inputs := []redteam.Input{{URI: uri, Info: info}}
		if cmd.Flags().Changed("file") {
			if filename == "" {
				return domain.NewError("INVALID_ARGUMENT", "CSV path must not be empty")
			}
			file, err := os.Open(filename)
			if err != nil {
				return domain.Wrap("IO_ERROR", "cannot read asset CSV", err)
			}
			inputs, err = redteam.ParseCSV(file)
			file.Close()
			if err != nil {
				return err
			}
		}
		var result redteam.Mutation
		var err error
		if name == "add" {
			result, err = store.Add(cmd.Context(), inputs)
		} else {
			result, err = store.Cover(cmd.Context(), inputs)
		}
		if err != nil {
			return err
		}
		return output.WriteSuccess(out, result, nil, "Asset operation completed")
	}
	return cmd
}
