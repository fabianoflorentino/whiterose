/*
Copyright © 2025 NAME HERE <EMAIL ADDRESS>
*/
package cmd

import (
	"fmt"
	"os"

	"github.com/fabianoflorentino/whiterose/projects"
	"github.com/spf13/cobra"
)

var (
	statusConfigPath string
	statusJSON       bool
)

var statusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show git status for all configured projects",
	Long: `The 'status' command shows the git state of every project listed in the
projects config file: current branch, dirty files, commits ahead/behind the
upstream and whether the project is a valid git repository.

Examples:
  whiterose status
  whiterose status -c projects.yaml --json
`,
	Run: func(cmd *cobra.Command, args []string) {
		list, err := projects.Load(statusConfigPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error loading projects: %v\n", err)
			os.Exit(1)
		}

		statuses := projects.Collect(list)

		if statusJSON {
			if err := projects.WriteJSON(os.Stdout, statuses); err != nil {
				fmt.Fprintf(os.Stderr, "Error writing JSON: %v\n", err)
				os.Exit(1)
			}
		} else {
			projects.PrintTable(os.Stdout, statuses)
		}

		for _, status := range statuses {
			if status.Error != "" {
				os.Exit(1)
			}
		}
	},
}

func init() {
	rootCmd.AddCommand(statusCmd)

	statusCmd.Flags().StringVarP(&statusConfigPath, "config", "c", projects.DefaultConfigPath, "Path to projects config file")
	statusCmd.Flags().BoolVar(&statusJSON, "json", false, "Output as JSON")
}
