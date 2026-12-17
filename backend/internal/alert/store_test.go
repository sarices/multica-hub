package alert

import (
	"context"
	"testing"
	"time"

	"github.com/sarices/multica-hub/backend/internal/database"
	"github.com/sarices/multica-hub/backend/internal/poller"
)

func newTestStore(t *testing.T) *SQLiteStore {
	t.Helper()
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	store, err := NewSQLiteStore(db)
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	return store
}

func sampleAnomalies(now time.Time) []poller.Anomaly {
	return []poller.Anomaly{
		{
			Fingerprint:  "inst-1|autopilot_run_failed|autopilot_run|run-1",
			InstanceID:   "inst-1",
			InstanceName: "demo",
			Type:         poller.AnomalyAutopilotRunFailed,
			Severity:     poller.SeverityError,
			SubjectType:  poller.SubjectAutopilotRun,
			SubjectID:    "run-1",
			WorkspaceID:  "ws-1",
			Title:        "Autopilot 运行失败：每日巡检",
			Detail:       "upstream timeout",
			Metadata:     map[string]any{"automation": "每日巡检"},
			DetectedAt:   now,
			RecordedAt:   now,
		},
		{
			Fingerprint:  "inst-1|task_stale|task|issue-1",
			InstanceID:   "inst-1",
			InstanceName: "demo",
			Type:         poller.AnomalyTaskStale,
			Severity:     poller.SeverityWarning,
			SubjectType:  poller.SubjectTask,
			SubjectID:    "issue-1",
			WorkspaceID:  "ws-1",
			Title:        "任务超时未更新：BLUE-1 旧任务",
			Detail:       "状态为 in_progress，已 25 小时未更新",
			Metadata:     map[string]any{"stale_hours": 25.0},
			DetectedAt:   now,
			RecordedAt:   now,
		},
	}
}

