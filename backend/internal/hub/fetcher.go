// Package hub wires the instance registry, version gate and read-only Multica
// client into the poller's SnapshotFetcher contract.
package hub

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/sarices/multica-hub/backend/internal/instance"
	"github.com/sarices/multica-hub/backend/internal/multica"
	"github.com/sarices/multica-hub/backend/internal/poller"
	"github.com/sarices/multica-hub/backend/internal/version"
)

// Registry is the subset of the instance registry service the connector uses.
// It is satisfied by *instance.Service.
type Registry interface {
	List(ctx context.Context) ([]instance.View, error)
	Get(ctx context.Context, instanceID string) (*instance.View, error)
	Credentials(ctx context.Context, instanceID string) (instance.Credentials, error)
	UpdateVersion(ctx context.Context, instanceID, version string) (*instance.View, error)
}

// SnapshotClient is the read-only Multica client operation needed per poll.
// It is satisfied by *multica.Client.
type SnapshotClient interface {
	FetchSnapshot(ctx context.Context) (*multica.Snapshot, error)
}

// GateRecord is the latest schema version gate result for one instance.
type GateRecord struct {
	InstanceID      string    `json:"instance_id"`
	CheckedAt       time.Time `json:"checked_at"`
	Version         string    `json:"version,omitempty"`
	Known           bool      `json:"known"`
	Supported       bool      `json:"supported"`
	Unsupported     bool      `json:"unsupported"`
	Migrations      int       `json:"migrations,omitempty"`
	LatestMigration string    `json:"latest_migration,omitempty"`
	Err             string    `json:"error,omitempty"`
}

// Options tunes the connector. Zero values select production defaults.
type Options struct {
	Logger               *log.Logger
	RequestTimeout       time.Duration
	VersionCheckTimeout  time.Duration
	MaxAutopilotRuns     int
	AutopilotRunLookback time.Duration
	Now                  func() time.Time
	CheckVersion         func(ctx context.Context, cfg version.DBConfig) (version.Result, error)
	CheckAll             func(ctx context.Context, targets []version.Target) []version.Outcome
	NewClient            func(cfg multica.Config) (SnapshotClient, error)
}

// FetchAdapter implements poller.SnapshotFetcher. On every poll it verifies the
// instance schema version before touching the HTTP API, so an unsupported
// release is rejected with an explicit error instead of being polled.
type FetchAdapter struct {
	registry Registry
	opts     Options
	logger   *log.Logger
	now      func() time.Time

	mu    sync.RWMutex
	gates map[string]GateRecord
}

func NewFetchAdapter(registry Registry, opts Options) *FetchAdapter {
	if opts.Logger == nil {
		opts.Logger = log.Default()
	}
	if opts.RequestTimeout <= 0 {
		opts.RequestTimeout = 15 * time.Second
	}
	if opts.VersionCheckTimeout <= 0 {
		opts.VersionCheckTimeout = 10 * time.Second
	}
	if opts.Now == nil {
		opts.Now = func() time.Time { return time.Now().UTC() }
	}
	checkVersionInjected := opts.CheckVersion != nil
	if opts.CheckVersion == nil {
		opts.CheckVersion = version.CheckDB
	}
	if opts.CheckAll == nil {
		if checkVersionInjected {
			checkVersion := opts.CheckVersion
			opts.CheckAll = func(ctx context.Context, targets []version.Target) []version.Outcome {
				outcomes := make([]version.Outcome, len(targets))
				for i, target := range targets {
					res, err := checkVersion(ctx, target.DB)
					outcomes[i] = version.Outcome{Target: target, Result: res, Err: err}
				}
				return outcomes
			}
		} else {
			opts.CheckAll = version.CheckAll
		}
	}
	if opts.NewClient == nil {
		opts.NewClient = func(cfg multica.Config) (SnapshotClient, error) {
			return multica.NewClient(cfg)
		}
	}
	return &FetchAdapter{
		registry: registry,
		opts:     opts,
		logger:   opts.Logger,
		now:      opts.Now,
		gates:    make(map[string]GateRecord),
	}
}

