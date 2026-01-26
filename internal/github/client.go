package github

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/google/go-github/v60/github"
	"golang.org/x/oauth2"
)

// NewClient creates a new GitHub client with the given configuration.
func NewClient(config *Config) (*Client, error) {
	if config == nil {
		return nil, fmt.Errorf("config is required")
	}
	if config.Owner == "" {
		return nil, fmt.Errorf("owner is required")
	}
	if config.Repo == "" {
		return nil, fmt.Errorf("repo is required")
	}
	if config.Token == "" {
		return nil, fmt.Errorf("token is required")
	}

	return &Client{
		Config: config,
		HTTPClient: &http.Client{
			Timeout: DefaultTimeout,
		},
	}, nil
}

// getGitHubClient creates an authenticated github.Client.
func (c *Client) getGitHubClient(ctx context.Context) *github.Client {
	ts := oauth2.StaticTokenSource(
		&oauth2.Token{AccessToken: c.Config.Token},
	)
	tc := oauth2.NewClient(ctx, ts)
	tc.Timeout = DefaultTimeout
	return github.NewClient(tc)
}

// ListIssues retrieves issues from GitHub with optional state filter and since timestamp.
// state can be: "open", "closed", or "all".
// since filters to issues updated since the given time (for incremental sync).
func (c *Client) ListIssues(ctx context.Context, state string, since *time.Time) ([]*github.Issue, error) {
	client := c.getGitHubClient(ctx)

	opts := &github.IssueListByRepoOptions{
		State:     state,
		Sort:      "updated",
		Direction: "asc",
		ListOptions: github.ListOptions{
			PerPage: MaxPageSize,
		},
	}
	if since != nil {
		opts.Since = *since
	}

	var allIssues []*github.Issue
	var lastErr error

	for attempt := 0; attempt <= MaxRetries; attempt++ {
		if attempt > 0 {
			delay := RetryDelay * time.Duration(1<<(attempt-1))
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(delay):
			}
		}

		allIssues = nil // Reset on retry
		opts.Page = 0

		for {
			issues, resp, err := client.Issues.ListByRepo(ctx, c.Config.Owner, c.Config.Repo, opts)
			if err != nil {
				if isRateLimitError(err) || isServerError(resp) {
					lastErr = err
					break // Retry from beginning
				}
				return nil, fmt.Errorf("failed to list issues: %w", err)
			}

			// Filter out pull requests (GitHub API returns them as issues)
			for _, issue := range issues {
				if issue.PullRequestLinks == nil {
					allIssues = append(allIssues, issue)
				}
			}

			if resp.NextPage == 0 {
				return allIssues, nil
			}
			opts.Page = resp.NextPage
		}
	}

	if lastErr != nil {
		return nil, fmt.Errorf("max retries (%d) exceeded: %w", MaxRetries+1, lastErr)
	}
	return allIssues, nil
}

// GetIssue retrieves a single issue by number.
func (c *Client) GetIssue(ctx context.Context, number int) (*github.Issue, error) {
	client := c.getGitHubClient(ctx)

	var lastErr error
	for attempt := 0; attempt <= MaxRetries; attempt++ {
		if attempt > 0 {
			delay := RetryDelay * time.Duration(1<<(attempt-1))
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(delay):
			}
		}

		issue, resp, err := client.Issues.Get(ctx, c.Config.Owner, c.Config.Repo, number)
		if err != nil {
			if isRateLimitError(err) || isServerError(resp) {
				lastErr = err
				continue
			}
			return nil, fmt.Errorf("failed to get issue #%d: %w", number, err)
		}
		return issue, nil
	}

	return nil, fmt.Errorf("max retries (%d) exceeded: %w", MaxRetries+1, lastErr)
}

// CreateIssue creates a new issue on GitHub.
func (c *Client) CreateIssue(ctx context.Context, req *github.IssueRequest) (*github.Issue, error) {
	client := c.getGitHubClient(ctx)

	var lastErr error
	for attempt := 0; attempt <= MaxRetries; attempt++ {
		if attempt > 0 {
			delay := RetryDelay * time.Duration(1<<(attempt-1))
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(delay):
			}
		}

		issue, resp, err := client.Issues.Create(ctx, c.Config.Owner, c.Config.Repo, req)
		if err != nil {
			if isRateLimitError(err) || isServerError(resp) {
				lastErr = err
				continue
			}
			return nil, fmt.Errorf("failed to create issue: %w", err)
		}
		return issue, nil
	}

	return nil, fmt.Errorf("max retries (%d) exceeded: %w", MaxRetries+1, lastErr)
}

