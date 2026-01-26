package github

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/google/go-github/v60/github"
	"github.com/steveyegge/beads/internal/idgen"
	"github.com/steveyegge/beads/internal/types"
)

// IDGenerationOptions configures GitHub hash ID generation.
type IDGenerationOptions struct {
	BaseLength int             // Starting hash length (3-8)
	MaxLength  int             // Maximum hash length (3-8)
	UsedIDs    map[string]bool // Pre-populated set to avoid collisions (e.g., DB IDs)
}

// DefaultMappingConfig returns sensible default mappings for GitHub.
func DefaultMappingConfig() *MappingConfig {
	return &MappingConfig{
		// Priority label patterns (lowercase) -> Beads priority
		// Beads priority: 0=critical, 1=high, 2=medium, 3=low, 4=backlog
		PriorityLabels: map[string]int{
			"p0":       0,
			"critical": 0,
			"urgent":   0,
			"p1":       1,
			"high":     1,
			"p2":       2,
			"medium":   2,
			"p3":       3,
			"low":      3,
			"p4":       4,
			"backlog":  4,
		},
		// GitHub state -> Beads status
		StateMap: map[string]string{
			"open":   "open",
			"closed": "closed",
		},
		// Label patterns for issue type inference
		LabelTypeMap: map[string]string{
			"bug":         "bug",
			"defect":      "bug",
			"feature":     "feature",
			"enhancement": "feature",
			"epic":        "epic",
			"chore":       "chore",
			"maintenance": "chore",
			"task":        "task",
		},
	}
}

// ConfigLoader is an interface for loading configuration values.
// This allows the mapping package to be decoupled from the storage layer.
type ConfigLoader interface {
	GetAllConfig() (map[string]string, error)
}

// LoadMappingConfig loads mapping configuration from a config loader.
// Config keys follow the pattern: github.<category>_map.<key> = <value>
func LoadMappingConfig(loader ConfigLoader) *MappingConfig {
	config := DefaultMappingConfig()

	if loader == nil {
		return config
	}

	allConfig, err := loader.GetAllConfig()
	if err != nil {
		return config
	}

	for key, value := range allConfig {
		// Parse priority label mappings: github.priority_labels.<label>
		if strings.HasPrefix(key, "github.priority_labels.") {
			labelKey := strings.ToLower(strings.TrimPrefix(key, "github.priority_labels."))
			if priority, err := strconv.Atoi(value); err == nil {
				config.PriorityLabels[labelKey] = priority
			}
		}

		// Parse state mappings: github.state_map.<state>
		if strings.HasPrefix(key, "github.state_map.") {
			stateKey := strings.ToLower(strings.TrimPrefix(key, "github.state_map."))
			config.StateMap[stateKey] = value
		}

		// Parse label-to-type mappings: github.label_type_map.<label>
		if strings.HasPrefix(key, "github.label_type_map.") {
			labelKey := strings.ToLower(strings.TrimPrefix(key, "github.label_type_map."))
			config.LabelTypeMap[labelKey] = value
		}
	}

	return config
}

// IssueToBeads converts a GitHub issue to a Beads issue.
func IssueToBeads(gh *github.Issue, cfg *Config, mapConfig *MappingConfig) *IssueConversion {
	if mapConfig == nil {
		mapConfig = DefaultMappingConfig()
	}

	createdAt := gh.GetCreatedAt().Time
	updatedAt := gh.GetUpdatedAt().Time

	issue := &types.Issue{
		Title:        gh.GetTitle(),
		Description:  gh.GetBody(),
		CreatedAt:    createdAt,
		UpdatedAt:    updatedAt,
		SourceSystem: "github",
	}

	// Map state to status
	state := strings.ToLower(gh.GetState())
	if statusStr, ok := mapConfig.StateMap[state]; ok {
		issue.Status = parseBeadsStatus(statusStr)
	} else {
		issue.Status = types.StatusOpen
	}

	// Set closed_at if issue is closed
	if state == "closed" && gh.ClosedAt != nil {
		closedAt := gh.GetClosedAt().Time
		issue.ClosedAt = &closedAt
	}

	// Extract priority and issue type from labels
	issue.Priority = 2 // Default to medium
	issue.IssueType = types.TypeTask

	var labelNames []string
	if gh.Labels != nil {
		for _, label := range gh.Labels {
			labelName := label.GetName()
			labelLower := strings.ToLower(labelName)

			// Check for priority labels
			if priority, ok := mapConfig.PriorityLabels[labelLower]; ok {
				issue.Priority = priority
				continue // Don't include priority labels in the labels list
			}

			// Check for issue type labels
			if issueType, ok := mapConfig.LabelTypeMap[labelLower]; ok {
				issue.IssueType = parseIssueType(issueType)
				continue // Don't include type labels in the labels list
			}

			// Regular label
			labelNames = append(labelNames, labelName)
		}
	}
	issue.Labels = labelNames

	// Map assignee (first assignee if multiple)
	if gh.Assignee != nil {
		issue.Assignee = gh.Assignee.GetLogin()
	} else if gh.Assignees != nil && len(gh.Assignees) > 0 {
		issue.Assignee = gh.Assignees[0].GetLogin()
	}

	// Set external_ref
	externalRef := BuildExternalRef(cfg.Owner, cfg.Repo, gh.GetNumber())
	issue.ExternalRef = &externalRef

	// Extract dependencies from body (e.g., "Depends on #123", "Blocked by #456")
	deps := ExtractDependencies(gh.GetBody(), gh.GetNumber())

	return &IssueConversion{
		Issue:        issue,
		Dependencies: deps,
	}
}