// Preflight runs the schema_migrations version gate for every registered
// instance. Callers may run it at startup to populate gate results before the
// first poll cycle; FetchSnapshot also runs the same gate check for each target
// before touching the Multica HTTP API.
func (a *FetchAdapter) Preflight(ctx context.Context) []GateRecord {
	views, err := a.registry.List(ctx)
	if err != nil {
		a.logger.Printf("version preflight: list instances: %v", err)
		return nil
	}

	targets := make([]version.Target, 0, len(views))
	records := make(map[string]GateRecord, len(views))
	for _, view := range views {
		creds, err := a.registry.Credentials(ctx, view.ID)
		if err != nil {
			rec := GateRecord{
				InstanceID: view.ID,
				CheckedAt:  a.now(),
				Err:        fmt.Sprintf("load database credentials: %v", err),
			}
			a.recordGate(rec)
			records[view.ID] = rec
			continue
		}
		targets = append(targets, version.Target{
			InstanceID: view.ID,
			Name:       view.Name,
			DB:         dbConfig(view, creds),
		})
	}

	for _, outcome := range a.opts.CheckAll(ctx, targets) {
		rec := a.gateRecord(outcome.Target.InstanceID, outcome.Result, outcome.Err)
		a.recordGate(rec)
		records[outcome.Target.InstanceID] = rec
		if outcome.Err == nil {
			for _, view := range views {
				if view.ID == outcome.Target.InstanceID && outcome.Result.Version != "" && view.Version != outcome.Result.Version {
					if _, err := a.registry.UpdateVersion(ctx, view.ID, outcome.Result.Version); err != nil {
						a.logger.Printf("version preflight: persist version for %q: %v", view.Name, err)
					}
				}
			}
		}
	}

	out := make([]GateRecord, 0, len(views))
	known := make(map[string]struct{}, len(views))
	for _, view := range views {
		known[view.ID] = struct{}{}
		rec := records[view.ID]
		out = append(out, rec)
		if rec.Err == "" {
			a.logger.Printf("version preflight: instance %q accepted: Multica %s (%d migrations)", view.Name, rec.Version, rec.Migrations)
		} else {
			a.logger.Printf("version preflight: instance %q rejected: %s", view.Name, rec.Err)
		}
	}

	a.mu.Lock()
	for id := range a.gates {
		if _, ok := known[id]; !ok {
			delete(a.gates, id)
		}
	}
	a.mu.Unlock()
	return out
}

func (a *FetchAdapter) checkInstance(ctx context.Context, view instance.View) GateRecord {
	creds, err := a.registry.Credentials(ctx, view.ID)
	if err != nil {
		rec := GateRecord{
			InstanceID: view.ID,
			CheckedAt:  a.now(),
			Err:        fmt.Sprintf("load database credentials: %v", err),
		}
		a.recordGate(rec)
		return rec
	}
	checkCtx, cancel := context.WithTimeout(ctx, a.opts.VersionCheckTimeout)
	defer cancel()
	res, verr := a.opts.CheckVersion(checkCtx, dbConfig(view, creds))
	rec := a.gateRecord(view.ID, res, verr)
	a.recordGate(rec)
	if verr == nil && view.Version != res.Version {
		if _, err := a.registry.UpdateVersion(ctx, view.ID, res.Version); err != nil {
			a.logger.Printf("version preflight: persist version for %q: %v", view.Name, err)
		}
	}
	return rec
}

func dbConfig(view instance.View, creds instance.Credentials) version.DBConfig {
	return version.DBConfig{
		Host:     view.DBHost,
		Port:     view.DBPort,
		Database: view.DBName,
		User:     view.DBUser,
		Password: creds.DBPassword,
		SSLMode:  view.DBSSLMode,
	}
}

func (a *FetchAdapter) gateRecord(instanceID string, res version.Result, err error) GateRecord {
	rec := GateRecord{
		InstanceID:      instanceID,
		CheckedAt:       a.now(),
		Version:         res.Version,
		Known:           res.Known,
		Supported:       res.Known && res.Supported && err == nil,
		Migrations:      res.Migrations,
		LatestMigration: res.LatestMigration,
	}
	if err != nil {
		rec.Err = err.Error()
		var unsupported *version.UnsupportedError
		if errors.As(err, &unsupported) {
			rec.Unsupported = true
			rec.Version = unsupported.Result.Version
			rec.Known = unsupported.Result.Known
			rec.Migrations = unsupported.Result.Migrations
			rec.LatestMigration = unsupported.Result.LatestMigration
		}
	}
	return rec
}

