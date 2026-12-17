package poller

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultInterval is the default polling cadence: every 60 seconds.
	DefaultInterval = 60 * time.Second
	// DefaultStaleTaskThreshold marks in_progress/blocked tasks as stale when
	// they have not been updated for 24 hours.
	DefaultStaleTaskThreshold = 24 * time.Hour
	// DefaultDedupeWindow is the window in which the same anomaly is recorded
	// at most once.
	DefaultDedupeWindow = time.Hour
	// DefaultFetchTimeout bounds a single instance fetch. It is well below the
	// polling interval so a slow instance cannot stall the cycle.
	DefaultFetchTimeout = 15 * time.Second
	// DefaultAutopilotFailureWindow limits failed autopilot runs to the recent
	// window so old history does not stay in the active anomaly area forever.
	DefaultAutopilotFailureWindow = 24 * time.Hour
	// DefaultMaxConcurrency caps parallel instance fetches.
	DefaultMaxConcurrency = 8
)

// Config tunes the poller. Zero values select the defaults above.
type Config struct {
	// Interval is the polling cadence. Defaults to 60s.
	Interval time.Duration
	// StaleTaskThreshold is how long an in_progress/blocked task may stay
	// unupdated before it is flagged. Defaults to 24h.
	StaleTaskThreshold time.Duration
	// DedupeWindow is the minimum interval between two persisted log entries
	// for the same anomaly fingerprint. Defaults to 1h.
	DedupeWindow time.Duration
	// FetchTimeout bounds one instance fetch. Defaults to 15s.
	FetchTimeout time.Duration
	// AutopilotFailureWindow limits which failed autopilot runs are flagged.
	// Zero selects DefaultAutopilotFailureWindow; a negative value disables the
	// limit and flags every failed run present in the snapshot.
	AutopilotFailureWindow time.Duration
	// MaxConcurrency caps parallel instance fetches. Defaults to 8.
	MaxConcurrency int
	// Now overrides the clock (tests). Defaults to time.Now().UTC().
	Now func() time.Time
	// Logger receives poll/store errors. Defaults to log.Default().
	Logger *log.Logger
	// OnCycle, when set, is called after every completed poll cycle with the
	// currently active anomalies across all instances (including an empty
	// slice when everything has recovered). It is used to reconcile alerts.
	OnCycle func(ctx context.Context, active []Anomaly)
}

// Service owns the in-memory snapshot cache and the polling loop.
type Service struct {
	cfg           Config
	failureWindow time.Duration
	targets       TargetSource
	fetcher       SnapshotFetcher
	store         AnomalyStore
	logger        *log.Logger
	now           func() time.Time

	mu          sync.RWMutex
	cache       map[string]*InstanceState
	refreshedAt time.Time

	refreshMu sync.Mutex

	triggerMu      sync.Mutex
	triggerPending bool
}

// NewService creates a polling service. When store is nil an in-memory store is
// used so anomaly dedupe still works for the lifetime of the process.
func NewService(cfg Config, targets TargetSource, fetcher SnapshotFetcher, store AnomalyStore) *Service {
	if cfg.Interval <= 0 {
		cfg.Interval = DefaultInterval
	}
	if cfg.StaleTaskThreshold <= 0 {
		cfg.StaleTaskThreshold = DefaultStaleTaskThreshold
	}
	if cfg.DedupeWindow <= 0 {
		cfg.DedupeWindow = DefaultDedupeWindow
	}
	if cfg.FetchTimeout <= 0 {
		cfg.FetchTimeout = DefaultFetchTimeout
	}
	if cfg.MaxConcurrency <= 0 {
		cfg.MaxConcurrency = DefaultMaxConcurrency
	}
	failureWindow := cfg.AutopilotFailureWindow
	if failureWindow == 0 {
		failureWindow = DefaultAutopilotFailureWindow
	}
	if failureWindow < 0 {
		failureWindow = 0
	}
	now := cfg.Now
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	logger := cfg.Logger
	if logger == nil {
		logger = log.Default()
	}
	if store == nil {
		store = NewMemoryStore()
	}
	return &Service{
		cfg:           cfg,
		failureWindow: failureWindow,
		targets:       targets,
		fetcher:       fetcher,
		store:         store,
		logger:        logger,
		now:           now,
		cache:         make(map[string]*InstanceState),
	}
}

