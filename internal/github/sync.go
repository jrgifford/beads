package github

import (
	"context"
	"fmt"
	"time"

	"github.com/google/go-github/v60/github"
	"github.com/steveyegge/beads/internal/storage"
	"github.com/steveyegge/beads/internal/types"
)

// PullOptions configures the pull operation.
type PullOptions struct {
	State     string // "open", "closed", or "all"
	DryRun    bool   // Preview changes without applying them
	Prefix    string // ID prefix for new issues
	MapConfig *MappingConfig
}

// PushOptions configures the push operation.
type PushOptions struct {
	DryRun     bool // Preview changes without applying them
	CreateOnly bool // Only create new issues, don't update existing
	MapConfig  *MappingConfig
}

// PullFromGitHub imports issues from GitHub into the local store.
func PullFromGitHub(ctx context.Context, store storage.Storage, client *Client, opts PullOptions) (*PullStats, error) {
	stats := &PullStats{}

	if opts.MapConfig == nil {
		opts.MapConfig = DefaultMappingConfig()
	}

	// Get last sync time for incremental sync
	var since *time.Time
	lastSyncStr, _ := store.GetConfig(ctx, "github.last_sync")
	if lastSyncStr != "" {
		if t, err := time.Parse(time.RFC3339, lastSyncStr); err == nil {
			since = &t
			stats.Incremental = true
			stats.SyncedSince = lastSyncStr
		}
	}

	// Fetch issues from GitHub
	state := opts.State
	if state == "" {
		state = "all"
	}

	issues, err := client.ListIssues(ctx, state, since)
	if err != nil {
		return stats, fmt.Errorf("failed to fetch issues from GitHub: %w", err)
	}

	if opts.DryRun {
		stats.Created = len(issues)
		return stats, nil
	}

	// Get existing issues for matching
	existingIssues, err := store.SearchIssues(ctx, "", types.IssueFilter{IncludeTombstones: true})
	if err != nil {
		return stats, fmt.Errorf("failed to get existing issues: %w", err)
	}

	// Build lookup maps
	externalRefMap := make(map[string]*types.Issue)
	for _, issue := range existingIssues {
		if issue.ExternalRef != nil && *issue.ExternalRef != "" {
			externalRefMap[*issue.ExternalRef] = issue
		}
	}

	// Get configured prefix
	prefix := opts.Prefix
	if prefix == "" {
		prefix, _ = store.GetConfig(ctx, "issue_prefix")
	}
	if prefix == "" {
		prefix = "bd"
	}

	// Convert and import issues
	var newIssues []*types.Issue
	var updatePairs []struct {
		existing *types.Issue
		ghIssue  *github.Issue
	}

	for _, ghIssue := range issues {
		externalRef := BuildExternalRef(client.Config.Owner, client.Config.Repo, ghIssue.GetNumber())

		// Check if issue already exists
		if existing, ok := externalRefMap[externalRef]; ok {
			// Check if GitHub version is newer
			ghUpdated := ghIssue.GetUpdatedAt().Time
			if ghUpdated.After(existing.UpdatedAt) {
				updatePairs = append(updatePairs, struct {
					existing *types.Issue
					ghIssue  *github.Issue
				}{existing, ghIssue})
			} else {
				stats.Skipped++
			}
			continue
		}

		// New issue
		conversion := IssueToBeads(ghIssue, client.Config, opts.MapConfig)
		issue := conversion.Issue.(*types.Issue)
		newIssues = append(newIssues, issue)
	}

	// Generate IDs for new issues
	if len(newIssues) > 0 {
		// Get existing IDs to avoid collisions
		usedIDs := make(map[string]bool)
		for _, issue := range existingIssues {
			usedIDs[issue.ID] = true
		}

		err = GenerateIssueIDs(newIssues, prefix, "github-import", IDGenerationOptions{
			BaseLength: 6,
			MaxLength:  8,
			UsedIDs:    usedIDs,
		})
		if err != nil {
			return stats, fmt.Errorf("failed to generate IDs: %w", err)
		}
	}

	// Import new issues in a transaction
	err = store.RunInTransaction(ctx, func(tx storage.Transaction) error {
		for _, issue := range newIssues {
			if err := tx.CreateIssue(ctx, issue, "github-import"); err != nil {
				return fmt.Errorf("failed to create issue %s: %w", issue.ID, err)
			}
			stats.Created++

			// Add labels
			for _, label := range issue.Labels {
				if err := tx.AddLabel(ctx, issue.ID, label, "github-import"); err != nil {
					// Non-fatal, continue
					continue
				}
			}
		}

		// Update existing issues
		for _, pair := range updatePairs {
			updates := BuildGitHubToLocalUpdates(pair.ghIssue, opts.MapConfig)
			if err := tx.UpdateIssue(ctx, pair.existing.ID, updates, "github-import"); err != nil {
				return fmt.Errorf("failed to update issue %s: %w", pair.existing.ID, err)
			}
			stats.Updated++
		}

		// Update last sync timestamp
		if err := tx.SetConfig(ctx, "github.last_sync", time.Now().UTC().Format(time.RFC3339)); err != nil {
			return fmt.Errorf("failed to update last_sync: %w", err)
		}

		return nil
	})

	if err != nil {
		return stats, err
	}

	return stats, nil
}

