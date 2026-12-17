// Package alert turns poller anomalies into persisted alert incidents and
// delivers notifications through the configured side-chat and email channels.
package alert

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/sarices/multica-hub/backend/internal/poller"
)

const (
	// ChannelSideChat posts an alert message into a Multica chat session.
	ChannelSideChat = "side_chat"
	// ChannelEmail sends an alert email through Resend or SMTP.
	ChannelEmail = "email"

	// EventTriggered is an alert created by a newly active anomaly.
	EventTriggered = "triggered"
	// EventTest is an operator-requested test notification.
	EventTest = "test"

	// DeliveryPending means the channel send is queued or waiting for retry.
	DeliveryPending = "pending"
	// DeliverySent means the channel accepted the notification.
	DeliverySent = "sent"
	// DeliveryFailed means all retry attempts failed.
	DeliveryFailed = "failed"
	// DeliverySkipped means the channel was not configured for this event.
	DeliverySkipped = "skipped"
)

// Channels lists every supported alert delivery channel.
func Channels() []string {
	return []string{ChannelSideChat, ChannelEmail}
}

// ValidChannel reports whether name is a supported channel.
func ValidChannel(name string) bool {
	return name == ChannelSideChat || name == ChannelEmail
}

// Notification is the channel-neutral payload for one alert event.
type Notification struct {
	EventID             string         `json:"event_id"`
	Kind                string         `json:"kind"`
	IncidentFingerprint string         `json:"incident_fingerprint,omitempty"`
	InstanceID          string         `json:"instance_id,omitempty"`
	InstanceName        string         `json:"instance_name,omitempty"`
	AnomalyType         string         `json:"anomaly_type,omitempty"`
	Severity            string         `json:"severity,omitempty"`
	SubjectType         string         `json:"subject_type,omitempty"`
	SubjectID           string         `json:"subject_id,omitempty"`
	WorkspaceID         string         `json:"workspace_id,omitempty"`
	Title               string         `json:"title"`
	Detail              string         `json:"detail,omitempty"`
	Metadata            map[string]any `json:"metadata,omitempty"`
	OccurredAt          time.Time      `json:"occurred_at"`
}

// AlertIncident is the persisted active/resolved state of one anomaly
// fingerprint. It prevents re-notifying the same alert every poll cycle.
type AlertIncident struct {
	Fingerprint  string         `json:"fingerprint"`
	InstanceID   string         `json:"instance_id"`
	InstanceName string         `json:"instance_name"`
	AnomalyType  string         `json:"type"`
	Severity     string         `json:"severity"`
	SubjectType  string         `json:"subject_type"`
	SubjectID    string         `json:"subject_id"`
	WorkspaceID  string         `json:"workspace_id,omitempty"`
	Title        string         `json:"title"`
	Detail       string         `json:"detail,omitempty"`
	Metadata     map[string]any `json:"metadata,omitempty"`
	Active       bool           `json:"active"`
	FirstSeenAt  time.Time      `json:"first_seen_at"`
	LastSeenAt   time.Time      `json:"last_seen_at"`
	ResolvedAt   time.Time      `json:"resolved_at,omitzero"`
	CreatedAt    time.Time      `json:"created_at"`
	UpdatedAt    time.Time      `json:"updated_at"`
}

