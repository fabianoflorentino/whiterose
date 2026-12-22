/*
Copyright © 2025 NAME HERE <EMAIL ADDRESS>
*/
package cmd

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"github.com/fabianoflorentino/whiterose/projects"
	"github.com/fabianoflorentino/whiterose/promote"
	"github.com/spf13/cobra"
)

var (
	promoteConfigPath string
	promoteBase       string
	promoteMethod     string
	promoteYes        bool
	promoteDryRun     bool
	promoteJSON       bool
)

var promoteCmd = &cobra.Command{
	Use:   "promote",
	Short: "Valida PRs abertos e faz merge no branch base quando o CI passa",
	Long: `The 'promote' command checks each configured project for:
1. Being on a branch other than the base branch (with a clean working tree)
2. Having an open pull request targeting the base branch from the local HEAD
3. All CI checks passing (pending or failed checks block promotion)

Eligible PRs can then be merged into the base branch via the GitHub CLI.

Prerequisite: the GitHub CLI (gh) must be installed and authenticated locally
(e.g. 'gh auth login' with repo scope).

Examples:
  whiterose promote
  whiterose promote --dry-run
  whiterose promote --yes --method squash
  whiterose promote -c projects.yaml --json
`,
	Run: func(cmd *cobra.Command, args []string) {
		runner := promote.RealRunner{}
		if err := promote.RequireGH(runner); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}

		list, err := projects.Load(promoteConfigPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error loading projects: %v\n", err)
			os.Exit(1)
		}

		results := promote.Evaluate(runner, list, promoteBase)

		if promoteJSON {
			if err := promote.WriteJSON(os.Stdout, results); err != nil {
				fmt.Fprintf(os.Stderr, "Error writing JSON: %v\n", err)
				os.Exit(1)
			}
			return
		}

		promote.PrintTable(os.Stdout, results)

		if promoteDryRun {
			return
		}

		eligible := 0
		for _, res := range results {
			if res.Eligible {
				eligible++
			}
		}
		if eligible == 0 {
			fmt.Println("No projects ready for merge.")
			return
		}

		reader := bufio.NewReader(os.Stdin)
		for _, res := range results {
			if !res.Eligible {
				continue
			}
			if !promoteYes {
				fmt.Printf("Merge %s PR #%d into %s? (yes/no): ", res.Name, res.PR, res.Base)
				input, _ := reader.ReadString('\n')
				if strings.TrimSpace(strings.ToLower(input)) != "yes" {
					fmt.Printf("Skipped %s\n", res.Name)
					continue
				}
			}
			if err := promote.Merge(runner, res, promoteMethod); err != nil {
				fmt.Fprintf(os.Stderr, "Error merging %s: %v\n", res.Name, err)
				continue
			}
			fmt.Printf("Merged %s PR #%d into %s\n", res.Name, res.PR, res.Base)
		}
	},
}

func init() {
	rootCmd.AddCommand(promoteCmd)

	promoteCmd.Flags().StringVarP(&promoteConfigPath, "config", "c", projects.DefaultConfigPath, "Path to projects config file")
	promoteCmd.Flags().StringVar(&promoteBase, "base", "main", "Base branch for PRs and merge target")
	promoteCmd.Flags().StringVar(&promoteMethod, "method", "merge", "Merge strategy: merge, squash, or rebase")
	promoteCmd.Flags().BoolVar(&promoteYes, "yes", false, "Skip per-project merge confirmation")
	promoteCmd.Flags().BoolVarP(&promoteDryRun, "dry-run", "n", false, "Only report PR/CI status without merging")
	promoteCmd.Flags().BoolVar(&promoteJSON, "json", false, "Output as JSON (implies --dry-run)")
}
