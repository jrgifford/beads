package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"
	"github.com/steveyegge/beads/internal/github"
	"github.com/steveyegge/beads/internal/types"
)

var githubCmd = &cobra.Command{
	Use:     "github",
	GroupID: "advanced",
	Short:   "GitHub Issues integration commands",
	Long: `Synchronize issues between beads and GitHub Issues.

Configuration:
  bd config set github.owner "owner"
  bd config set github.repo "repo"
  bd config set github.token "ghp_..."  # or use GITHUB_TOKEN env var

Environment variables (alternative to config):
  GITHUB_TOKEN - GitHub personal access token

Examples:
  bd github sync --pull         # Import issues from GitHub
  bd github sync --push         # Export issues to GitHub
  bd github sync                # Bidirectional sync (pull then push)
  bd github sync --dry-run      # Preview sync without changes
  bd github status              # Show sync status
  bd github link <id> <url>     # Manually link issue to GitHub`,
}

var githubSyncCmd = &cobra.Command{
	Use:   "sync",
	Short: "Synchronize issues with GitHub",
	Long: `Synchronize issues between beads and GitHub Issues.

Modes:
  --pull         Import issues from GitHub into beads
  --push         Export issues from beads to GitHub
  (no flags)     Bidirectional sync: pull then push, with conflict resolution

Conflict Resolution:
  By default, newer timestamp wins. Override with:
  --prefer-local   Always prefer local beads version
  --prefer-github  Always prefer GitHub version

Examples:
  bd github sync --pull                # Import from GitHub
  bd github sync --push --create-only  # Push new issues only
  bd github sync --dry-run             # Preview without changes
  bd github sync --prefer-local        # Bidirectional, local wins`,
	Run: func(cmd *cobra.Command, args []string) {
		pull, _ := cmd.Flags().GetBool("pull")
		push, _ := cmd.Flags().GetBool("push")
		dryRun, _ := cmd.Flags().GetBool("dry-run")
		preferLocal, _ := cmd.Flags().GetBool("prefer-local")
		preferGitHub, _ := cmd.Flags().GetBool("prefer-github")
		createOnly, _ := cmd.Flags().GetBool("create-only")
		state, _ := cmd.Flags().GetString("state")

		// Block writes in readonly mode
		if !dryRun {
			CheckReadonly("github sync")
		}

		// Validate conflicting flags
		if preferLocal && preferGitHub {
			fmt.Fprintf(os.Stderr, "Error: cannot use both --prefer-local and --prefer-github\n")
			os.Exit(1)
		}

		// Ensure store is available
		if err := ensureStoreActive(); err != nil {
			fmt.Fprintf(os.Stderr, "Error: database not available: %v\n", err)
			os.Exit(1)
		}

		// Ensure we have GitHub configuration
		client, err := validateAndCreateGitHubClient()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}

		// Default mode: bidirectional (pull then push)
		if !pull && !push {
			pull = true
			push = true
		}

		ctx := rootCtx
		result := &github.SyncResult{Success: true}

		// Step 1: Pull from GitHub
		if pull {
			if dryRun {
				fmt.Println("→ [DRY RUN] Would pull issues from GitHub")
			} else {
				fmt.Println("→ Pulling issues from GitHub...")
			}

			pullOpts := github.PullOptions{
				State:  state,
				DryRun: dryRun,
			}

			pullStats, err := github.PullFromGitHub(ctx, store, client, pullOpts)
			if err != nil {
				result.Success = false
				result.Error = err.Error()
				if jsonOutput {
					outputJSON(result)
				} else {
					fmt.Fprintf(os.Stderr, "Error pulling from GitHub: %v\n", err)
				}
				os.Exit(1)
			}

			result.Stats.Pulled = pullStats.Created + pullStats.Updated
			result.Stats.Created += pullStats.Created
			result.Stats.Updated += pullStats.Updated
			result.Stats.Skipped += pullStats.Skipped

			if !dryRun {
				fmt.Printf("✓ Pulled %d issues (%d created, %d updated)\n",
					result.Stats.Pulled, pullStats.Created, pullStats.Updated)
			} else {
				fmt.Printf("  Would pull %d issues\n", pullStats.Created)
			}
		}

		// Step 2: Handle conflicts (if bidirectional)
		if pull && push && !dryRun {
			conflicts, err := github.DetectConflicts(ctx, store, client)
			if err != nil {
				result.Warnings = append(result.Warnings, fmt.Sprintf("conflict detection failed: %v", err))
			} else if len(conflicts) > 0 {
				result.Stats.Conflicts = len(conflicts)
				if preferLocal {
					fmt.Printf("→ Resolving %d conflicts (preferring local)\n", len(conflicts))
					if err := github.ResolveConflictsPreferLocal(ctx, conflicts); err != nil {
						result.Warnings = append(result.Warnings, fmt.Sprintf("conflict resolution failed: %v", err))
					}
				} else if preferGitHub {
					fmt.Printf("→ Resolving %d conflicts (preferring GitHub)\n", len(conflicts))
					if err := github.ResolveConflictsPreferGitHub(ctx, store, client, conflicts, nil); err != nil {
						result.Warnings = append(result.Warnings, fmt.Sprintf("conflict resolution failed: %v", err))
					}
				} else {
					fmt.Printf("→ Resolving %d conflicts (newer wins)\n", len(conflicts))
					if err := github.ResolveConflictsByTimestamp(ctx, store, client, conflicts, nil); err != nil {
						result.Warnings = append(result.Warnings, fmt.Sprintf("conflict resolution failed: %v", err))
					}
				}
			}
		}

		// Step 3: Push to GitHub
		if push {
			if dryRun {
				fmt.Println("→ [DRY RUN] Would push issues to GitHub")
			} else {
				fmt.Println("→ Pushing issues to GitHub...")
			}

			pushOpts := github.PushOptions{
				DryRun:     dryRun,
				CreateOnly: createOnly,
			}

			pushStats, err := github.PushToGitHub(ctx, store, client, pushOpts)
			if err != nil {
				result.Success = false
				result.Error = err.Error()
				if jsonOutput {
					outputJSON(result)
				} else {
					fmt.Fprintf(os.Stderr, "Error pushing to GitHub: %v\n", err)
				}
				os.Exit(1)
			}

			result.Stats.Pushed = pushStats.Created + pushStats.Updated
			result.Stats.Created += pushStats.Created
			result.Stats.Updated += pushStats.Updated
			result.Stats.Skipped += pushStats.Skipped
			result.Stats.Errors += pushStats.Errors

			if !dryRun {
				fmt.Printf("✓ Pushed %d issues (%d created, %d updated)\n",
					result.Stats.Pushed, pushStats.Created, pushStats.Updated)
			} else {
				fmt.Printf("  Would push %d issues (%d new, %d updates)\n",
					pushStats.Created+pushStats.Updated, pushStats.Created, pushStats.Updated)
			}
		}

		// Update last sync timestamp
		if !dryRun && result.Success {
			result.LastSync = time.Now().Format(time.RFC3339)
		}

		// Output result
		if jsonOutput {
			outputJSON(result)
		} else if dryRun {
			fmt.Println("\n✓ Dry run complete (no changes made)")
		} else {
			fmt.Println("\n✓ GitHub sync complete")
			if len(result.Warnings) > 0 {
				fmt.Println("\nWarnings:")
				for _, w := range result.Warnings {
					fmt.Printf("  - %s\n", w)
				}
			}
		}
	},
}

var githubStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show GitHub sync status",
	Long: `Show the current GitHub sync status, including:
  - Last sync timestamp
  - Configuration status
  - Number of issues with GitHub links
  - Issues pending push (no external_ref)`,
	Run: func(cmd *cobra.Command, args []string) {
		ctx := rootCtx

		// Ensure store is available
		if err := ensureStoreActive(); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}

		// Get configuration
		owner, _ := store.GetConfig(ctx, "github.owner")
		repo, _ := store.GetConfig(ctx, "github.repo")
		lastSync, _ := store.GetConfig(ctx, "github.last_sync")

		// Check if configured
		configured := owner != "" && repo != ""

		// Check for token
		token, _ := store.GetConfig(ctx, "github.token")
		if token == "" {
			token = os.Getenv("GITHUB_TOKEN")
		}
		hasToken := token != ""

		// Count issues with GitHub links
		allIssues, err := store.SearchIssues(ctx, "", types.IssueFilter{})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}

		withGitHubRef := 0
		pendingPush := 0
		expectedPrefix := fmt.Sprintf("https://github.com/%s/%s/issues/", owner, repo)
		for _, issue := range allIssues {
			if issue.ExternalRef != nil && github.IsGitHubExternalRef(*issue.ExternalRef) {
				// Check if it matches the configured repo
				if owner != "" && repo != "" {
					if len(*issue.ExternalRef) > len(expectedPrefix) && (*issue.ExternalRef)[:len(expectedPrefix)] == expectedPrefix {
						withGitHubRef++
					}
				} else {
					withGitHubRef++
				}
			} else if issue.ExternalRef == nil {
				pendingPush++
			}
		}

		if jsonOutput {
			outputJSON(map[string]interface{}{
				"configured":      configured,
				"has_token":       hasToken,
				"github_owner":    owner,
				"github_repo":     repo,
				"last_sync":       lastSync,
				"total_issues":    len(allIssues),
				"with_github_ref": withGitHubRef,
				"pending_push":    pendingPush,
			})
			return
		}

		fmt.Println("GitHub Sync Status")
		fmt.Println("==================")
		fmt.Println()

		if !configured {
			fmt.Println("Status: Not configured")
			fmt.Println()
			fmt.Println("To configure GitHub integration:")
			fmt.Println("  bd config set github.owner \"owner\"")
			fmt.Println("  bd config set github.repo \"repo\"")
			fmt.Println("  bd config set github.token \"ghp_...\"  # or export GITHUB_TOKEN=...")
			return
		}

		if !hasToken {
			fmt.Println("Status: Missing token")
			fmt.Println()
			fmt.Printf("Repository: %s/%s\n", owner, repo)
			fmt.Println()
			fmt.Println("To complete configuration:")
			fmt.Println("  bd config set github.token \"ghp_...\"")
			fmt.Println("  # or: export GITHUB_TOKEN=ghp_...")
			return
		}

		fmt.Printf("Repository:   %s/%s\n", owner, repo)
		if lastSync != "" {
			fmt.Printf("Last Sync:    %s\n", lastSync)
		} else {
			fmt.Println("Last Sync:    Never")
		}
		fmt.Println()
		fmt.Printf("Total Issues: %d\n", len(allIssues))
		fmt.Printf("With GitHub:  %d\n", withGitHubRef)
		fmt.Printf("Local Only:   %d\n", pendingPush)

		if pendingPush > 0 {
			fmt.Println()
			fmt.Printf("Run 'bd github sync --push' to push %d local issue(s) to GitHub\n", pendingPush)
		}
	},
}

