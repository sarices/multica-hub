package poller

import (
	"testing"
	"time"
)

func TestDetectAnomalies(t *testing.T) {
	t0 := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	target := Target{ID: "inst-1", Name: "demo"}
	snap := Snapshot{
		Autopilots: []Autopilot{
			{ID: "ap-1", WorkspaceID: "ws-1", Title: "每日巡检", Status: "active"},
		},
		AutopilotRuns: []AutopilotRun{
			{
				ID:            "run-1",
				AutopilotID:   "ap-1",
				WorkspaceID:   "ws-1",
				Status:        "failed",
				FailureReason: "upstream timeout",
				CompletedAt:   t0.Add(-2 * time.Hour),
			},
			{
				ID:          "run-2",
				AutopilotID: "ap-1",
				Status:      "failed",
				CompletedAt: t0.Add(-30 * time.Hour),
			},
			{
				ID:          "run-3",
				AutopilotID: "ap-1",
				Status:      "completed",
				CompletedAt: t0.Add(-1 * time.Hour),
			},
			{
				ID:          "run-4",
				Status:      "running",
				TriggeredAt: t0.Add(-10 * time.Minute),
			},
		},
		Runtimes: []Runtime{
			{
				ID:          "rt-1",
				WorkspaceID: "ws-1",
				Name:        "atelier-runner",
				Status:      "offline",
				LastSeenAt:  t0.Add(-3 * time.Hour),
				Provider:    "codex",
			},
			{
				ID:          "rt-2",
				WorkspaceID: "ws-1",
				Name:        "online-runner",
				Status:      "online",
			},
		},
		Issues: []Issue{
			{
				ID:           "iss-1",
				WorkspaceID:  "ws-1",
				Identifier:   "BLUE-1",
				Title:        "旧任务",
				Status:       "in_progress",
				UpdatedAt:    t0.Add(-25 * time.Hour),
				AssigneeType: "agent",
				AssigneeID:   "agent-1",
			},
			{
				ID:          "iss-2",
				WorkspaceID: "ws-1",
				Identifier:  "BLUE-2",
				Title:       "阻塞任务",
				Status:      "blocked",
				UpdatedAt:   t0.Add(-48 * time.Hour),
			},
			{
				ID:         "iss-3",
				Identifier: "BLUE-3",
				Status:     "in_progress",
				UpdatedAt:  t0.Add(-24 * time.Hour),
			},
			{
				ID:         "iss-4",
				Identifier: "BLUE-4",
				Status:     "in_progress",
				UpdatedAt:  t0.Add(-24*time.Hour + time.Minute),
			},
			{
				ID:         "iss-5",
				Identifier: "BLUE-5",
				Status:     "done",
				UpdatedAt:  t0.Add(-72 * time.Hour),
			},
			{
				ID:             "iss-6",
				Identifier:     "BLUE-6",
				Status:         "blocked",
				LastActivityAt: t0.Add(-30 * time.Hour),
			},
			{
				ID:     "iss-7",
				Status: "in_progress",
			},
		},
	}

	got := detectAnomalies(target, snap, detectOptions{
		Now:                    t0,
		StaleTaskThreshold:     24 * time.Hour,
		AutopilotFailureWindow: 24 * time.Hour,
	})
	if len(got) != 5 {
		t.Fatalf("expected 5 anomalies, got %d: %+v", len(got), got)
	}

	wantOrder := []struct {
		typ         AnomalyType
		subjectType SubjectType
		subjectID   string
		severity    Severity
	}{
		{AnomalyAutopilotRunFailed, SubjectAutopilotRun, "run-1", SeverityError},
		{AnomalyRuntimeOffline, SubjectRuntime, "rt-1", SeverityError},
		{AnomalyTaskStale, SubjectTask, "iss-1", SeverityWarning},
		{AnomalyTaskStale, SubjectTask, "iss-2", SeverityWarning},
		{AnomalyTaskStale, SubjectTask, "iss-6", SeverityWarning},
	}
	for i, want := range wantOrder {
		a := got[i]
		if a.Type != want.typ || a.SubjectType != want.subjectType || a.SubjectID != want.subjectID {
			t.Errorf("anomaly %d: got (%s, %s, %s), want (%s, %s, %s)",
				i, a.Type, a.SubjectType, a.SubjectID, want.typ, want.subjectType, want.subjectID)
		}
		if a.Severity != want.severity {
			t.Errorf("anomaly %d: severity = %s, want %s", i, a.Severity, want.severity)
		}
		if a.InstanceID != target.ID || a.InstanceName != target.Name {
			t.Errorf("anomaly %d: instance = (%s, %s), want (%s, %s)",
				i, a.InstanceID, a.InstanceName, target.ID, target.Name)
		}
		wantFP := Fingerprint(target.ID, want.typ, want.subjectType, want.subjectID)
		if a.Fingerprint != wantFP {
			t.Errorf("anomaly %d: fingerprint = %s, want %s", i, a.Fingerprint, wantFP)
		}
		if !a.DetectedAt.Equal(t0) || !a.RecordedAt.Equal(t0) {
			t.Errorf("anomaly %d: timestamps = (%s, %s), want %s", i, a.DetectedAt, a.RecordedAt, t0)
		}
		if a.Title == "" {
			t.Errorf("anomaly %d: empty title", i)
		}
	}

	failedRun := got[0]
	if failedRun.Title != "Autopilot 运行失败：每日巡检" {
		t.Errorf("failed run title = %q", failedRun.Title)
	}
	if failedRun.Detail != "upstream timeout" {
		t.Errorf("failed run detail = %q", failedRun.Detail)
	}
	if failedRun.Metadata["autopilot_id"] != "ap-1" {
		t.Errorf("failed run metadata autopilot_id = %v", failedRun.Metadata["autopilot_id"])
	}

	offline := got[1]
	if offline.Title != "运行时离线：atelier-runner" {
		t.Errorf("offline runtime title = %q", offline.Title)
	}

	stale := got[2]
	if stale.Metadata["stale_hours"] != 25.0 {
		t.Errorf("stale metadata stale_hours = %v", stale.Metadata["stale_hours"])
	}
	if stale.Metadata["status"] != "in_progress" {
		t.Errorf("stale metadata status = %v", stale.Metadata["status"])
	}
	if stale.Detail != "状态为 in_progress，已 25 小时未更新" {
		t.Errorf("stale detail = %q", stale.Detail)
	}
}