// PushToGitHub exports issues from the local store to GitHub.
func PushToGitHub(ctx context.Context, store storage.Storage, client *Client, opts PushOptions) (*PushStats, error) {
	stats := &PushStats{}

	if opts.MapConfig == nil {
		opts.MapConfig = DefaultMappingConfig()
	}

	// Get all local issues
	allIssues, err := store.SearchIssues(ctx, "", types.IssueFilter{})
	if err != nil {
		return stats, fmt.Errorf("failed to get issues: %w", err)
	}

	// Separate issues into new (no external_ref) and existing (has matching external_ref)
	var newIssues []*types.Issue
	var updateIssues []*types.Issue

	for _, issue := range allIssues {
		if issue.ExternalRef == nil || *issue.ExternalRef == "" {
			// No external ref - new issue to push
			newIssues = append(newIssues, issue)
			continue
		}

		// Check if external_ref matches this repo
		owner, repo, _, ok := ParseExternalRef(*issue.ExternalRef)
		if !ok {
			continue // Not a GitHub URL
		}
		if owner != client.Config.Owner || repo != client.Config.Repo {
			continue // Different repo
		}

		// This issue should be updated
		if !opts.CreateOnly {
			updateIssues = append(updateIssues, issue)
		}
	}

	if opts.DryRun {
		stats.Created = len(newIssues)
		stats.Updated = len(updateIssues)
		return stats, nil
	}

	// Push new issues
	for _, issue := range newIssues {
		// Get labels
		labels, _ := store.GetLabels(ctx, issue.ID)
		issue.Labels = labels

		req := BeadsToGitHubRequest(issue, opts.MapConfig)
		ghIssue, err := client.CreateIssue(ctx, req)
		if err != nil {
			stats.Errors++
			continue
		}

		// Update local issue with external_ref
		externalRef := BuildExternalRef(client.Config.Owner, client.Config.Repo, ghIssue.GetNumber())
		updates := map[string]interface{}{
			"external_ref": externalRef,
		}
		if err := store.UpdateIssue(ctx, issue.ID, updates, "github-push"); err != nil {
			// Non-fatal, issue was created on GitHub
		}

		stats.Created++
	}

	// Update existing issues
	for _, issue := range updateIssues {
		_, _, number, ok := ParseExternalRef(*issue.ExternalRef)
		if !ok {
			stats.Skipped++
			continue
		}

		// Get current GitHub issue to check timestamps
		ghIssue, err := client.GetIssue(ctx, number)
		if err != nil {
			stats.Errors++
			continue
		}

		// Only update if local is newer
		ghUpdated := ghIssue.GetUpdatedAt().Time
		if !issue.UpdatedAt.After(ghUpdated) {
			stats.Skipped++
			continue
		}

		// Get labels
		labels, _ := store.GetLabels(ctx, issue.ID)
		issue.Labels = labels

		req := BeadsToGitHubRequest(issue, opts.MapConfig)
		_, err = client.UpdateIssue(ctx, number, req)
		if err != nil {
			stats.Errors++
			continue
		}

		stats.Updated++
	}

	return stats, nil
}