// Run polls immediately and then every Config.Interval until ctx is cancelled.
// Cycles never overlap: a long cycle delays the next tick instead of stacking.
func (s *Service) Run(ctx context.Context) {
	if err := s.Refresh(ctx); err != nil && ctx.Err() == nil {
		s.logger.Printf("poller: initial refresh: %v", err)
	}
	ticker := time.NewTicker(s.cfg.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cycleCtx, cancel := context.WithTimeout(ctx, s.cfg.Interval)
			err := s.Refresh(cycleCtx)
			cancel()
			if err != nil && ctx.Err() == nil {
				s.logger.Printf("poller: refresh: %v", err)
			}
		}
	}
}

// Refresh runs one polling cycle synchronously: it lists registered targets,
// fetches every instance concurrently, updates the cache and detects anomalies.
// A fetch failure only affects that instance — its previous snapshot and active
// anomalies are retained and LastError is set. Refresh returns the joined
// errors of failed fetches/stores; the cache is updated regardless.
func (s *Service) Refresh(ctx context.Context) error {
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()

	if s.targets == nil {
		return errors.New("poller: no target source configured")
	}
	if s.fetcher == nil {
		return errors.New("poller: no snapshot fetcher configured")
	}

	cycleStart := s.now().UTC()
	rawTargets, err := s.targets.ListTargets(ctx)
	if err != nil {
		return fmt.Errorf("poller: list targets: %w", err)
	}
	targets := make([]Target, 0, len(rawTargets))
	seen := make(map[string]struct{}, len(rawTargets))
	for _, target := range rawTargets {
		if target.ID == "" {
			s.logger.Printf("poller: skipping target with empty id (name=%q)", target.Name)
			continue
		}
		if _, dup := seen[target.ID]; dup {
			continue
		}
		seen[target.ID] = struct{}{}
		targets = append(targets, target)
	}

	type outcome struct {
		target   Target
		snapshot Snapshot
		err      error
	}
	outcomes := make([]outcome, len(targets))
	sem := make(chan struct{}, s.cfg.MaxConcurrency)
	var wg sync.WaitGroup
	for i := range targets {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				outcomes[i] = outcome{target: targets[i], err: ctx.Err()}
				return
			}
			defer func() { <-sem }()
			fetchCtx, cancel := context.WithTimeout(ctx, s.cfg.FetchTimeout)
			defer cancel()
			snap, err := s.fetcher.FetchSnapshot(fetchCtx, targets[i])
			outcomes[i] = outcome{target: targets[i], snapshot: snap, err: err}
		}(i)
	}
	wg.Wait()

	s.mu.RLock()
	previous := make(map[string]*InstanceState, len(s.cache))
	for id, state := range s.cache {
		previous[id] = state
	}
	s.mu.RUnlock()

	var errs []error
	next := make(map[string]*InstanceState, len(outcomes))
	for _, out := range outcomes {
		prev := previous[out.target.ID]
		state := &InstanceState{
			InstanceID:   out.target.ID,
			InstanceName: out.target.Name,
			AttemptedAt:  cycleStart,
		}
		if out.err != nil {
			errs = append(errs, fmt.Errorf("instance %s: fetch: %w", targetLabel(out.target), out.err))
			if prev != nil {
				state.Snapshot = prev.Snapshot
				state.FetchedAt = prev.FetchedAt
				state.Anomalies = cloneAnomalies(prev.Anomalies)
			}
			state.LastError = out.err.Error()
			next[out.target.ID] = state
			continue
		}

		now := s.now().UTC()
		state.Snapshot = out.snapshot.Clone()
		state.FetchedAt = now
		detected := detectAnomalies(out.target, out.snapshot, detectOptions{
			Now:                    now,
			StaleTaskThreshold:     s.cfg.StaleTaskThreshold,
			AutopilotFailureWindow: s.failureWindow,
		})
		prevByFingerprint := make(map[string]Anomaly, len(prevAnomalies(prev)))
		if prev != nil {
			for _, a := range prev.Anomalies {
				prevByFingerprint[a.Fingerprint] = a
			}
		}
		active := make([]Anomaly, 0, len(detected))
		for _, a := range detected {
			prevA, continuing := prevByFingerprint[a.Fingerprint]
			if continuing {
				a.DetectedAt = prevA.DetectedAt
			}
			if a.ID == "" {
				a.ID = newUUID()
			}
			stored, created, storeErr := s.store.Record(ctx, a, s.cfg.DedupeWindow)
			if storeErr != nil {
				s.logger.Printf("poller: record anomaly %s: %v", a.Fingerprint, storeErr)
				errs = append(errs, fmt.Errorf("instance %s: record anomaly: %w", targetLabel(out.target), storeErr))
				active = append(active, a)
				continue
			}
			if created {
				a = stored
			} else {
				a.ID = stored.ID
				a.RecordedAt = stored.RecordedAt
			}
			active = append(active, a)
		}
		state.Anomalies = active
		next[out.target.ID] = state
	}

	s.mu.Lock()
	s.cache = next
	s.refreshedAt = cycleStart
	s.mu.Unlock()

	if s.cfg.OnCycle != nil {
		active := make([]Anomaly, 0)
		for _, state := range next {
			active = append(active, state.Anomalies...)
		}
		s.cfg.OnCycle(context.WithoutCancel(ctx), sortAnomalies(active))
	}

	return errors.Join(errs...)
}