// BeadsToGitHubRequest converts a Beads issue to a GitHub IssueRequest.
func BeadsToGitHubRequest(issue *types.Issue, mapConfig *MappingConfig) *github.IssueRequest {
	if mapConfig == nil {
		mapConfig = DefaultMappingConfig()
	}

	req := &github.IssueRequest{
		Title: github.String(issue.Title),
		Body:  github.String(issue.Description),
	}

	// Map status to state
	switch issue.Status {
	case types.StatusClosed:
		req.State = github.String("closed")
	default:
		req.State = github.String("open")
	}

	// Build labels list
	var labels []string

	// Add priority label
	priorityLabel := priorityToLabel(issue.Priority)
	if priorityLabel != "" {
		labels = append(labels, priorityLabel)
	}

	// Add issue type label
	typeLabel := issueTypeToLabel(issue.IssueType)
	if typeLabel != "" {
		labels = append(labels, typeLabel)
	}

	// Add existing labels
	labels = append(labels, issue.Labels...)

	if len(labels) > 0 {
		req.Labels = &labels
	}

	// Map assignee
	if issue.Assignee != "" {
		req.Assignee = github.String(issue.Assignee)
	}

	return req
}

// ExtractDependencies parses issue body for dependency references.
// Looks for patterns like "Depends on #123", "Blocked by #456", "Related to #789".
func ExtractDependencies(body string, fromNumber int) []DependencyInfo {
	if body == "" {
		return nil
	}

	var deps []DependencyInfo

	// Pattern for "Depends on #N", "Blocked by #N", "Blocks #N", "Related to #N"
	patterns := []struct {
		re      *regexp.Regexp
		depType string
	}{
		{regexp.MustCompile(`(?i)(?:depends\s+on|blocked\s+by)\s+#(\d+)`), "blocks"},
		{regexp.MustCompile(`(?i)blocks\s+#(\d+)`), "blocks"}, // Inverse: this blocks the other
		{regexp.MustCompile(`(?i)related\s+(?:to\s+)?#(\d+)`), "related"},
	}

	for _, p := range patterns {
		matches := p.re.FindAllStringSubmatch(body, -1)
		for _, match := range matches {
			if len(match) >= 2 {
				num, err := strconv.Atoi(match[1])
				if err != nil || num == fromNumber {
					continue // Skip self-references
				}

				dep := DependencyInfo{
					FromGitHubNumber: fromNumber,
					ToGitHubNumber:   num,
					Type:             p.depType,
				}

				// For "blocks #N", the current issue blocks the other, so swap direction
				if strings.Contains(strings.ToLower(match[0]), "blocks") && !strings.Contains(strings.ToLower(match[0]), "blocked") {
					dep.FromGitHubNumber = num
					dep.ToGitHubNumber = fromNumber
				}

				deps = append(deps, dep)
			}
		}
	}

	return deps
}

// ParseExternalRef extracts owner, repo, and issue number from a GitHub issue URL.
// Returns ok=false if the URL is not a valid GitHub issue URL.
func ParseExternalRef(ref string) (owner, repo string, number int, ok bool) {
	// Pattern: https://github.com/owner/repo/issues/123
	re := regexp.MustCompile(`^https?://github\.com/([^/]+)/([^/]+)/issues/(\d+)$`)
	matches := re.FindStringSubmatch(ref)
	if len(matches) != 4 {
		return "", "", 0, false
	}

	num, err := strconv.Atoi(matches[3])
	if err != nil {
		return "", "", 0, false
	}

	return matches[1], matches[2], num, true
}

// IsGitHubExternalRef checks if an external_ref URL is a GitHub issue URL.
func IsGitHubExternalRef(externalRef string) bool {
	return strings.Contains(externalRef, "github.com/") && strings.Contains(externalRef, "/issues/")
}

