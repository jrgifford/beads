# GitHub Issues Integration

**For:** Teams syncing beads with GitHub Issues
**Version:** 0.22.0+

## Overview

The GitHub integration enables bidirectional synchronization between beads and GitHub Issues. This allows teams to:

- Import existing GitHub issues into beads for local tracking
- Push local beads issues to GitHub for visibility
- Keep both systems in sync with conflict resolution

## Quick Start

### 1. Configure GitHub Access

```bash
# Set repository information
bd config set github.owner "your-org"
bd config set github.repo "your-repo"

# Set authentication (choose one)
bd config set github.token "ghp_..."
# OR use environment variable
export GITHUB_TOKEN="ghp_..."
```

### 2. Import Issues from GitHub

```bash
# Preview what would be imported
bd github sync --pull --dry-run

# Import all issues
bd github sync --pull

# Import only open issues
bd github sync --pull --state open
```

### 3. Push Issues to GitHub

```bash
# Preview what would be pushed
bd github sync --push --dry-run

# Push new issues only
bd github sync --push --create-only

# Push all changes
bd github sync --push
```

### 4. Bidirectional Sync

```bash
# Full sync (pull then push)
bd github sync

# With conflict resolution preference
bd github sync --prefer-local    # Local wins on conflicts
bd github sync --prefer-github   # GitHub wins on conflicts
```

## Configuration

### Required Settings

| Setting | Description | Example |
|---------|-------------|---------|
| `github.owner` | Repository owner (user or org) | `"mycompany"` |
| `github.repo` | Repository name | `"backend"` |
| `github.token` | Personal access token | `"ghp_xxxx..."` |

### Environment Variables

| Variable | Description |
|----------|-------------|
| `GITHUB_TOKEN` | Alternative to `github.token` config |

### Creating a GitHub Token

1. Go to GitHub → Settings → Developer settings → Personal access tokens
2. Generate new token (classic) with scopes:
   - `repo` (full control of private repositories)
   - Or `public_repo` (for public repositories only)
3. Copy the token and configure beads

## Commands

### `bd github sync`

Synchronize issues between beads and GitHub.

```bash
bd github sync [flags]
```

**Flags:**

| Flag | Description |
|------|-------------|
| `--pull` | Import issues from GitHub |
| `--push` | Export issues to GitHub |
| `--dry-run` | Preview changes without applying |
| `--prefer-local` | Prefer local version on conflicts |
| `--prefer-github` | Prefer GitHub version on conflicts |
| `--create-only` | Only create new issues, don't update |
| `--state` | Filter by state: `open`, `closed`, `all` (default: `all`) |

**Examples:**

```bash
# Import all issues
bd github sync --pull

# Push only new issues
bd github sync --push --create-only

# Bidirectional sync, preferring local changes
bd github sync --prefer-local

# Preview what would happen
bd github sync --dry-run
```

### `bd github status`

Show sync status and configuration.

```bash
bd github status
```

**Output:**

```
GitHub Sync Status
==================

Repository:   mycompany/backend
Last Sync:    2024-01-15T10:30:00Z

Total Issues: 42
With GitHub:  38
Local Only:   4

Run 'bd github sync --push' to push 4 local issue(s) to GitHub
```

### `bd github link`

Manually link a beads issue to an existing GitHub issue.

```bash
bd github link <issue-id> <github-url>
```

**Example:**

```bash
bd github link bd-abc123 https://github.com/mycompany/backend/issues/42
```

## Field Mapping

### Beads → GitHub

| Beads Field | GitHub Field | Notes |
|-------------|--------------|-------|
| Title | title | Direct mapping |
| Description | body | Direct mapping |
| Status (open) | state: open | |
| Status (closed) | state: closed | |
| Priority | labels (P0-P4) | Adds priority label |
| IssueType | labels | bug, enhancement, epic, chore |
| Labels | labels | Preserved as-is |
| Assignee | assignees[0] | First assignee only |

### GitHub → Beads