// DetectConflicts finds issues that have been modified both locally and on GitHub.
func DetectConflicts(ctx context.Context, store storage.Storage, client *Client) ([]Conflict, error) {
	// Get last sync time
	lastSyncStr, _ := store.GetConfig(ctx, "github.last_sync")
	if lastSyncStr == "" {
		return nil, nil // No previous sync - no conflicts possible
	}

	lastSync, err := time.Parse(time.RFC3339, lastSyncStr)
	if err != nil {
		return nil, fmt.Errorf("invalid last_sync timestamp: %w", err)
	}

	// Get all local issues with GitHub refs updated since last sync
	allIssues, err := store.SearchIssues(ctx, "", types.IssueFilter{})
	if err != nil {
		return nil, err
	}

	var conflicts []Conflict

	for _, issue := range allIssues {
		if issue.ExternalRef == nil || !IsGitHubExternalRef(*issue.ExternalRef) {
			continue
		}

		// Check if local was updated since last sync
		if !issue.UpdatedAt.After(lastSync) {
			continue
		}

		// Parse external ref
		owner, repo, number, ok := ParseExternalRef(*issue.ExternalRef)
		if !ok || owner != client.Config.Owner || repo != client.Config.Repo {
			continue
		}

		// Fetch GitHub issue to check its timestamp
		ghIssue, err := client.GetIssue(ctx, number)
		if err != nil {
			// Can't fetch - treat as potential conflict
			conflicts = append(conflicts, Conflict{
				IssueID:           issue.ID,
				LocalUpdated:      issue.UpdatedAt,
				GitHubExternalRef: *issue.ExternalRef,
				GitHubNumber:      number,
			})
			continue
		}

		// Check if GitHub was also updated since last sync
		ghUpdated := ghIssue.GetUpdatedAt().Time
		if ghUpdated.After(lastSync) {
			conflicts = append(conflicts, Conflict{
				IssueID:           issue.ID,
				LocalUpdated:      issue.UpdatedAt,
				GitHubUpdated:     ghUpdated,
				GitHubExternalRef: *issue.ExternalRef,
				GitHubNumber:      number,
			})
		}
	}

	return conflicts, nil
}

// ResolveConflictsPreferLocal re-imports conflicting issues, keeping local version.
// This is a no-op since local is already in place, but we record the decision.
func ResolveConflictsPreferLocal(_ context.Context, conflicts []Conflict) error {
	// Nothing to do - local version is already in place
	// Push will overwrite GitHub
	_ = conflicts
	return nil
}

// ResolveConflictsPreferGitHub re-imports conflicting issues from GitHub.
func ResolveConflictsPreferGitHub(ctx context.Context, store storage.Storage, client *Client, conflicts []Conflict, mapConfig *MappingConfig) error {
	if mapConfig == nil {
		mapConfig = DefaultMappingConfig()
	}

	for _, conflict := range conflicts {
		ghIssue, err := client.GetIssue(ctx, conflict.GitHubNumber)
		if err != nil {
			return fmt.Errorf("failed to fetch issue #%d: %w", conflict.GitHubNumber, err)
		}

		updates := BuildGitHubToLocalUpdates(ghIssue, mapConfig)
		if err := store.UpdateIssue(ctx, conflict.IssueID, updates, "github-conflict-resolution"); err != nil {
			return fmt.Errorf("failed to update issue %s: %w", conflict.IssueID, err)
		}
	}

	return nil
}

// ResolveConflictsByTimestamp resolves conflicts by keeping the newer version.
func ResolveConflictsByTimestamp(ctx context.Context, store storage.Storage, client *Client, conflicts []Conflict, mapConfig *MappingConfig) error {
	if mapConfig == nil {
		mapConfig = DefaultMappingConfig()
	}

	for _, conflict := range conflicts {
		// If GitHub is newer, update local
		if conflict.GitHubUpdated.After(conflict.LocalUpdated) {
			ghIssue, err := client.GetIssue(ctx, conflict.GitHubNumber)
			if err != nil {
				return fmt.Errorf("failed to fetch issue #%d: %w", conflict.GitHubNumber, err)
			}

			updates := BuildGitHubToLocalUpdates(ghIssue, mapConfig)
			if err := store.UpdateIssue(ctx, conflict.IssueID, updates, "github-conflict-resolution"); err != nil {
				return fmt.Errorf("failed to update issue %s: %w", conflict.IssueID, err)
			}
		}
		// If local is newer, no action needed - push will update GitHub
	}

	return nil
}
