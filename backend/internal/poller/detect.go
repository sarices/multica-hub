package poller

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

type detectOptions struct {
	Now                    time.Time
	StaleTaskThreshold     time.Duration
	AutopilotFailureWindow time.Duration
}

// detectAnomalies inspects a snapshot and returns every anomaly currently
// present in it. The result is sorted deterministically by type and subject.
func detectAnomalies(target Target, snap Snapshot, opts detectOptions) []Anomaly {
	now := opts.Now.UTC()
	autopilotNames := make(map[string]string, len(snap.Autopilots))
	for _, ap := range snap.Autopilots {
		autopilotNames[ap.ID] = ap.Title
	}

	anomalies := make([]Anomaly, 0)

	for _, run := range snap.AutopilotRuns {
		if !strings.EqualFold(strings.TrimSpace(run.Status), "failed") || run.ID == "" {
			continue
		}
		failedAt := firstNonZeroTime(run.CompletedAt, run.TriggeredAt, run.CreatedAt)
		if opts.AutopilotFailureWindow > 0 && !failedAt.IsZero() && now.Sub(failedAt) > opts.AutopilotFailureWindow {
			continue
		}
		name := run.AutopilotName
		if name == "" {
			name = autopilotNames[run.AutopilotID]
		}
		if name == "" {
			name = run.AutopilotID
		}
		if name == "" {
			name = run.ID
		}
		detail := strings.TrimSpace(run.FailureReason)
		if detail == "" {
			detail = fmt.Sprintf("运行 %s 状态为 failed", run.ID)
		}
		meta := map[string]any{
			"autopilot_id": run.AutopilotID,
			"status":       run.Status,
		}
		if name != "" {
			meta["autopilot_title"] = name
		}
		if run.FailureReason != "" {
			meta["failure_reason"] = run.FailureReason
		}
		if run.ReasonCode != "" {
			meta["reason_code"] = run.ReasonCode
		}
		if run.Source != "" {
			meta["source"] = run.Source
		}
		if run.IssueID != "" {
			meta["issue_id"] = run.IssueID
		}
		if !failedAt.IsZero() {
			meta["failed_at"] = formatTime(failedAt)
		}
		anomalies = append(anomalies, Anomaly{
			Fingerprint:  Fingerprint(target.ID, AnomalyAutopilotRunFailed, SubjectAutopilotRun, run.ID),
			InstanceID:   target.ID,
			InstanceName: target.Name,
			Type:         AnomalyAutopilotRunFailed,
			Severity:     SeverityError,
			SubjectType:  SubjectAutopilotRun,
			SubjectID:    run.ID,
			WorkspaceID:  run.WorkspaceID,
			Title:        "Autopilot 运行失败：" + name,
			Detail:       detail,
			Metadata:     meta,
			DetectedAt:   now,
			RecordedAt:   now,
		})
	}

	for _, rt := range snap.Runtimes {
		if !strings.EqualFold(strings.TrimSpace(rt.Status), "offline") || rt.ID == "" {
			continue
		}
		name := strings.TrimSpace(rt.Name)
		if name == "" {
			name = rt.ID
		}
		detail := "暂无心跳记录"
		if !rt.LastSeenAt.IsZero() {
			detail = "最近心跳：" + formatTime(rt.LastSeenAt)
		}
		meta := map[string]any{
			"status": rt.Status,
		}
		if !rt.LastSeenAt.IsZero() {
			meta["last_seen_at"] = formatTime(rt.LastSeenAt)
		}
		if rt.RuntimeMode != "" {
			meta["runtime_mode"] = rt.RuntimeMode
		}
		if rt.Provider != "" {
			meta["provider"] = rt.Provider
		}
		if rt.DaemonID != "" {
			meta["daemon_id"] = rt.DaemonID
		}
		anomalies = append(anomalies, Anomaly{
			Fingerprint:  Fingerprint(target.ID, AnomalyRuntimeOffline, SubjectRuntime, rt.ID),
			InstanceID:   target.ID,
			InstanceName: target.Name,
			Type:         AnomalyRuntimeOffline,
			Severity:     SeverityError,
			SubjectType:  SubjectRuntime,
			SubjectID:    rt.ID,
			WorkspaceID:  rt.WorkspaceID,
			Title:        "运行时离线：" + name,
			Detail:       detail,
			Metadata:     meta,
			DetectedAt:   now,
			RecordedAt:   now,
		})
	}

	threshold := opts.StaleTaskThreshold
	if threshold <= 0 {
		threshold = DefaultStaleTaskThreshold
	}
	for _, issue := range snap.Issues {
		status := strings.ToLower(strings.TrimSpace(issue.Status))
		if (status != "in_progress" && status != "blocked") || issue.ID == "" {
			continue
		}
		updatedAt := firstNonZeroTime(issue.UpdatedAt, issue.LastActivityAt)
		if updatedAt.IsZero() {
			continue
		}
		staleFor := now.Sub(updatedAt)
		if staleFor <= threshold {
			continue
		}
		label := strings.TrimSpace(issue.Identifier)
		if label == "" {
			label = issue.ID
		}
		if title := strings.TrimSpace(issue.Title); title != "" {
			label += " " + title
		}
		hours := roundOneDecimal(staleFor.Hours())
		meta := map[string]any{
			"identifier":      issue.Identifier,
			"status":          issue.Status,
			"updated_at":      formatTime(updatedAt),
			"stale_hours":     hours,
			"threshold_hours": roundOneDecimal(threshold.Hours()),
		}
		if issue.AssigneeID != "" {
			meta["assignee_id"] = issue.AssigneeID
		}
		if issue.AssigneeType != "" {
			meta["assignee_type"] = issue.AssigneeType
		}
		if issue.AssigneeName != "" {
			meta["assignee_name"] = issue.AssigneeName
		}
		anomalies = append(anomalies, Anomaly{
			Fingerprint:  Fingerprint(target.ID, AnomalyTaskStale, SubjectTask, issue.ID),
			InstanceID:   target.ID,
			InstanceName: target.Name,
			Type:         AnomalyTaskStale,
			Severity:     SeverityWarning,
			SubjectType:  SubjectTask,
			SubjectID:    issue.ID,
			WorkspaceID:  issue.WorkspaceID,
			Title:        "任务超时未更新：" + label,
			Detail:       fmt.Sprintf("状态为 %s，已 %s未更新", issue.Status, formatHoursCN(staleFor)),
			Metadata:     meta,
			DetectedAt:   now,
			RecordedAt:   now,
		})
	}

	sort.Slice(anomalies, func(i, j int) bool {
		if anomalies[i].Type != anomalies[j].Type {
			return anomalies[i].Type < anomalies[j].Type
		}
		return anomalies[i].SubjectID < anomalies[j].SubjectID
	})
	return anomalies
}

func firstNonZeroTime(times ...time.Time) time.Time {
	for _, ts := range times {
		if !ts.IsZero() {
			return ts
		}
	}
	return time.Time{}
}

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

func formatHoursCN(d time.Duration) string {
	hours := d.Hours()
	if hours < 1 {
		minutes := d.Round(time.Minute).Minutes()
		return fmt.Sprintf("%d 分钟", int(minutes))
	}
	if math.Mod(hours, 1) == 0 {
		return fmt.Sprintf("%d 小时", int(hours))
	}
	return fmt.Sprintf("%.1f 小时", hours)
}

func roundOneDecimal(v float64) float64 {
	return math.Round(v*10) / 10
}
