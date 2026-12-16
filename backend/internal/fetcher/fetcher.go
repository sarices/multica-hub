// Package fetcher bridges the instance registry, the version gate and the
// read-only Multica API client to the poller.SnapshotFetcher contract.
package fetcher

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"

	"github.com/sarices/multica-hub/backend/internal/instance"
	"github.com/sarices/multica-hub/backend/internal/multica"
	"github.com/sarices/multica-hub/backend/internal/poller"
	"github.com/sarices/multica-hub/backend/internal/version"
)

// Registry is the subset of instance.Service used by the fetcher.
type Registry interface {
	List(ctx context.Context) ([]instance.View, error)
	Get(ctx context.Context, instanceID string) (*instance.View, error)
	Credentials(ctx context.Context, instanceID string) (instance.Credentials, error)
	UpdateVersion(ctx context.Context, instanceID, version string) (*instance.View, error)
}

// Gate remembers instances rejected by the Multica version gate so their API
// is never called.
type Gate struct {
	mu       sync.RWMutex
	rejected map[string]string
}

// NewGate creates an empty version gate.
func NewGate() *Gate {
	return &Gate{rejected: make(map[string]string)}
}

// Reject marks an instance as rejected with a human-readable reason.
func (g *Gate) Reject(instanceID, reason string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.rejected[instanceID] = reason
}

// Clear removes a rejection after a successful version check.
func (g *Gate) Clear(instanceID string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.rejected, instanceID)
}

// Rejection returns the stored rejection reason, if any.
func (g *Gate) Rejection(instanceID string) (string, bool) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	reason, ok := g.rejected[instanceID]
	return reason, ok
}

// CheckStartup runs the version gate against every registered instance at Hub
// startup. Unsupported schemas are rejected explicitly and recorded in the
// gate so the instance's Multica API is not queried. Supported instances have
// their detected version persisted.
func (g *Gate) CheckStartup(ctx context.Context, registry Registry, logger *log.Logger) {
	if logger == nil {
		logger = log.Default()
	}
	views, err := registry.List(ctx)
	if err != nil {
		logger.Printf("version gate: list instances failed: %v", err)
		return
	}
	targets := make([]version.Target, 0, len(views))
	for _, view := range views {
		creds, err := registry.Credentials(ctx, view.ID)
		if err != nil {
			logger.Printf("version gate: instance %s credentials unavailable: %v", view.Name, err)
			continue
		}
		targets = append(targets, version.Target{
			InstanceID: view.ID,
			Name:       view.Name,
			DB: version.DBConfig{
				Host: view.DBHost, Port: view.DBPort, Database: view.DBName,
				User: view.DBUser, Password: creds.DBPassword, SSLMode: view.DBSSLMode,
			},
		})
	}
	for _, outcome := range version.CheckAll(ctx, targets) {
		switch {
		case outcome.Err == nil:
			g.Clear(outcome.Target.InstanceID)
			logger.Printf("version gate: instance %s (%s) supported version %s", outcome.Target.Name, outcome.Target.InstanceID, outcome.Result.Version)
			for _, view := range views {
				if view.ID == outcome.Target.InstanceID && outcome.Result.Version != "" && view.Version != outcome.Result.Version {
					if _, err := registry.UpdateVersion(ctx, view.ID, outcome.Result.Version); err != nil {
						logger.Printf("version gate: persist version for %s: %v", outcome.Target.Name, err)
					}
				}
			}
		case isRejection(outcome.Err):
			g.Reject(outcome.Target.InstanceID, outcome.Err.Error())
			logger.Printf("version gate: rejected instance %s (%s): %v", outcome.Target.Name, outcome.Target.InstanceID, outcome.Err)
		default:
			logger.Printf("version gate: instance %s (%s) check failed (will retry on poll): %v", outcome.Target.Name, outcome.Target.InstanceID, outcome.Err)
		}
	}
}

func isRejection(err error) bool {
	var unsupported *version.UnsupportedError
	var schemaErr *version.SchemaTableError
	return errors.As(err, &unsupported) || errors.As(err, &schemaErr)
}

// Fetcher implements poller.TargetSource and poller.SnapshotFetcher.
type Fetcher struct {
	registry Registry
	gate     *Gate
}

// New creates a Fetcher backed by the instance registry.
func New(registry Registry, gate *Gate) *Fetcher {
	if gate == nil {
		gate = NewGate()
	}
	return &Fetcher{registry: registry, gate: gate}
}

// ListTargets lists every registered instance for each polling cycle.
func (f *Fetcher) ListTargets(ctx context.Context) ([]poller.Target, error) {
	views, err := f.registry.List(ctx)
	if err != nil {
		return nil, err
	}
	targets := make([]poller.Target, 0, len(views))
	for _, view := range views {
		targets = append(targets, poller.Target{ID: view.ID, Name: view.Name})
	}
	return targets, nil
}

