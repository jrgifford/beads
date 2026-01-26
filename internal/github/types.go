// Package github provides client and data types for the GitHub Issues API.
//
// This package handles all interactions with GitHub's issue tracking system,
// including fetching, creating, and updating issues. It provides bidirectional
// mapping between GitHub's data model and Beads' internal types.
package github

import (
	"net/http"
	"time"
)

// API configuration constants.
const (
	// DefaultTimeout is the default HTTP request timeout.
	DefaultTimeout = 30 * time.Second

	// MaxRetries is the maximum number of retries for rate-limited requests.
	MaxRetries = 3

	// RetryDelay is the base delay between retries (exponential backoff: 1s, 2s, 4s).
	RetryDelay = time.Second

	// MaxPageSize is the maximum number of issues to fetch per page.
	MaxPageSize = 100
)

// Config holds GitHub integration configuration.
type Config struct {
	Owner string // Repository owner (user or organization)
	Repo  string // Repository name
	Token string // GitHub personal access token (PAT) or GITHUB_TOKEN
}

// Client provides methods to interact with the GitHub Issues API.
type Client struct {
	Config     *Config
	HTTPClient *http.Client
}

// SyncStats tracks statistics for a GitHub sync operation.
type SyncStats struct {
	Pulled    int `json:"pulled"`
	Pushed    int `json:"pushed"`
	Created   int `json:"created"`
	Updated   int `json:"updated"`
	Skipped   int `json:"skipped"`
	Errors    int `json:"errors"`
	Conflicts int `json:"conflicts"`
}

// SyncResult represents the result of a GitHub sync operation.
type SyncResult struct {
	Success  bool      `json:"success"`
	Stats    SyncStats `json:"stats"`
	LastSync string    `json:"last_sync,omitempty"`
	Error    string    `json:"error,omitempty"`
	Warnings []string  `json:"warnings,omitempty"`
}

// PullStats tracks pull operation statistics.
type PullStats struct {
	Created     int
	Updated     int
	Skipped     int
	Incremental bool   // Whether this was an incremental sync
	SyncedSince string // Timestamp we synced since (if incremental)
}

// PushStats tracks push operation statistics.
type PushStats struct {
	Created int
	Updated int
	Skipped int
	Errors  int
}

// Conflict represents a conflict between local and GitHub versions.
// A conflict occurs when both the local and GitHub versions have been modified
// since the last sync.
type Conflict struct {
	IssueID           string    // Beads issue ID
	LocalUpdated      time.Time // When the local version was last modified
	GitHubUpdated     time.Time // When the GitHub version was last modified
	GitHubExternalRef string    // URL to the GitHub issue
	GitHubNumber      int       // GitHub issue number
}

// IssueConversion holds the result of converting a GitHub issue to Beads.
// It includes the issue and any dependencies that should be created.
type IssueConversion struct {
	Issue        interface{} // *types.Issue - avoiding circular import
	Dependencies []DependencyInfo
}

// DependencyInfo represents a dependency to be created after issue import.
// Stored separately since we need all issues imported before linking dependencies.
type DependencyInfo struct {
	FromGitHubNumber int    // GitHub issue number of the dependent issue
	ToGitHubNumber   int    // GitHub issue number of the dependency target
	Type             string // Beads dependency type (blocks, related)
}

// MappingConfig holds configurable mappings between GitHub and Beads.
// All maps use lowercase keys for case-insensitive matching.
type MappingConfig struct {
	// PriorityLabels maps label names to Beads priority (0-4).
	// Key is lowercase label name (e.g., "p0", "critical"), value is Beads priority.
	PriorityLabels map[string]int

	// StateMap maps GitHub issue state to Beads status.
	// Key is "open" or "closed", value is Beads status string.
	StateMap map[string]string

	// LabelTypeMap maps GitHub label names to Beads issue types.
	// Key is lowercase label name, value is Beads issue type.
	LabelTypeMap map[string]string
}