// TriggerRefresh starts a non-blocking immediate polling cycle after a
// management write succeeded, so the dashboard cache reflects the change
// without waiting for the next 60s tick. Concurrent triggers coalesce into a
// single pending refresh.
func (s *Service) TriggerRefresh() {
	s.triggerMu.Lock()
	if s.triggerPending {
		s.triggerMu.Unlock()
		return
	}
	s.triggerPending = true
	s.triggerMu.Unlock()

	go func() {
		defer func() {
			s.triggerMu.Lock()
			s.triggerPending = false
			s.triggerMu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), s.cfg.Interval)
		defer cancel()
		if err := s.Refresh(ctx); err != nil {
			s.logger.Printf("poller: immediate refresh: %v", err)
		}
	}()
}

func targetLabel(target Target) string {
	if target.Name != "" {
		return target.Name
	}
	return target.ID
}

func prevAnomalies(state *InstanceState) []Anomaly {
	if state == nil {
		return nil
	}
	return state.Anomalies
}

// RefreshedAt returns the start time of the last completed polling cycle.
func (s *Service) RefreshedAt() time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.refreshedAt
}

// Instances returns a copy of the cached state of every instance, sorted by
// instance name and id.
func (s *Service) Instances() []InstanceState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]InstanceState, 0, len(s.cache))
	for _, state := range s.cache {
		out = append(out, state.Clone())
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].InstanceName != out[j].InstanceName {
			return out[i].InstanceName < out[j].InstanceName
		}
		return out[i].InstanceID < out[j].InstanceID
	})
	return out
}

// Snapshot returns the cached state (snapshot, freshness and active anomalies)
// of one instance.
func (s *Service) Snapshot(instanceID string) (InstanceState, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	state, ok := s.cache[instanceID]
	if !ok {
		return InstanceState{}, false
	}
	return state.Clone(), true
}

// Anomalies returns the currently active anomalies across all instances,
// sorted by severity, instance, type and subject.
func (s *Service) Anomalies() []Anomaly {
	s.mu.RLock()
	out := make([]Anomaly, 0)
	for _, state := range s.cache {
		out = append(out, state.Anomalies...)
	}
	s.mu.RUnlock()
	return sortAnomalies(out)
}

// InstanceAnomalies returns the currently active anomalies of one instance.
func (s *Service) InstanceAnomalies(instanceID string) []Anomaly {
	s.mu.RLock()
	defer s.mu.RUnlock()
	state, ok := s.cache[instanceID]
	if !ok {
		return nil
	}
	return sortAnomalies(state.Anomalies)
}

// RecordedAnomalies returns entries from the persisted anomaly log (newest
// first). A zero since returns the most recent entries.
func (s *Service) RecordedAnomalies(ctx context.Context, since time.Time) ([]Anomaly, error) {
	return s.store.ListRecorded(ctx, since)
}

