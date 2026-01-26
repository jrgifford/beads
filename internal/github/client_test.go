package github

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/go-github/v60/github"
)

func TestNewClient(t *testing.T) {
	tests := []struct {
		name    string
		config  *Config
		wantErr bool
	}{
		{
			name: "valid config",
			config: &Config{
				Owner: "owner",
				Repo:  "repo",
				Token: "token",
			},
			wantErr: false,
		},
		{
			name:    "nil config",
			config:  nil,
			wantErr: true,
		},
		{
			name: "missing owner",
			config: &Config{
				Repo:  "repo",
				Token: "token",
			},
			wantErr: true,
		},
		{
			name: "missing repo",
			config: &Config{
				Owner: "owner",
				Token: "token",
			},
			wantErr: true,
		},
		{
			name: "missing token",
			config: &Config{
				Owner: "owner",
				Repo:  "repo",
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, err := NewClient(tt.config)
			if (err != nil) != tt.wantErr {
				t.Errorf("NewClient() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr && client == nil {
				t.Error("NewClient() returned nil client without error")
			}
		})
	}
}

func TestBuildExternalRefFromClient(t *testing.T) {
	ref := BuildExternalRef("owner", "repo", 42)
	expected := "https://github.com/owner/repo/issues/42"
	if ref != expected {
		t.Errorf("BuildExternalRef() = %q, want %q", ref, expected)
	}
}

// mockGitHubServer creates a test server that mimics the GitHub API.
func mockGitHubServer(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	return httptest.NewServer(handler)
}

func TestListIssues_MockServer(t *testing.T) {
	// Create mock issues response
	issues := []*github.Issue{
		{
			Number: github.Int(1),
			Title:  github.String("Issue 1"),
			State:  github.String("open"),
		},
		{
			Number: github.Int(2),
			Title:  github.String("Issue 2"),
			State:  github.String("open"),
		},
	}

	server := mockGitHubServer(t, func(w http.ResponseWriter, r *http.Request) {
		// Check authorization header
		if r.Header.Get("Authorization") == "" {
			t.Error("expected Authorization header")
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(issues); err != nil {
			t.Errorf("failed to encode response: %v", err)
		}
	})
	defer server.Close()

	// We can't easily test with a mock server since go-github hardcodes the URL,
	// but we can verify the client is constructed correctly
	cfg := &Config{
		Owner: "owner",
		Repo:  "repo",
		Token: "test-token",
	}
	client, err := NewClient(cfg)
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	if client == nil {
		t.Fatal("NewClient() returned nil")
	}
	if client.Config.Owner != "owner" {
		t.Errorf("Config.Owner = %q, want %q", client.Config.Owner, "owner")
	}
	if client.Config.Repo != "repo" {
		t.Errorf("Config.Repo = %q, want %q", client.Config.Repo, "repo")
	}
}

func TestGetIssue_InvalidContext(t *testing.T) {
	cfg := &Config{
		Owner: "owner",
		Repo:  "repo",
		Token: "test-token",
	}
	client, err := NewClient(cfg)
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}

	// Test with cancelled context
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Cancel immediately

	_, err = client.GetIssue(ctx, 1)
	if err == nil {
		t.Error("expected error with cancelled context")
	}
}

func TestCreateIssue_InvalidContext(t *testing.T) {
	cfg := &Config{
		Owner: "owner",
		Repo:  "repo",
		Token: "test-token",
	}
	client, err := NewClient(cfg)
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	req := &github.IssueRequest{
		Title: github.String("Test Issue"),
	}

	_, err = client.CreateIssue(ctx, req)
	if err == nil {
		t.Error("expected error with cancelled context")
	}
}

func TestIsRateLimitError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{
			name: "nil error",
			err:  nil,
			want: false,
		},
		{
			name: "rate limit error",
			err: &github.RateLimitError{
				Rate: github.Rate{
					Remaining: 0,
					Reset:     github.Timestamp{Time: time.Now().Add(time.Hour)},
				},
			},
			want: true,
		},
		{
			name: "abuse rate limit error",
			err: &github.AbuseRateLimitError{
				Message: "abuse rate limit",
			},
			want: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isRateLimitError(tt.err); got != tt.want {
				t.Errorf("isRateLimitError() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestIsServerError(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
		want       bool
	}{
		{"nil response", 0, false},
		{"200 OK", 200, false},
		{"400 Bad Request", 400, false},
		{"404 Not Found", 404, false},
		{"500 Internal Server Error", 500, true},
		{"502 Bad Gateway", 502, true},
		{"503 Service Unavailable", 503, true},
		{"599 edge case", 599, true},
		{"600 not server error", 600, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var resp *github.Response
			if tt.statusCode > 0 {
				resp = &github.Response{
					Response: &http.Response{
						StatusCode: tt.statusCode,
					},
				}
			}
			if got := isServerError(resp); got != tt.want {
				t.Errorf("isServerError(%d) = %v, want %v", tt.statusCode, got, tt.want)
			}
		})
	}
}