func TestReconcileLifecycle(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	t0 := time.Date(2026, 12, 17, 4, 0, 0, 0, time.UTC)
	channels := []string{ChannelSideChat, ChannelEmail}
	anomalies := sampleAnomalies(t0)

	created, err := store.Reconcile(ctx, anomalies, channels, t0)
	if err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if created != 2 {
		t.Fatalf("created = %d, want 2", created)
	}

	active := true
	incidents, total, err := store.ListIncidents(ctx, IncidentFilter{Active: &active, Limit: 50})
	if err != nil {
		t.Fatalf("ListIncidents: %v", err)
	}
	if total != 2 || len(incidents) != 2 {
		t.Fatalf("incidents = %d/%d, want 2", total, len(incidents))
	}
	for _, incident := range incidents {
		if !incident.Active || !incident.FirstSeenAt.Equal(t0) || !incident.LastSeenAt.Equal(t0) {
			t.Fatalf("incident = %+v", incident)
		}
	}

	events, total, err := store.ListEvents(ctx, EventFilter{Limit: 50})
	if err != nil {
		t.Fatalf("ListEvents: %v", err)
	}
	if total != 2 || len(events) != 2 {
		t.Fatalf("events = %d/%d, want 2", total, len(events))
	}
	for _, event := range events {
		if event.Kind != EventTriggered || len(event.Deliveries) != 2 {
			t.Fatalf("event = %+v", event)
		}
		if event.Deliveries[0].Channel != ChannelSideChat || event.Deliveries[0].Status != DeliveryPending {
			t.Fatalf("deliveries = %+v", event.Deliveries)
		}
	}

	// Same anomalies on the next cycle must not create another event.
	t1 := t0.Add(time.Minute)
	created, err = store.Reconcile(ctx, anomalies, channels, t1)
	if err != nil {
		t.Fatalf("second Reconcile: %v", err)
	}
	if created != 0 {
		t.Fatalf("second created = %d, want 0", created)
	}
	_, total, _ = store.ListEvents(ctx, EventFilter{Limit: 50})
	if total != 2 {
		t.Fatalf("events after repeat = %d, want 2", total)
	}
	incidents, _, _ = store.ListIncidents(ctx, IncidentFilter{Active: &active})
	for _, incident := range incidents {
		if !incident.LastSeenAt.Equal(t1) || !incident.FirstSeenAt.Equal(t0) {
			t.Fatalf("repeat incident = %+v", incident)
		}
	}

	tasks, err := store.ListDueDeliveries(ctx, t1, 10)
	if err != nil {
		t.Fatalf("ListDueDeliveries: %v", err)
	}
	if len(tasks) != 4 {
		t.Fatalf("due deliveries = %d, want 4", len(tasks))
	}
	if tasks[0].Notification.Title == "" || tasks[0].Notification.InstanceName != "demo" {
		t.Fatalf("task notification = %+v", tasks[0].Notification)
	}
	if err := store.UpdateDelivery(ctx, tasks[0].Delivery.ID, DeliveryUpdate{
		Status: DeliverySent, Attempts: 1, UpdatedAt: t1, SentAt: t1,
	}); err != nil {
		t.Fatalf("UpdateDelivery: %v", err)
	}
	tasks, _ = store.ListDueDeliveries(ctx, t1, 10)
	if len(tasks) != 3 {
		t.Fatalf("due deliveries after update = %d, want 3", len(tasks))
	}

	// One anomaly recovers; its incident is resolved.
	t2 := t0.Add(2 * time.Minute)
	created, err = store.Reconcile(ctx, anomalies[:1], channels, t2)
	if err != nil {
		t.Fatalf("resolve Reconcile: %v", err)
	}
	if created != 0 {
		t.Fatalf("resolve created = %d, want 0", created)
	}
	incidents, _, _ = store.ListIncidents(ctx, IncidentFilter{})
	resolved := 0
	for _, incident := range incidents {
		if !incident.Active {
			resolved++
			if incident.ResolvedAt.IsZero() {
				t.Fatalf("resolved incident missing resolved_at: %+v", incident)
			}
		}
	}
	if resolved != 1 {
		t.Fatalf("resolved count = %d, want 1", resolved)
	}

	// Re-appearing anomaly creates a fresh event and resets first_seen_at.
	t3 := t0.Add(3 * time.Minute)
	created, err = store.Reconcile(ctx, anomalies, channels, t3)
	if err != nil {
		t.Fatalf("reactivate Reconcile: %v", err)
	}
	if created != 1 {
		t.Fatalf("reactivate created = %d, want 1", created)
	}
	_, total, _ = store.ListEvents(ctx, EventFilter{})
	if total != 3 {
		t.Fatalf("events after reactivation = %d, want 3", total)
	}
	incidents, _, _ = store.ListIncidents(ctx, IncidentFilter{Active: &active})
	if len(incidents) != 2 {
		t.Fatalf("active incidents after reactivation = %d, want 2", len(incidents))
	}
	for _, incident := range incidents {
		if incident.Fingerprint == anomalies[1].Fingerprint && !incident.FirstSeenAt.Equal(t3) {
			t.Fatalf("reactivated first_seen_at = %v, want %v", incident.FirstSeenAt, t3)
		}
	}
}

func TestEventFiltersAndTestEvents(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 4, 0, 0, 0, time.UTC)
	if _, err := store.Reconcile(ctx, sampleAnomalies(now), []string{ChannelEmail}, now); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	event, err := store.CreateTestEvent(ctx, Notification{
		Kind: EventTest, Title: "测试", Detail: "测试详情", OccurredAt: now,
	}, []string{ChannelEmail, ChannelSideChat}, now.Add(time.Second))
	if err != nil {
		t.Fatalf("CreateTestEvent: %v", err)
	}
	if len(event.Deliveries) != 2 {
		t.Fatalf("test deliveries = %d, want 2", len(event.Deliveries))
	}
	events, total, err := store.ListEvents(ctx, EventFilter{Kind: EventTest})
	if err != nil {
		t.Fatalf("ListEvents test: %v", err)
	}
	if total != 1 || len(events) != 1 || events[0].Kind != EventTest {
		t.Fatalf("test events = %d %+v", total, events)
	}
	events, total, err = store.ListEvents(ctx, EventFilter{Channel: ChannelSideChat})
	if err != nil {
		t.Fatalf("ListEvents channel: %v", err)
	}
	if total != 1 || len(events) != 1 || events[0].ID != event.ID {
		t.Fatalf("channel filtered events = %d %+v", total, events)
	}
	events, total, err = store.ListEvents(ctx, EventFilter{Channel: ChannelEmail, Status: DeliveryPending})
	if err != nil {
		t.Fatalf("ListEvents status: %v", err)
	}
	if total != 3 || len(events) != 3 {
		t.Fatalf("pending email events = %d, want 3", total)
	}
	_, total, err = store.ListEvents(ctx, EventFilter{InstanceID: "nope"})
	if err != nil || total != 0 {
		t.Fatalf("unknown instance total = %d, err = %v", total, err)
	}
}

