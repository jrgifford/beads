package github

import (
	"testing"

	"github.com/google/go-github/v60/github"
	"github.com/steveyegge/beads/internal/types"
)

func TestDefaultMappingConfig(t *testing.T) {
	config := DefaultMappingConfig()

	// Check priority labels
	if config.PriorityLabels["p0"] != 0 {
		t.Errorf("expected p0 = 0, got %d", config.PriorityLabels["p0"])
	}
	if config.PriorityLabels["critical"] != 0 {
		t.Errorf("expected critical = 0, got %d", config.PriorityLabels["critical"])
	}
	if config.PriorityLabels["p1"] != 1 {
		t.Errorf("expected p1 = 1, got %d", config.PriorityLabels["p1"])
	}

	// Check state map
	if config.StateMap["open"] != "open" {
		t.Errorf("expected open -> open, got %s", config.StateMap["open"])
	}
	if config.StateMap["closed"] != "closed" {
		t.Errorf("expected closed -> closed, got %s", config.StateMap["closed"])
	}

	// Check label type map
	if config.LabelTypeMap["bug"] != "bug" {
		t.Errorf("expected bug -> bug, got %s", config.LabelTypeMap["bug"])
	}
	if config.LabelTypeMap["enhancement"] != "feature" {
		t.Errorf("expected enhancement -> feature, got %s", config.LabelTypeMap["enhancement"])
	}
}

func TestParseExternalRef(t *testing.T) {
	tests := []struct {
		name       string
		ref        string
		wantOwner  string
		wantRepo   string
		wantNumber int
		wantOK     bool
	}{
		{
			name:       "valid GitHub issue URL",
			ref:        "https://github.com/owner/repo/issues/42",
			wantOwner:  "owner",
			wantRepo:   "repo",
			wantNumber: 42,
			wantOK:     true,
		},
		{
			name:       "valid URL with long number",
			ref:        "https://github.com/myorg/myproject/issues/12345",
			wantOwner:  "myorg",
			wantRepo:   "myproject",
			wantNumber: 12345,
			wantOK:     true,
		},
		{
			name:       "HTTP scheme",
			ref:        "http://github.com/owner/repo/issues/1",
			wantOwner:  "owner",
			wantRepo:   "repo",
			wantNumber: 1,
			wantOK:     true,
		},
		{
			name:   "not a GitHub URL",
			ref:    "https://gitlab.com/owner/repo/issues/42",
			wantOK: false,
		},
		{
			name:   "pull request URL (not issue)",
			ref:    "https://github.com/owner/repo/pull/42",
			wantOK: false,
		},
		{
			name:   "missing issue number",
			ref:    "https://github.com/owner/repo/issues/",
			wantOK: false,
		},
		{
			name:   "invalid number",
			ref:    "https://github.com/owner/repo/issues/abc",
			wantOK: false,
		},
		{
			name:   "empty string",
			ref:    "",
			wantOK: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			owner, repo, number, ok := ParseExternalRef(tt.ref)
			if ok != tt.wantOK {
				t.Errorf("ParseExternalRef(%q) ok = %v, want %v", tt.ref, ok, tt.wantOK)
				return
			}
			if !tt.wantOK {
				return
			}
			if owner != tt.wantOwner {
				t.Errorf("owner = %q, want %q", owner, tt.wantOwner)
			}
			if repo != tt.wantRepo {
				t.Errorf("repo = %q, want %q", repo, tt.wantRepo)
			}
			if number != tt.wantNumber {
				t.Errorf("number = %d, want %d", number, tt.wantNumber)
			}
		})
	}
}

func TestIsGitHubExternalRef(t *testing.T) {
	tests := []struct {
		ref  string
		want bool
	}{
		{"https://github.com/owner/repo/issues/42", true},
		{"http://github.com/owner/repo/issues/1", true},
		{"https://gitlab.com/owner/repo/issues/42", false},
		{"https://github.com/owner/repo/pull/42", false},
		{"https://jira.atlassian.net/browse/PROJ-123", false},
		{"", false},
	}

	for _, tt := range tests {
		t.Run(tt.ref, func(t *testing.T) {
			if got := IsGitHubExternalRef(tt.ref); got != tt.want {
				t.Errorf("IsGitHubExternalRef(%q) = %v, want %v", tt.ref, got, tt.want)
			}
		})
	}
}

func TestBuildExternalRef(t *testing.T) {
	ref := BuildExternalRef("owner", "repo", 42)
	expected := "https://github.com/owner/repo/issues/42"
	if ref != expected {
		t.Errorf("BuildExternalRef = %q, want %q", ref, expected)
	}
}