var githubLinkCmd = &cobra.Command{
	Use:   "link <issue-id> <github-url>",
	Short: "Manually link a beads issue to a GitHub issue",
	Long: `Manually link a beads issue to an existing GitHub issue.

This is useful when:
  - You want to connect an existing local issue to an existing GitHub issue
  - Auto-matching didn't work as expected
  - You're migrating issues between systems

Example:
  bd github link bd-abc123 https://github.com/owner/repo/issues/42`,
	Args: cobra.ExactArgs(2),
	Run: func(cmd *cobra.Command, args []string) {
		issueID := args[0]
		githubURL := args[1]

		// Block writes in readonly mode
		CheckReadonly("github link")

		// Validate the GitHub URL
		if !github.IsGitHubExternalRef(githubURL) {
			fmt.Fprintf(os.Stderr, "Error: invalid GitHub issue URL: %s\n", githubURL)
			fmt.Fprintf(os.Stderr, "Expected format: https://github.com/owner/repo/issues/123\n")
			os.Exit(1)
		}

		owner, repo, number, ok := github.ParseExternalRef(githubURL)
		if !ok {
			fmt.Fprintf(os.Stderr, "Error: could not parse GitHub URL: %s\n", githubURL)
			os.Exit(1)
		}

		// Ensure store is available
		if err := ensureStoreActive(); err != nil {
			fmt.Fprintf(os.Stderr, "Error: database not available: %v\n", err)
			os.Exit(1)
		}

		ctx := rootCtx

		// Verify issue exists
		issue, err := store.GetIssue(ctx, issueID)
		if err != nil || issue == nil {
			fmt.Fprintf(os.Stderr, "Error: issue not found: %s\n", issueID)
			os.Exit(1)
		}

		// Check if issue already has an external_ref
		if issue.ExternalRef != nil && *issue.ExternalRef != "" {
			fmt.Fprintf(os.Stderr, "Warning: issue %s already linked to %s\n", issueID, *issue.ExternalRef)
			fmt.Fprintf(os.Stderr, "Use --force to overwrite (not yet implemented)\n")
			os.Exit(1)
		}

		// Update the issue with the external_ref
		updates := map[string]interface{}{
			"external_ref": githubURL,
		}
		if err := store.UpdateIssue(ctx, issueID, updates, actor); err != nil {
			fmt.Fprintf(os.Stderr, "Error: failed to update issue: %v\n", err)
			os.Exit(1)
		}

		if jsonOutput {
			outputJSON(map[string]interface{}{
				"issue_id":     issueID,
				"github_url":   githubURL,
				"github_owner": owner,
				"github_repo":  repo,
				"github_issue": number,
			})
		} else {
			fmt.Printf("✓ Linked %s to %s/%s#%d\n", issueID, owner, repo, number)
		}
	},
}