// GenerateIssueIDs generates unique hash-based IDs for issues that don't have one.
func GenerateIssueIDs(issues []*types.Issue, prefix, creator string, opts IDGenerationOptions) error {
	usedIDs := opts.UsedIDs
	if usedIDs == nil {
		usedIDs = make(map[string]bool)
	}

	baseLength := opts.BaseLength
	if baseLength == 0 {
		baseLength = 6
	}
	maxLength := opts.MaxLength
	if maxLength == 0 {
		maxLength = 8
	}
	if baseLength < 3 {
		baseLength = 3
	}
	if maxLength > 8 {
		maxLength = 8
	}
	if baseLength > maxLength {
		baseLength = maxLength
	}

	// First pass: record existing IDs
	for _, issue := range issues {
		if issue.ID != "" {
			usedIDs[issue.ID] = true
		}
	}

	// Second pass: generate IDs for issues without one
	for _, issue := range issues {
		if issue.ID != "" {
			continue // Already has an ID
		}

		var generated bool
		for length := baseLength; length <= maxLength && !generated; length++ {
			for nonce := 0; nonce < 10; nonce++ {
				candidate := idgen.GenerateHashID(
					prefix,
					issue.Title,
					issue.Description,
					creator,
					issue.CreatedAt,
					length,
					nonce,
				)

				if !usedIDs[candidate] {
					issue.ID = candidate
					usedIDs[candidate] = true
					generated = true
					break
				}
			}
		}

		if !generated {
			return fmt.Errorf("failed to generate unique ID for issue '%s' after trying lengths %d-%d with 10 nonces each",
				issue.Title, baseLength, maxLength)
		}
	}

	return nil
}

// parseBeadsStatus converts a status string to types.Status.
func parseBeadsStatus(s string) types.Status {
	switch strings.ToLower(s) {
	case "open":
		return types.StatusOpen
	case "in_progress", "in-progress", "inprogress":
		return types.StatusInProgress
	case "blocked":
		return types.StatusBlocked
	case "closed":
		return types.StatusClosed
	default:
		return types.StatusOpen
	}
}

// parseIssueType converts an issue type string to types.IssueType.
func parseIssueType(s string) types.IssueType {
	switch strings.ToLower(s) {
	case "bug":
		return types.TypeBug
	case "feature":
		return types.TypeFeature
	case "task":
		return types.TypeTask
	case "epic":
		return types.TypeEpic
	case "chore":
		return types.TypeChore
	default:
		return types.TypeTask
	}
}

// priorityToLabel converts Beads priority to a GitHub label.
func priorityToLabel(priority int) string {
	switch priority {
	case 0:
		return "P0"
	case 1:
		return "P1"
	case 2:
		return "P2"
	case 3:
		return "P3"
	case 4:
		return "P4"
	default:
		return ""
	}
}

// issueTypeToLabel converts Beads issue type to a GitHub label.
func issueTypeToLabel(issueType types.IssueType) string {
	switch issueType {
	case types.TypeBug:
		return "bug"
	case types.TypeFeature:
		return "enhancement"
	case types.TypeEpic:
		return "epic"
	case types.TypeChore:
		return "chore"
	case types.TypeTask:
		return "" // Don't add a label for task (it's the default)
	default:
		return ""
	}
}

// BuildGitHubToLocalUpdates creates an updates map from a GitHub issue
// to apply to a local Beads issue. This is used when GitHub wins a conflict.
func BuildGitHubToLocalUpdates(gh *github.Issue, mapConfig *MappingConfig) map[string]interface{} {
	if mapConfig == nil {
		mapConfig = DefaultMappingConfig()
	}

	updates := make(map[string]interface{})

	updates["title"] = gh.GetTitle()
	updates["description"] = gh.GetBody()

	// Map state
	state := strings.ToLower(gh.GetState())
	if statusStr, ok := mapConfig.StateMap[state]; ok {
		updates["status"] = statusStr
	}

	// Map assignee
	if gh.Assignee != nil {
		updates["assignee"] = gh.Assignee.GetLogin()
	} else {
		updates["assignee"] = ""
	}

	// Extract priority from labels
	priority := 2 // Default to medium
	var labels []string
	if gh.Labels != nil {
		for _, label := range gh.Labels {
			labelLower := strings.ToLower(label.GetName())
			if p, ok := mapConfig.PriorityLabels[labelLower]; ok {
				priority = p
				continue
			}
			if _, ok := mapConfig.LabelTypeMap[labelLower]; ok {
				continue
			}
			labels = append(labels, label.GetName())
		}
	}
	updates["priority"] = priority
	updates["labels"] = labels

	// Update timestamps
	updates["updated_at"] = gh.GetUpdatedAt().Time

	if state == "closed" && gh.ClosedAt != nil {
		updates["closed_at"] = gh.GetClosedAt().Time
	}

	return updates
}