func TestExtractDependencies(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		fromNumber int
		wantCount  int
		wantTypes  []string
	}{
		{
			name:       "depends on",
			body:       "This issue depends on #42",
			fromNumber: 1,
			wantCount:  1,
			wantTypes:  []string{"blocks"},
		},
		{
			name:       "blocked by",
			body:       "Blocked by #42",
			fromNumber: 1,
			wantCount:  1,
			wantTypes:  []string{"blocks"},
		},
		{
			name:       "blocks",
			body:       "This blocks #42",
			fromNumber: 1,
			wantCount:  1,
			wantTypes:  []string{"blocks"},
		},
		{
			name:       "related to",
			body:       "Related to #42",
			fromNumber: 1,
			wantCount:  1,
			wantTypes:  []string{"related"},
		},
		{
			name:       "multiple dependencies",
			body:       "Depends on #10. Depends on #20. Related to #30.",
			fromNumber: 1,
			wantCount:  3,
		},
		{
			name:       "self reference ignored",
			body:       "Depends on #42",
			fromNumber: 42,
			wantCount:  0,
		},
		{
			name:       "empty body",
			body:       "",
			fromNumber: 1,
			wantCount:  0,
		},
		{
			name:       "no dependencies",
			body:       "This is a normal issue with no dependencies",
			fromNumber: 1,
			wantCount:  0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			deps := ExtractDependencies(tt.body, tt.fromNumber)
			if len(deps) != tt.wantCount {
				t.Errorf("got %d dependencies, want %d", len(deps), tt.wantCount)
			}
			if tt.wantTypes != nil && len(deps) > 0 {
				for i, wantType := range tt.wantTypes {
					if i < len(deps) && deps[i].Type != wantType {
						t.Errorf("dep[%d].Type = %q, want %q", i, deps[i].Type, wantType)
					}
				}
			}
		})
	}
}

func TestIssueToBeads(t *testing.T) {
	cfg := &Config{Owner: "testowner", Repo: "testrepo"}
	mapConfig := DefaultMappingConfig()

	title := "Test Issue"
	body := "Test body"
	state := "open"
	number := 42
	login := "testuser"

	ghIssue := &github.Issue{
		Title:  &title,
		Body:   &body,
		State:  &state,
		Number: &number,
		Assignee: &github.User{
			Login: &login,
		},
		Labels: []*github.Label{
			{Name: github.String("bug")},
			{Name: github.String("P1")},
			{Name: github.String("team-backend")},
		},
	}

	conversion := IssueToBeads(ghIssue, cfg, mapConfig)
	issue := conversion.Issue.(*types.Issue)

	if issue.Title != title {
		t.Errorf("Title = %q, want %q", issue.Title, title)
	}
	if issue.Description != body {
		t.Errorf("Description = %q, want %q", issue.Description, body)
	}
	if issue.Status != types.StatusOpen {
		t.Errorf("Status = %q, want %q", issue.Status, types.StatusOpen)
	}
	if issue.Assignee != login {
		t.Errorf("Assignee = %q, want %q", issue.Assignee, login)
	}
	if issue.IssueType != types.TypeBug {
		t.Errorf("IssueType = %q, want %q", issue.IssueType, types.TypeBug)
	}
	if issue.Priority != 1 {
		t.Errorf("Priority = %d, want 1", issue.Priority)
	}
	if issue.SourceSystem != "github" {
		t.Errorf("SourceSystem = %q, want %q", issue.SourceSystem, "github")
	}

	// Check that regular labels are preserved but priority/type labels are filtered
	if len(issue.Labels) != 1 || issue.Labels[0] != "team-backend" {
		t.Errorf("Labels = %v, want [team-backend]", issue.Labels)
	}

	// Check external_ref
	expectedRef := "https://github.com/testowner/testrepo/issues/42"
	if issue.ExternalRef == nil || *issue.ExternalRef != expectedRef {
		t.Errorf("ExternalRef = %v, want %q", issue.ExternalRef, expectedRef)
	}
}

func TestBeadsToGitHubRequest(t *testing.T) {
	mapConfig := DefaultMappingConfig()

	issue := &types.Issue{
		Title:       "Test Issue",
		Description: "Test description",
		Status:      types.StatusOpen,
		Priority:    1,
		IssueType:   types.TypeBug,
		Assignee:    "testuser",
		Labels:      []string{"team-backend", "urgent"},
	}

	req := BeadsToGitHubRequest(issue, mapConfig)

	if req.GetTitle() != issue.Title {
		t.Errorf("Title = %q, want %q", req.GetTitle(), issue.Title)
	}
	if req.GetBody() != issue.Description {
		t.Errorf("Body = %q, want %q", req.GetBody(), issue.Description)
	}
	if req.GetState() != "open" {
		t.Errorf("State = %q, want open", req.GetState())
	}
	if req.GetAssignee() != issue.Assignee {
		t.Errorf("Assignee = %q, want %q", req.GetAssignee(), issue.Assignee)
	}

	// Check labels include priority, type, and existing labels
	labels := *req.Labels
	hasP1 := false
	hasBug := false
	hasTeamBackend := false
	hasUrgent := false
	for _, l := range labels {
		switch l {
		case "P1":
			hasP1 = true
		case "bug":
			hasBug = true
		case "team-backend":
			hasTeamBackend = true
		case "urgent":
			hasUrgent = true
		}
	}

	if !hasP1 {
		t.Error("expected P1 label")
	}
	if !hasBug {
		t.Error("expected bug label")
	}
	if !hasTeamBackend {
		t.Error("expected team-backend label")
	}
	if !hasUrgent {
		t.Error("expected urgent label")
	}
}

func TestClosedIssueMapping(t *testing.T) {
	cfg := &Config{Owner: "owner", Repo: "repo"}
	mapConfig := DefaultMappingConfig()

	title := "Closed Issue"
	body := "This is closed"
	state := "closed"
	number := 1

	ghIssue := &github.Issue{
		Title:  &title,
		Body:   &body,
		State:  &state,
		Number: &number,
	}

	conversion := IssueToBeads(ghIssue, cfg, mapConfig)
	issue := conversion.Issue.(*types.Issue)

	if issue.Status != types.StatusClosed {
		t.Errorf("Status = %q, want %q", issue.Status, types.StatusClosed)
	}
}