func TestDetectAnomaliesFailureWindow(t *testing.T) {
	t0 := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	snap := Snapshot{
		AutopilotRuns: []AutopilotRun{
			{ID: "old-failed", AutopilotID: "ap-1", Status: "failed", CompletedAt: t0.Add(-72 * time.Hour)},
			{ID: "no-time-failed", AutopilotID: "ap-1", Status: "failed"},
		},
	}
	target := Target{ID: "inst-1", Name: "demo"}

	limited := detectAnomalies(target, snap, detectOptions{
		Now:                    t0,
		StaleTaskThreshold:     24 * time.Hour,
		AutopilotFailureWindow: 24 * time.Hour,
	})
	if len(limited) != 1 || limited[0].SubjectID != "no-time-failed" {
		t.Fatalf("with 24h window expected only no-time failure, got %+v", limited)
	}

	unlimited := detectAnomalies(target, snap, detectOptions{
		Now:                    t0,
		StaleTaskThreshold:     24 * time.Hour,
		AutopilotFailureWindow: 0,
	})
	if len(unlimited) != 2 {
		t.Fatalf("with disabled window expected 2 failures, got %d", len(unlimited))
	}
}

func TestDetectAnomaliesEmptySnapshot(t *testing.T) {
	got := detectAnomalies(Target{ID: "inst-1", Name: "demo"}, Snapshot{}, detectOptions{
		Now:                time.Now().UTC(),
		StaleTaskThreshold: 24 * time.Hour,
	})
	if len(got) != 0 {
		t.Fatalf("expected no anomalies, got %+v", got)
	}
}