// UpdateIssue updates an existing issue on GitHub.
func (c *Client) UpdateIssue(ctx context.Context, number int, req *github.IssueRequest) (*github.Issue, error) {
	client := c.getGitHubClient(ctx)

	var lastErr error
	for attempt := 0; attempt <= MaxRetries; attempt++ {
		if attempt > 0 {
			delay := RetryDelay * time.Duration(1<<(attempt-1))
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(delay):
			}
		}

		issue, resp, err := client.Issues.Edit(ctx, c.Config.Owner, c.Config.Repo, number, req)
		if err != nil {
			if isRateLimitError(err) || isServerError(resp) {
				lastErr = err
				continue
			}
			return nil, fmt.Errorf("failed to update issue #%d: %w", number, err)
		}
		return issue, nil
	}

	return nil, fmt.Errorf("max retries (%d) exceeded: %w", MaxRetries+1, lastErr)
}

// ListComments retrieves all comments for an issue.
func (c *Client) ListComments(ctx context.Context, number int) ([]*github.IssueComment, error) {
	client := c.getGitHubClient(ctx)

	opts := &github.IssueListCommentsOptions{
		Sort:      github.String("created"),
		Direction: github.String("asc"),
		ListOptions: github.ListOptions{
			PerPage: MaxPageSize,
		},
	}

	var allComments []*github.IssueComment
	var lastErr error

	for attempt := 0; attempt <= MaxRetries; attempt++ {
		if attempt > 0 {
			delay := RetryDelay * time.Duration(1<<(attempt-1))
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(delay):
			}
		}

		allComments = nil // Reset on retry
		opts.Page = 0

		for {
			comments, resp, err := client.Issues.ListComments(ctx, c.Config.Owner, c.Config.Repo, number, opts)
			if err != nil {
				if isRateLimitError(err) || isServerError(resp) {
					lastErr = err
					break // Retry from beginning
				}
				return nil, fmt.Errorf("failed to list comments for issue #%d: %w", number, err)
			}

			allComments = append(allComments, comments...)

			if resp.NextPage == 0 {
				return allComments, nil
			}
			opts.Page = resp.NextPage
		}
	}

	if lastErr != nil {
		return nil, fmt.Errorf("max retries (%d) exceeded: %w", MaxRetries+1, lastErr)
	}
	return allComments, nil
}

// CreateComment creates a new comment on an issue.
func (c *Client) CreateComment(ctx context.Context, number int, body string) (*github.IssueComment, error) {
	client := c.getGitHubClient(ctx)

	comment := &github.IssueComment{
		Body: github.String(body),
	}

	var lastErr error
	for attempt := 0; attempt <= MaxRetries; attempt++ {
		if attempt > 0 {
			delay := RetryDelay * time.Duration(1<<(attempt-1))
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(delay):
			}
		}

		created, resp, err := client.Issues.CreateComment(ctx, c.Config.Owner, c.Config.Repo, number, comment)
		if err != nil {
			if isRateLimitError(err) || isServerError(resp) {
				lastErr = err
				continue
			}
			return nil, fmt.Errorf("failed to create comment on issue #%d: %w", number, err)
		}
		return created, nil
	}

	return nil, fmt.Errorf("max retries (%d) exceeded: %w", MaxRetries+1, lastErr)
}

// isRateLimitError checks if the error is a rate limit error.
func isRateLimitError(err error) bool {
	if err == nil {
		return false
	}
	_, ok := err.(*github.RateLimitError)
	if ok {
		return true
	}
	_, ok = err.(*github.AbuseRateLimitError)
	return ok
}

// isServerError checks if the response indicates a server error (5xx).
func isServerError(resp *github.Response) bool {
	if resp == nil {
		return false
	}
	return resp.StatusCode >= 500 && resp.StatusCode < 600
}

// BuildExternalRef creates a GitHub issue URL from owner, repo, and number.
func BuildExternalRef(owner, repo string, number int) string {
	return fmt.Sprintf("https://github.com/%s/%s/issues/%d", owner, repo, number)
}