func TestEventChannelAndStatusFilterMatchSameDelivery(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 4, 0, 0, 0, time.UTC)
	event, err := store.CreateTestEvent(ctx, Notification{
		Kind: EventTest, Title: "混合状态", OccurredAt: now,
	}, []string{ChannelSideChat, ChannelEmail}, now)
	if err != nil {
		t.Fatalf("CreateTestEvent: %v", err)
	}
	for _, delivery := range event.Deliveries {
		status := DeliveryFailed
		if delivery.Channel == ChannelSideChat {
			status = DeliverySent
		}
		if err := store.UpdateDelivery(ctx, delivery.ID, DeliveryUpdate{
			Status:    status,
			Attempts:  1,
			UpdatedAt: now,
		}); err != nil {
			t.Fatalf("UpdateDelivery %s: %v", delivery.Channel, err)
		}
	}

	cases := []struct {
		name    string
		channel string
		status  string
		want    int
	}{
		{name: "email sent", channel: ChannelEmail, status: DeliverySent, want: 0},
		{name: "email failed", channel: ChannelEmail, status: DeliveryFailed, want: 1},
		{name: "side chat sent", channel: ChannelSideChat, status: DeliverySent, want: 1},
		{name: "side chat failed", channel: ChannelSideChat, status: DeliveryFailed, want: 0},
		{name: "email only", channel: ChannelEmail, want: 1},
		{name: "sent only", status: DeliverySent, want: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			events, total, err := store.ListEvents(ctx, EventFilter{Channel: tc.channel, Status: tc.status})
			if err != nil {
				t.Fatalf("ListEvents: %v", err)
			}
			if total != tc.want || len(events) != tc.want {
				t.Fatalf("total=%d events=%d, want %d", total, len(events), tc.want)
			}
		})
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	if _, ok, err := store.GetSetting(ctx, "k"); err != nil || ok {
		t.Fatalf("missing setting = ok:%v err:%v", ok, err)
	}
	now := time.Date(2026, 12, 17, 4, 0, 0, 0, time.UTC)
	if err := store.SetSetting(ctx, "k", "v1", now); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	if value, ok, err := store.GetSetting(ctx, "k"); err != nil || !ok || value != "v1" {
		t.Fatalf("GetSetting = %q %v %v", value, ok, err)
	}
	if err := store.SetSetting(ctx, "k", "v2", now); err != nil {
		t.Fatalf("SetSetting update: %v", err)
	}
	if value, _, _ := store.GetSetting(ctx, "k"); value != "v2" {
		t.Fatalf("updated setting = %q", value)
	}
	if err := store.DeleteSetting(ctx, "k"); err != nil {
		t.Fatalf("DeleteSetting: %v", err)
	}
	if _, ok, _ := store.GetSetting(ctx, "k"); ok {
		t.Fatal("setting still exists after delete")
	}
}