| GitHub Field | Beads Field | Notes |
|--------------|-------------|-------|
| title | Title | Direct mapping |
| body | Description | Direct mapping |
| state: open | Status: open | |
| state: closed | Status: closed | |
| labels (P0-P4) | Priority | Extracted from labels |
| labels (bug, etc.) | IssueType | Extracted from labels |
| labels (other) | Labels | Remaining labels |
| assignees[0] | Assignee | First assignee only |
| html_url | ExternalRef | Link back to GitHub |
| created_at | CreatedAt | Preserved |
| updated_at | UpdatedAt | Used for conflict resolution |

### Priority Labels

GitHub labels are mapped to beads priorities:

| GitHub Label | Beads Priority |
|--------------|----------------|
| P0, critical, urgent | 0 (Critical) |
| P1, high | 1 (High) |
| P2, medium | 2 (Medium) |
| P3, low | 3 (Low) |
| P4, backlog | 4 (Backlog) |

### Issue Type Labels

| GitHub Label | Beads Type |
|--------------|------------|
| bug, defect | bug |
| feature, enhancement | feature |
| epic | epic |
| chore, maintenance | chore |
| (none) | task |

## Conflict Resolution

Conflicts occur when the same issue is modified in both beads and GitHub since the last sync.

### Resolution Strategies

| Strategy | Flag | Behavior |
|----------|------|----------|
| Timestamp | (default) | Newer version wins |
| Prefer Local | `--prefer-local` | Beads version always wins |
| Prefer GitHub | `--prefer-github` | GitHub version always wins |

### How Conflicts Are Detected

1. During sync, beads compares `updated_at` timestamps
2. If both local and GitHub versions changed since `github.last_sync`, it's a conflict
3. The chosen strategy determines which version to keep

## Dependency Extraction

The sync extracts dependencies from GitHub issue bodies:

| Pattern | Dependency Type |
|---------|-----------------|
| `Depends on #123` | blocks |
| `Blocked by #123` | blocks |
| `Blocks #123` | blocks (inverse) |
| `Related to #123` | related |

**Example:**

```markdown
This feature depends on #42 and is related to #50.
```

Creates dependencies:
- Current issue is blocked by #42
- Current issue is related to #50

## Incremental Sync

After the first sync, subsequent syncs are incremental:

1. `github.last_sync` timestamp is stored
2. Only issues updated since that timestamp are fetched
3. Reduces API calls and sync time

## Rate Limiting

The GitHub client handles rate limiting automatically:

- Exponential backoff on rate limit errors
- Retries: 3 attempts with delays of 1s, 2s, 4s
- Respects GitHub's rate limit headers

## Troubleshooting

### "github.owner not configured"

```bash
bd config set github.owner "your-org"
```

### "GitHub token not configured"

```bash
bd config set github.token "ghp_..."
# or
export GITHUB_TOKEN="ghp_..."
```

### Rate limit exceeded

Wait for the rate limit to reset (usually 1 hour) or use a token with higher limits.

### Issue not syncing

Check if the issue has an `external_ref`:

```bash
bd show <issue-id> --json | jq .external_ref
```

If null, the issue hasn't been pushed yet. Use `bd github sync --push`.

### Wrong repository

Verify configuration:

```bash
bd github status
```

### Manual linking

If auto-matching fails, manually link issues:

```bash
bd github link bd-abc123 https://github.com/owner/repo/issues/42
```

## Best Practices

1. **Start with dry-run**: Always preview changes before syncing
   ```bash
   bd github sync --dry-run
   ```

2. **Use incremental sync**: After initial import, syncs are faster

3. **Consistent labels**: Use standard priority (P0-P4) and type labels

4. **Regular syncs**: Sync frequently to minimize conflicts

5. **Check status**: Use `bd github status` to monitor sync state

## See Also

- [SYNC.md](SYNC.md) - General sync architecture
- [CONFIG.md](CONFIG.md) - Configuration system
- [CLI Reference](CLI_REFERENCE.md) - Complete command reference