func (a *FetchAdapter) recordGate(rec GateRecord) {
	a.mu.Lock()
	a.gates[rec.InstanceID] = rec
	a.mu.Unlock()
}

// Gate returns the latest version gate result for an instance.
func (a *FetchAdapter) Gate(instanceID string) (GateRecord, bool) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	rec, ok := a.gates[instanceID]
	return rec, ok
}

// FetchSnapshot implements poller.SnapshotFetcher.
func (a *FetchAdapter) FetchSnapshot(ctx context.Context, target poller.Target) (poller.Snapshot, error) {
	view, err := a.registry.Get(ctx, target.ID)
	if err != nil {
		return poller.Snapshot{}, fmt.Errorf("instance %s: %w", target.ID, err)
	}
	rec := a.checkInstance(ctx, *view)
	if rec.Err != "" {
		if rec.Unsupported {
			return poller.Snapshot{}, &version.UnsupportedError{
				Result:    gateResult(rec),
				Supported: version.SupportedVersions(),
			}
		}
		return poller.Snapshot{}, errors.New(rec.Err)
	}

	creds, err := a.registry.Credentials(ctx, view.ID)
	if err != nil {
		return poller.Snapshot{}, fmt.Errorf("instance %s: load credentials: %w", view.ID, err)
	}
	client, err := a.opts.NewClient(multica.Config{
		BaseURL:                      view.APIURL,
		Token:                        creds.OwnerPAT,
		Timeout:                      a.opts.RequestTimeout,
		MaxAutopilotRunsPerAutopilot: a.opts.MaxAutopilotRuns,
		AutopilotRunLookback:         a.opts.AutopilotRunLookback,
	})
	if err != nil {
		return poller.Snapshot{}, fmt.Errorf("instance %s: create multica client: %w", view.ID, err)
	}
	snap, err := client.FetchSnapshot(ctx)
	if err != nil {
		return poller.Snapshot{}, fmt.Errorf("instance %s: %w", view.ID, err)
	}
	return convertSnapshot(snap), nil
}

func gateResult(rec GateRecord) version.Result {
	return version.Result{
		Version:         rec.Version,
		Known:           rec.Known,
		Supported:       rec.Supported,
		Migrations:      rec.Migrations,
		LatestMigration: rec.LatestMigration,
	}
}

