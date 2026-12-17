package api

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/sarices/multica-hub/backend/internal/httpx"
)

const (
	defaultSearchLimit  = 20
	maxSearchLimit      = 50
	maxSearchQueryRunes = 200
)

type searchQuery struct {
	query string
	limit int
}

func parseSearchQuery(r *http.Request) (searchQuery, error) {
	q := r.URL.Query()
	query := strings.TrimSpace(q.Get("q"))
	if query == "" {
		return searchQuery{}, newQueryError("q", "q is required")
	}
	if utf8.RuneCountInString(query) > maxSearchQueryRunes {
		return searchQuery{}, newQueryError("q", "q must not exceed 200 characters")
	}

	limit := defaultSearchLimit
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			return searchQuery{}, newQueryError("limit", "limit must be a non-negative integer")
		}
		if n > 0 {
			if n > maxSearchLimit {
				n = maxSearchLimit
			}
			limit = n
		}
	}
	return searchQuery{query: query, limit: limit}, nil
}

func (h *Handler) handleSearch(w http.ResponseWriter, r *http.Request) {
	query, err := parseSearchQuery(r)
	if err != nil {
		h.queryError(w, err)
		return
	}
	ds, err := h.loadDataset(r.Context())
	if err != nil {
		h.internalError(w, err)
		return
	}

	needle := strings.ToLower(query.query)
	allTasks := searchIssues(ds.issues, needle)
	allMembers := searchMembers(ds.members, needle)
	allWorkspaces := searchWorkspaces(ds.workspaces, needle)

	counts := SearchCounts{
		Tasks:      len(allTasks),
		Members:    len(allMembers),
		Workspaces: len(allWorkspaces),
	}
	counts.Total = counts.Tasks + counts.Members + counts.Workspaces

	httpx.WriteJSON(w, http.StatusOK, SearchResponse{
		Query:       query.query,
		RefreshedAt: ds.refreshedAt,
		Tasks:       limitSlice(allTasks, query.limit),
		Members:     limitSlice(allMembers, query.limit),
		Workspaces:  limitSlice(allWorkspaces, query.limit),
		Counts:      counts,
		Limit:       query.limit,
	})
}

type rankedIssue struct {
	item Issue
	rank int
}

func searchIssues(all []Issue, needle string) []Issue {
	matches := make([]rankedIssue, 0)
	for _, issue := range all {
		rank, ok := issueSearchRank(issue, needle)
		if !ok {
			continue
		}
		matches = append(matches, rankedIssue{item: issue, rank: rank})
	}
	sort.SliceStable(matches, func(i, j int) bool {
		return matches[i].rank < matches[j].rank
	})

	out := make([]Issue, len(matches))
	for i, match := range matches {
		out[i] = match.item
	}
	return out
}

func issueSearchRank(issue Issue, needle string) (int, bool) {
	identifier := strings.ToLower(strings.TrimSpace(issue.Identifier))
	title := strings.ToLower(strings.TrimSpace(issue.Title))
	switch {
	case identifier != "" && identifier == needle:
		return 0, true
	case identifier != "" && strings.HasPrefix(identifier, needle):
		return 1, true
	case identifier != "" && strings.Contains(identifier, needle):
		return 2, true
	case strings.Contains(title, needle):
		return 3, true
	default:
		return 0, false
	}
}

type rankedMember struct {
	item Member
	rank int
}

func searchMembers(all []Member, needle string) []Member {
	matches := make([]rankedMember, 0)
	for _, member := range all {
		name := strings.ToLower(strings.TrimSpace(member.Name))
		email := strings.ToLower(strings.TrimSpace(member.Email))
		rank, ok := textSearchRank(needle, name, email)
		if !ok {
			continue
		}
		matches = append(matches, rankedMember{item: member, rank: rank})
	}
	sort.SliceStable(matches, func(i, j int) bool {
		return matches[i].rank < matches[j].rank
	})

	out := make([]Member, len(matches))
	for i, match := range matches {
		out[i] = match.item
	}
	return out
}

type rankedWorkspace struct {
	item Workspace
	rank int
}

func searchWorkspaces(all []Workspace, needle string) []Workspace {
	matches := make([]rankedWorkspace, 0)
	for _, workspace := range all {
		name := strings.ToLower(strings.TrimSpace(workspace.Name))
		slug := strings.ToLower(strings.TrimSpace(workspace.Slug))
		rank, ok := textSearchRank(needle, name, slug)
		if !ok {
			continue
		}
		matches = append(matches, rankedWorkspace{item: workspace, rank: rank})
	}
	sort.SliceStable(matches, func(i, j int) bool {
		return matches[i].rank < matches[j].rank
	})

	out := make([]Workspace, len(matches))
	for i, match := range matches {
		out[i] = match.item
	}
	return out
}

func textSearchRank(needle string, fields ...string) (int, bool) {
	for _, field := range fields {
		if field != "" && field == needle {
			return 0, true
		}
	}
	for _, field := range fields {
		if field != "" && strings.HasPrefix(field, needle) {
			return 1, true
		}
	}
	for _, field := range fields {
		if strings.Contains(field, needle) {
			return 2, true
		}
	}
	return 0, false
}

func limitSlice[T any](items []T, limit int) []T {
	if len(items) > limit {
		return items[:limit]
	}
	return items
}