// AlertDelivery is one channel delivery attempt record for an alert event.
type AlertDelivery struct {
	ID            string    `json:"id"`
	EventID       string    `json:"event_id"`
	Channel       string    `json:"channel"`
	Status        string    `json:"status"`
	Attempts      int       `json:"attempts"`
	LastError     string    `json:"last_error,omitempty"`
	NextAttemptAt time.Time `json:"next_attempt_at,omitzero"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
	SentAt        time.Time `json:"sent_at,omitzero"`
}

// AlertEvent is one notification event (triggered alert or operator test)
// together with its per-channel delivery records.
type AlertEvent struct {
	ID                  string          `json:"id"`
	IncidentFingerprint string          `json:"incident_fingerprint,omitempty"`
	Kind                string          `json:"kind"`
	InstanceID          string          `json:"instance_id,omitempty"`
	InstanceName        string          `json:"instance_name,omitempty"`
	AnomalyType         string          `json:"anomaly_type,omitempty"`
	Severity            string          `json:"severity,omitempty"`
	SubjectType         string          `json:"subject_type,omitempty"`
	SubjectID           string          `json:"subject_id,omitempty"`
	WorkspaceID         string          `json:"workspace_id,omitempty"`
	Title               string          `json:"title"`
	Detail              string          `json:"detail,omitempty"`
	Metadata            map[string]any  `json:"metadata,omitempty"`
	CreatedAt           time.Time       `json:"created_at"`
	Deliveries          []AlertDelivery `json:"deliveries"`
}

// Notification converts an event into the payload sent through channels.
func (e AlertEvent) Notification() Notification {
	return Notification{
		EventID:             e.ID,
		Kind:                e.Kind,
		IncidentFingerprint: e.IncidentFingerprint,
		InstanceID:          e.InstanceID,
		InstanceName:        e.InstanceName,
		AnomalyType:         e.AnomalyType,
		Severity:            e.Severity,
		SubjectType:         e.SubjectType,
		SubjectID:           e.SubjectID,
		WorkspaceID:         e.WorkspaceID,
		Title:               e.Title,
		Detail:              e.Detail,
		Metadata:            e.Metadata,
		OccurredAt:          e.CreatedAt,
	}
}

// DeliveryTask is a due delivery joined with the event it belongs to.
type DeliveryTask struct {
	Delivery     AlertDelivery
	Notification Notification
}

// EventFilter filters the alert event list.
type EventFilter struct {
	InstanceID string
	Kind       string
	Channel    string
	Status     string
	Limit      int
	Offset     int
}

// IncidentFilter filters the alert incident list.
type IncidentFilter struct {
	InstanceID string
	Type       string
	Severity   string
	Active     *bool
	Limit      int
	Offset     int
}

// DeliveryUpdate carries the mutable fields of a delivery row.
type DeliveryUpdate struct {
	Status        string
	Attempts      int
	LastError     string
	NextAttemptAt time.Time
	SentAt        time.Time
	UpdatedAt     time.Time
}

func anomalyTypeLabel(typ string) string {
	switch typ {
	case string(poller.AnomalyAutopilotRunFailed):
		return "Autopilot 运行失败"
	case string(poller.AnomalyRuntimeOffline):
		return "运行时离线"
	case string(poller.AnomalyTaskStale):
		return "任务超时未更新"
	default:
		if typ == "" {
			return "告警"
		}
		return typ
	}
}

func severityLabel(severity string) string {
	switch strings.ToLower(severity) {
	case "error":
		return "严重"
	case "warning":
		return "警告"
	default:
		return severity
	}
}

// FormatText renders a notification as readable plain text shared by both
// channels.
func FormatText(n Notification, publicURL string) string {
	title := strings.TrimSpace(n.Title)
	if title == "" {
		title = "Multica Hub 告警"
	}
	var b strings.Builder
	if n.Kind == EventTest {
		b.WriteString("Multica Hub 告警通道测试\n")
	} else {
		label := anomalyTypeLabel(n.AnomalyType)
		if n.Severity != "" {
			label = "[" + severityLabel(n.Severity) + "] " + label
		}
		b.WriteString("Multica Hub 告警通知\n")
		b.WriteString("类型：" + label + "\n")
	}
	b.WriteString("标题：" + title + "\n")
	if n.InstanceName != "" || n.InstanceID != "" {
		name := n.InstanceName
		if name == "" {
			name = n.InstanceID
		} else if n.InstanceID != "" && n.InstanceID != n.InstanceName {
			name += " (" + n.InstanceID + ")"
		}
		b.WriteString("实例：" + name + "\n")
	}
	if detail := strings.TrimSpace(n.Detail); detail != "" {
		b.WriteString("详情：" + detail + "\n")
	}
	if n.WorkspaceID != "" {
		b.WriteString("工作区：" + n.WorkspaceID + "\n")
	}
	if n.SubjectType != "" || n.SubjectID != "" {
		b.WriteString("对象：" + strings.TrimSpace(n.SubjectType+" "+n.SubjectID) + "\n")
	}
	if len(n.Metadata) > 0 {
		keys := make([]string, 0, len(n.Metadata))
		for key := range n.Metadata {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, key := range keys {
			parts = append(parts, fmt.Sprintf("%s=%v", key, n.Metadata[key]))
		}
		b.WriteString("附加信息：" + strings.Join(parts, ", ") + "\n")
	}
	if !n.OccurredAt.IsZero() {
		b.WriteString("时间：" + n.OccurredAt.UTC().Format(time.RFC3339) + "\n")
	}
	if publicURL != "" {
		b.WriteString("控制台：" + strings.TrimRight(publicURL, "/") + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}