// convertSnapshot maps the Multica API client snapshot onto the poller's
// snapshot shape one-to-one.
func convertSnapshot(in *multica.Snapshot) poller.Snapshot {
	if in == nil {
		return poller.Snapshot{}
	}
	out := poller.Snapshot{
		Workspaces:    make([]poller.Workspace, 0, len(in.Workspaces)),
		Members:       make([]poller.Member, 0, len(in.Members)),
		Issues:        make([]poller.Issue, 0, len(in.Issues)),
		Autopilots:    make([]poller.Autopilot, 0, len(in.Autopilots)),
		AutopilotRuns: make([]poller.AutopilotRun, 0, len(in.AutopilotRuns)),
		Runtimes:      make([]poller.Runtime, 0, len(in.Runtimes)),
		Agents:        make([]poller.Agent, 0, len(in.Agents)),
	}
	for _, w := range in.Workspaces {
		out.Workspaces = append(out.Workspaces, poller.Workspace{
			ID:          w.ID,
			Name:        w.Name,
			Slug:        w.Slug,
			Description: w.Description,
			IssuePrefix: w.IssuePrefix,
			CreatedAt:   w.CreatedAt,
			UpdatedAt:   w.UpdatedAt,
		})
	}
	for _, m := range in.Members {
		out.Members = append(out.Members, poller.Member{
			ID:          m.ID,
			WorkspaceID: m.WorkspaceID,
			UserID:      m.UserID,
			Role:        m.Role,
			Name:        m.Name,
			Email:       m.Email,
			CreatedAt:   m.CreatedAt,
		})
	}
	memberNames := make(map[string]string, len(in.Members))
	for _, m := range in.Members {
		name := m.Name
		if name == "" {
			name = m.Email
		}
		if name != "" {
			memberNames[m.UserID] = name
		}
	}
	agentNames := make(map[string]string, len(in.Agents))
	for _, a := range in.Agents {
		if a.Name != "" {
			agentNames[a.ID] = a.Name
		}
	}
	for _, i := range in.Issues {
		assigneeName := i.AssigneeName
		if assigneeName == "" {
			switch i.AssigneeType {
			case "member":
				assigneeName = memberNames[i.AssigneeID]
			case "agent":
				assigneeName = agentNames[i.AssigneeID]
			}
		}
		out.Issues = append(out.Issues, poller.Issue{
			ID:             i.ID,
			WorkspaceID:    i.WorkspaceID,
			Identifier:     i.Identifier,
			Title:          i.Title,
			Description:    i.Description,
			Status:         i.Status,
			StatusCategory: i.StatusCategory,
			StatusName:     i.StatusName,
			Priority:       i.Priority,
			AssigneeType:   i.AssigneeType,
			AssigneeID:     i.AssigneeID,
			AssigneeName:   assigneeName,
			ProjectID:      i.ProjectID,
			ParentIssueID:  i.ParentIssueID,
			CreatedAt:      i.CreatedAt,
			UpdatedAt:      i.UpdatedAt,
			LastActivityAt: i.LastActivityAt,
		})
	}
	for _, a := range in.Autopilots {
		assigneeName := ""
		switch a.AssigneeType {
		case "member":
			assigneeName = memberNames[a.AssigneeID]
		case "agent":
			assigneeName = agentNames[a.AssigneeID]
		}
		out.Autopilots = append(out.Autopilots, poller.Autopilot{
			ID:            a.ID,
			WorkspaceID:   a.WorkspaceID,
			ProjectID:     a.ProjectID,
			Title:         a.Title,
			Description:   a.Description,
			Status:        a.Status,
			PauseReason:   a.PauseReason,
			AssigneeType:  a.AssigneeType,
			AssigneeID:    a.AssigneeID,
			AssigneeName:  assigneeName,
			ExecutionMode: a.ExecutionMode,
			LastRunAt:     a.LastRunAt,
			LastRunStatus: a.LastRunStatus,
			NextRunAt:     a.NextRunAt,
			TriggerKinds:  append([]string(nil), a.TriggerKinds...),
			CreatedAt:     a.CreatedAt,
			UpdatedAt:     a.UpdatedAt,
		})
	}
	for _, r := range in.AutopilotRuns {
		out.AutopilotRuns = append(out.AutopilotRuns, poller.AutopilotRun{
			ID:            r.ID,
			AutopilotID:   r.AutopilotID,
			AutopilotName: r.AutopilotName,
			WorkspaceID:   r.WorkspaceID,
			TriggerID:     r.TriggerID,
			Source:        r.Source,
			Status:        r.Status,
			IssueID:       r.IssueID,
			TaskID:        r.TaskID,
			FailureReason: r.FailureReason,
			ReasonCode:    r.ReasonCode,
			TriggeredAt:   r.TriggeredAt,
			CompletedAt:   r.CompletedAt,
			CreatedAt:     r.CreatedAt,
		})
	}
	for _, r := range in.Runtimes {
		out.Runtimes = append(out.Runtimes, poller.Runtime{
			ID:          r.ID,
			WorkspaceID: r.WorkspaceID,
			Name:        r.Name,
			CustomName:  r.CustomName,
			Status:      r.Status,
			RuntimeMode: r.RuntimeMode,
			Provider:    r.Provider,
			DaemonID:    r.DaemonID,
			DeviceInfo:  r.DeviceInfo,
			LastSeenAt:  r.LastSeenAt,
			CreatedAt:   r.CreatedAt,
			UpdatedAt:   r.UpdatedAt,
		})
	}
	for _, a := range in.Agents {
		out.Agents = append(out.Agents, poller.Agent{
			ID:          a.ID,
			WorkspaceID: a.WorkspaceID,
			Name:        a.Name,
			Description: a.Description,
			Status:      a.Status,
			RuntimeMode: a.RuntimeMode,
			RuntimeID:   a.RuntimeID,
			Model:       a.Model,
			CreatedAt:   a.CreatedAt,
			UpdatedAt:   a.UpdatedAt,
		})
	}
	return out
}