func TestInstanceAlertSettingPersistence(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 4, 0, 0, 0, time.UTC)

	enabled, err := store.InstanceAlertsEnabled(ctx, "inst-1")
	if err != nil || !enabled {
		t.Fatalf("default InstanceAlertsEnabled = %v, %v; want true", enabled, err)
	}
	disabled, err := store.DisabledInstanceAlertIDs(ctx)
	if err != nil || len(disabled) != 0 {
		t.Fatalf("default disabled IDs = %v, %v; want empty", disabled, err)
	}
	if err := store.SetInstanceAlertsEnabled(ctx, "INST-1", false, now); err != nil {
		t.Fatalf("SetInstanceAlertsEnabled false: %v", err)
	}
	if enabled, err := store.InstanceAlertsEnabled(ctx, "inst-1"); err != nil || enabled {
		t.Fatalf("disabled InstanceAlertsEnabled = %v, %v; want false", enabled, err)
	}
	disabled, err = store.DisabledInstanceAlertIDs(ctx)
	if err != nil || len(disabled) != 1 {
		t.Fatalf("disabled IDs = %v, %v; want [inst-1]", disabled, err)
	}
	if _, ok := disabled["inst-1"]; !ok {
		t.Fatalf("disabled IDs = %v, want inst-1", disabled)
	}
	if err := store.SetSetting(ctx, "instance_alerts:inst-2", "enabled", now); err != nil {
		t.Fatalf("SetSetting explicit enabled: %v", err)
	}
	if disabled, err := store.DisabledInstanceAlertIDs(ctx); err != nil || len(disabled) != 1 {
		t.Fatalf("disabled IDs with explicit enabled = %v, %v", disabled, err)
	}
	if err := store.SetInstanceAlertsEnabled(ctx, "inst-1", true, now); err != nil {
		t.Fatalf("SetInstanceAlertsEnabled true: %v", err)
	}
	if enabled, err := store.InstanceAlertsEnabled(ctx, "inst-1"); err != nil || !enabled {
		t.Fatalf("re-enabled InstanceAlertsEnabled = %v, %v; want true", enabled, err)
	}
	if disabled, err := store.DisabledInstanceAlertIDs(ctx); err != nil || len(disabled) != 0 {
		t.Fatalf("disabled IDs after enable = %v, %v; want empty", disabled, err)
	}
}

func TestResolveInstanceIncidentsAndSkipPendingDeliveries(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 4, 0, 0, 0, time.UTC)
	anomalies := sampleAnomalies(now)
	prod := poller.Anomaly{
		Fingerprint:  "inst-2|task_stale|task|issue-2",
		InstanceID:   "inst-2",
		InstanceName: "prod",
		Type:         poller.AnomalyTaskStale,
		Severity:     poller.SeverityWarning,
		SubjectType:  poller.SubjectTask,
		SubjectID:    "issue-2",
		Title:        "任务超时未更新：PROD-2",
		DetectedAt:   now,
		RecordedAt:   now,
	}
	anomalies = append(anomalies, prod)
	channels := []string{ChannelSideChat, ChannelEmail}
	created, err := store.Reconcile(ctx, anomalies, channels, now)
	if err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if created != 3 {
		t.Fatalf("created = %d, want 3", created)
	}

	later := now.Add(time.Minute)
	resolved, err := store.ResolveInstanceIncidents(ctx, "inst-1", later)
	if err != nil || resolved != 2 {
		t.Fatalf("ResolveInstanceIncidents = %d, %v; want 2", resolved, err)
	}
	active := true
	incidents, total, err := store.ListIncidents(ctx, IncidentFilter{Active: &active})
	if err != nil || total != 1 || incidents[0].InstanceID != "inst-2" {
		t.Fatalf("active incidents = %d %+v err=%v", total, incidents, err)
	}
	inactive := false
	incidents, total, _ = store.ListIncidents(ctx, IncidentFilter{Active: &inactive})
	if total != 2 {
		t.Fatalf("resolved incidents = %d, want 2", total)
	}
	for _, incident := range incidents {
		if incident.InstanceID != "inst-1" || incident.ResolvedAt.IsZero() {
			t.Fatalf("resolved incident = %+v", incident)
		}
	}

	skipped, err := store.SkipPendingDeliveriesForInstance(ctx, "inst-1", "disabled", later)
	if err != nil || skipped != 4 {
		t.Fatalf("SkipPendingDeliveriesForInstance = %d, %v; want 4", skipped, err)
	}
	tasks, err := store.ListDueDeliveries(ctx, later, 50)
	if err != nil || len(tasks) != 2 {
		t.Fatalf("due deliveries after skip = %d, %v; want 2", len(tasks), err)
	}
	for _, task := range tasks {
		if task.Notification.InstanceID != "inst-2" {
			t.Fatalf("pending delivery for disabled instance: %+v", task.Notification)
		}
	}
	events, _, err := store.ListEvents(ctx, EventFilter{InstanceID: "inst-1"})
	if err != nil || len(events) != 2 {
		t.Fatalf("inst-1 events = %d, %v; want 2", len(events), err)
	}
	for _, event := range events {
		for _, delivery := range event.Deliveries {
			if delivery.Status != DeliverySkipped || delivery.LastError != "disabled" {
				t.Fatalf("skipped delivery = %+v", delivery)
			}
		}
	}
}