func init() {
	// Sync command flags
	githubSyncCmd.Flags().Bool("pull", false, "Pull issues from GitHub")
	githubSyncCmd.Flags().Bool("push", false, "Push issues to GitHub")
	githubSyncCmd.Flags().Bool("dry-run", false, "Preview sync without making changes")
	githubSyncCmd.Flags().Bool("prefer-local", false, "Prefer local version on conflicts")
	githubSyncCmd.Flags().Bool("prefer-github", false, "Prefer GitHub version on conflicts")
	githubSyncCmd.Flags().Bool("create-only", false, "Only create new issues, don't update existing")
	githubSyncCmd.Flags().String("state", "all", "Issue state to sync: open, closed, all")

	githubCmd.AddCommand(githubSyncCmd)
	githubCmd.AddCommand(githubStatusCmd)
	githubCmd.AddCommand(githubLinkCmd)
	rootCmd.AddCommand(githubCmd)
}

// validateAndCreateGitHubClient checks configuration and creates a GitHub client.
func validateAndCreateGitHubClient() (*github.Client, error) {
	if err := ensureStoreActive(); err != nil {
		return nil, fmt.Errorf("database not available: %w", err)
	}

	ctx := context.Background()

	owner, _ := store.GetConfig(ctx, "github.owner")
	repo, _ := store.GetConfig(ctx, "github.repo")

	if owner == "" {
		return nil, fmt.Errorf("github.owner not configured\nRun: bd config set github.owner \"owner\"")
	}
	if repo == "" {
		return nil, fmt.Errorf("github.repo not configured\nRun: bd config set github.repo \"repo\"")
	}

	// Check for token (from config or env)
	token, _ := store.GetConfig(ctx, "github.token")
	if token == "" {
		token = os.Getenv("GITHUB_TOKEN")
	}
	if token == "" {
		return nil, fmt.Errorf("GitHub token not configured\nRun: bd config set github.token \"ghp_...\"\nOr: export GITHUB_TOKEN=ghp_...")
	}

	config := &github.Config{
		Owner: owner,
		Repo:  repo,
		Token: token,
	}

	return github.NewClient(config)
}