// Overview builds the cached dashboard view: per-instance KPIs, aggregated
// totals and the active anomalies for the overview anomaly area.
func (s *Service) Overview() Overview {
	generatedAt := s.now().UTC()
	s.mu.RLock()
	states := make([]*InstanceState, 0, len(s.cache))
	for _, state := range s.cache {
		states = append(states, state)
	}
	refreshedAt := s.refreshedAt
	s.mu.RUnlock()
	sort.Slice(states, func(i, j int) bool {
		if states[i].InstanceName != states[j].InstanceName {
			return states[i].InstanceName < states[j].InstanceName
		}
		return states[i].InstanceID < states[j].InstanceID
	})

	overview := Overview{
		GeneratedAt: generatedAt,
		RefreshedAt: refreshedAt,
		Instances:   make([]InstanceOverview, 0, len(states)),
		Anomalies:   make([]Anomaly, 0),
		Summary: OverviewSummary{
			Instances:       len(states),
			TasksByStatus:   make(map[string]int),
			AnomaliesByType: make(map[string]int),
		},
	}

	for _, state := range states {
		item := InstanceOverview{
			InstanceID:      state.InstanceID,
			InstanceName:    state.InstanceName,
			FetchedAt:       state.FetchedAt,
			AttemptedAt:     state.AttemptedAt,
			LastError:       state.LastError,
			Healthy:         state.LastError == "" && !state.FetchedAt.IsZero(),
			TasksByStatus:   make(map[string]int),
			ActiveAnomalies: len(state.Anomalies),
		}
		if state.Snapshot != nil {
			snap := state.Snapshot
			item.Workspaces = len(snap.Workspaces)
			item.Members = len(snap.Members)
			item.Agents = len(snap.Agents)
			item.TasksTotal = len(snap.Issues)
			for _, issue := range snap.Issues {
				status := strings.ToLower(strings.TrimSpace(issue.Status))
				if status == "" {
					status = "unknown"
				}
				item.TasksByStatus[status]++
			}
			item.TasksInProgress = item.TasksByStatus["in_progress"]
			item.TasksBlocked = item.TasksByStatus["blocked"]
			item.Autopilots = len(snap.Autopilots)
			item.AutopilotRuns = len(snap.AutopilotRuns)
			for _, run := range snap.AutopilotRuns {
				if strings.EqualFold(strings.TrimSpace(run.Status), "failed") {
					item.AutopilotRunsFailed++
				}
			}
			item.RuntimesTotal = len(snap.Runtimes)
			for _, rt := range snap.Runtimes {
				switch {
				case strings.EqualFold(strings.TrimSpace(rt.Status), "online"):
					item.RuntimesOnline++
				case strings.EqualFold(strings.TrimSpace(rt.Status), "offline"):
					item.RuntimesOffline++
				}
			}
		}
		overview.Instances = append(overview.Instances, item)
		overview.Anomalies = append(overview.Anomalies, state.Anomalies...)

		summary := &overview.Summary
		if state.LastError != "" {
			summary.InstancesWithErrors++
		}
		summary.Workspaces += item.Workspaces
		summary.Members += item.Members
		summary.Agents += item.Agents
		summary.TasksTotal += item.TasksTotal
		summary.TasksInProgress += item.TasksInProgress
		summary.TasksBlocked += item.TasksBlocked
		for status, count := range item.TasksByStatus {
			summary.TasksByStatus[status] += count
		}
		summary.Autopilots += item.Autopilots
		summary.AutopilotRuns += item.AutopilotRuns
		summary.AutopilotRunsFailed += item.AutopilotRunsFailed
		summary.RuntimesTotal += item.RuntimesTotal
		summary.RuntimesOnline += item.RuntimesOnline
		summary.RuntimesOffline += item.RuntimesOffline
		summary.ActiveAnomalies += item.ActiveAnomalies
		for _, anomaly := range state.Anomalies {
			summary.AnomaliesByType[string(anomaly.Type)]++
		}
	}
	overview.Anomalies = sortAnomalies(overview.Anomalies)
	overview.Summary.ActiveAnomalies = len(overview.Anomalies)
	return overview
}

func sortAnomalies(in []Anomaly) []Anomaly {
	out := cloneAnomalies(in)
	if out == nil {
		return []Anomaly{}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Severity != b.Severity {
			return severityRank(a.Severity) < severityRank(b.Severity)
		}
		if a.InstanceName != b.InstanceName {
			return a.InstanceName < b.InstanceName
		}
		if a.Type != b.Type {
			return a.Type < b.Type
		}
		return a.SubjectID < b.SubjectID
	})
	return out
}

func severityRank(severity Severity) int {
	switch severity {
	case SeverityError:
		return 0
	case SeverityWarning:
		return 1
	default:
		return 2
	}
}
