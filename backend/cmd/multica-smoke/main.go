// Command multica-smoke performs one read-only snapshot against a Multica
// instance and prints entity counts. It is intended for verifying the client
// against a live instance without writing anything.
//
// Usage:
//
//	MULTICA_API_URL=http://100.79.24.69:8080 \
//	MULTICA_OWNER_PAT=mul_... \
//	go run ./cmd/multica-smoke
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/sarices/multica-hub/backend/internal/multica"
)

func main() {
	baseURL := strings.TrimSpace(os.Getenv("MULTICA_API_URL"))
	token := strings.TrimSpace(os.Getenv("MULTICA_OWNER_PAT"))
	if baseURL == "" || token == "" {
		fmt.Fprintln(os.Stderr, "MULTICA_API_URL and MULTICA_OWNER_PAT must be set")
		os.Exit(2)
	}

	client, err := multica.NewClient(multica.Config{BaseURL: baseURL, Token: token})
	if err != nil {
		fmt.Fprintf(os.Stderr, "create client: %v\n", err)
		os.Exit(2)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	snap, err := client.FetchSnapshot(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "fetch snapshot: %v\n", err)
		os.Exit(1)
	}

	statusCounts := make(map[string]int)
	for status, issues := range snap.IssuesByStatus() {
		statusCounts[status] = len(issues)
	}
	summary := struct {
		Workspaces     int            `json:"workspaces"`
		Members        int            `json:"members"`
		Issues         int            `json:"issues"`
		IssuesByStatus map[string]int `json:"issues_by_status"`
		Autopilots     int            `json:"autopilots"`
		AutopilotRuns  int            `json:"autopilot_runs"`
		Runtimes       int            `json:"runtimes"`
		Agents         int            `json:"agents"`
	}{
		Workspaces:     len(snap.Workspaces),
		Members:        len(snap.Members),
		Issues:         len(snap.Issues),
		IssuesByStatus: statusCounts,
		Autopilots:     len(snap.Autopilots),
		AutopilotRuns:  len(snap.AutopilotRuns),
		Runtimes:       len(snap.Runtimes),
		Agents:         len(snap.Agents),
	}

	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(summary); err != nil {
		fmt.Fprintf(os.Stderr, "encode summary: %v\n", err)
		os.Exit(1)
	}
}