// FetchSnapshot validates the instance version, then reads a complete snapshot
// through the read-only Multica client. The version is rechecked on every
// fetch so an unsupported instance never reaches its Multica API and a later
// database upgrade can clear a previous rejection.
func (f *Fetcher) FetchSnapshot(ctx context.Context, target poller.Target) (poller.Snapshot, error) {
	view, err := f.registry.Get(ctx, target.ID)
	if err != nil {
		return poller.Snapshot{}, fmt.Errorf("load instance: %w", err)
	}
	creds, err := f.registry.Credentials(ctx, target.ID)
	if err != nil {
		return poller.Snapshot{}, fmt.Errorf("credentials unavailable: %w", err)
	}

	result, err := version.CheckDB(ctx, version.DBConfig{
		Host: view.DBHost, Port: view.DBPort, Database: view.DBName,
		User: view.DBUser, Password: creds.DBPassword, SSLMode: view.DBSSLMode,
	})
	if err != nil {
		if isRejection(err) {
			f.gate.Reject(target.ID, err.Error())
		}
		return poller.Snapshot{}, fmt.Errorf("version gate: %w", err)
	}
	f.gate.Clear(target.ID)
	if result.Version != "" && result.Version != view.Version {
		if _, updateErr := f.registry.UpdateVersion(ctx, view.ID, result.Version); updateErr != nil {
			return poller.Snapshot{}, fmt.Errorf("persist detected version: %w", updateErr)
		}
	}

	client, err := multica.NewClient(multica.Config{
		BaseURL: view.APIURL,
		Token:   creds.OwnerPAT,
	})
	if err != nil {
		return poller.Snapshot{}, fmt.Errorf("create Multica client: %w", err)
	}
	snapshot, err := client.FetchSnapshot(ctx)
	if err != nil {
		return poller.Snapshot{}, fmt.Errorf("fetch Multica snapshot: %w", err)
	}
	return mapSnapshot(snapshot), nil
}

func mapSnapshot(in *multica.Snapshot) poller.Snapshot {
	out := poller.Snapshot{}
	if in == nil {
		return out
	}
	out.Workspaces = make([]poller.Workspace, 0, len(in.Workspaces))
	for _, ws := range in.Workspaces {
		out.Workspaces = append(out.Workspaces, poller.Workspace{
			ID: ws.ID, Name: ws.Name, Slug: ws.Slug, Description: ws.Description,
			IssuePrefix: ws.IssuePrefix, CreatedAt: ws.CreatedAt, UpdatedAt: ws.UpdatedAt,
		})
	}
	out.Members = make([]poller.Member, 0, len(in.Members))
	for _, m := range in.Members {
		out.Members = append(out.Members, poller.Member{
			ID: m.ID, WorkspaceID: m.WorkspaceID, UserID: m.UserID, Role: m.Role, CreatedAt: m.CreatedAt,
		})
	}
	out.Issues = make([]poller.Issue, 0, len(in.Issues))
	for _, issue := range in.Issues {
		out.Issues = append(out.Issues, poller.Issue{
			ID: issue.ID, WorkspaceID: issue.WorkspaceID,
			Identifier: issue.Identifier, Title: issue.Title, Description: issue.Description,
			Status: issue.Status, Priority: issue.Priority,
			AssigneeType: issue.AssigneeType, AssigneeID: issue.AssigneeID, AssigneeName: issue.AssigneeName,
			ProjectID: issue.ProjectID, ParentIssueID: issue.ParentIssueID,
			CreatedAt: issue.CreatedAt, UpdatedAt: issue.UpdatedAt, LastActivityAt: issue.LastActivityAt,
		})
	}
	out.Agents = make([]poller.Agent, 0, len(in.Agents))
	for _, agent := range in.Agents {
		out.Agents = append(out.Agents, poller.Agent{
			ID: agent.ID, WorkspaceID: agent.WorkspaceID, Name: agent.Name,
			Description: agent.Description, Status: agent.Status, RuntimeMode: agent.RuntimeMode,
			RuntimeID: agent.RuntimeID, Model: agent.Model,
			CreatedAt: agent.CreatedAt, UpdatedAt: agent.UpdatedAt,
		})
	}
	out.Runtimes = make([]poller.Runtime, 0, len(in.Runtimes))
	for _, rt := range in.Runtimes {
		name := rt.Name
		if strings.TrimSpace(rt.CustomName) != "" {
			name = rt.CustomName
		}
		out.Runtimes = append(out.Runtimes, poller.Runtime{
			ID: rt.ID, WorkspaceID: rt.WorkspaceID, Name: name,
			Status: rt.Status, RuntimeMode: rt.RuntimeMode, Provider: rt.Provider,
			DaemonID: rt.DaemonID, DeviceInfo: rt.DeviceInfo,
			LastSeenAt: rt.LastSeenAt, CreatedAt: rt.CreatedAt, UpdatedAt: rt.UpdatedAt,
		})
	}
	out.Autopilots = make([]poller.Autopilot, 0, len(in.Autopilots))
	for _, ap := range in.Autopilots {
		out.Autopilots = append(out.Autopilots, poller.Autopilot{
			ID: ap.ID, WorkspaceID: ap.WorkspaceID, Title: ap.Title,
			Description: ap.Description, Status: ap.Status,
			AssigneeType: ap.AssigneeType, AssigneeID: ap.AssigneeID,
			ExecutionMode: ap.ExecutionMode, LastRunAt: ap.LastRunAt,
			CreatedAt: ap.CreatedAt, UpdatedAt: ap.UpdatedAt,
		})
	}
	out.AutopilotRuns = make([]poller.AutopilotRun, 0, len(in.AutopilotRuns))
	for _, run := range in.AutopilotRuns {
		out.AutopilotRuns = append(out.AutopilotRuns, poller.AutopilotRun{
			ID: run.ID, AutopilotID: run.AutopilotID, AutopilotName: run.AutopilotName,
			WorkspaceID: run.WorkspaceID, TriggerID: run.TriggerID, Source: run.Source,
			Status: run.Status, IssueID: run.IssueID, TaskID: run.TaskID,
			FailureReason: run.FailureReason, ReasonCode: run.ReasonCode,
			TriggeredAt: run.TriggeredAt, CompletedAt: run.CompletedAt, CreatedAt: run.CreatedAt,
		})
	}
	return out
}
