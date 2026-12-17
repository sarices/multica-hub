package alert

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sarices/multica-hub/backend/internal/poller"
)

const (
	defaultRetryBase   = 10 * time.Second
	maxRetryDelay      = 5 * time.Minute
	defaultSendTimeout = 30 * time.Second
	deliveryBatchSize  = 20
)

// Channel is one alert delivery transport.
type Channel interface {
	Name() string
	Configured() bool
	Send(ctx context.Context, n Notification) error
}

// ChannelStatus is the secret-free status shown by the alerts API.
type ChannelStatus struct {
	Configured     bool   `json:"configured"`
	Provider       string `json:"provider,omitempty"`
	RecipientCount int    `json:"recipient_count,omitempty"`
}

// ChannelDescriber optionally exposes channel status details.
type ChannelDescriber interface {
	ChannelStatus() ChannelStatus
}

// ChannelsStatus reports which alert channels are configured.
type ChannelsStatus struct {
	SideChat ChannelStatus `json:"side_chat"`
	Email    ChannelStatus `json:"email"`
}

// TestResult is the synchronous result for one requested test channel.
type TestResult struct {
	Channel string `json:"channel"`
	Status  string `json:"status"`
	Error   string `json:"error,omitempty"`
}

// Service reconciles anomalies into alert incidents and delivers events.
type Service struct {
	store          *SQLiteStore
	channels       map[string]Channel
	order          []string
	logger         *log.Logger
	now            func() time.Time
	maxAttempts    int
	retryBase      time.Duration
	retryMu        sync.Mutex
	wake           chan struct{}
	envDisabled    []string
	envDisabledSet map[string]struct{}
	scopeMu        sync.Mutex
}

// Options tunes the alert service.
type Options struct {
	Logger            *log.Logger
	Now               func() time.Time
	MaxAttempts       int
	RetryBase         time.Duration
	Channels          []Channel
	DisabledInstances []string
}

// NewService creates an alert service backed by store.
func NewService(store *SQLiteStore, opts Options) *Service {
	if opts.Logger == nil {
		opts.Logger = log.Default()
	}
	if opts.Now == nil {
		opts.Now = func() time.Time { return time.Now().UTC() }
	}
	if opts.MaxAttempts <= 0 {
		opts.MaxAttempts = 5
	}
	if opts.RetryBase <= 0 {
		opts.RetryBase = defaultRetryBase
	}
	channels := make(map[string]Channel, len(opts.Channels))
	order := make([]string, 0, len(opts.Channels))
	for _, channel := range opts.Channels {
		if channel == nil || !ValidChannel(channel.Name()) {
			continue
		}
		if _, dup := channels[channel.Name()]; dup {
			continue
		}
		channels[channel.Name()] = channel
		order = append(order, channel.Name())
	}
	sort.Slice(order, func(i, j int) bool {
		return channelRank(order[i]) < channelRank(order[j])
	})
	envDisabled := make([]string, 0, len(opts.DisabledInstances))
	envDisabledSet := make(map[string]struct{}, len(opts.DisabledInstances))
	for _, raw := range opts.DisabledInstances {
		value := strings.TrimSpace(raw)
		if value == "" {
			continue
		}
		key := normalizeInstanceKey(value)
		if _, dup := envDisabledSet[key]; dup {
			continue
		}
		envDisabledSet[key] = struct{}{}
		envDisabled = append(envDisabled, value)
	}
	return &Service{
		store:          store,
		channels:       channels,
		order:          order,
		logger:         opts.Logger,
		now:            opts.Now,
		maxAttempts:    opts.MaxAttempts,
		retryBase:      opts.RetryBase,
		wake:           make(chan struct{}, 1),
		envDisabled:    envDisabled,
		envDisabledSet: envDisabledSet,
	}
}

func normalizeInstanceKey(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

// EnvDisabledInstances returns the configured force-disable list.
func (s *Service) EnvDisabledInstances() []string {
	if s == nil || len(s.envDisabled) == 0 {
		return []string{}
	}
	return append([]string(nil), s.envDisabled...)
}

// InstanceDisabledByEnv reports whether instanceID or instanceName matches
// the HUB_ALERT_DISABLED_INSTANCES force-disable list.
func (s *Service) InstanceDisabledByEnv(instanceID, instanceName string) bool {
	if s == nil || len(s.envDisabledSet) == 0 {
		return false
	}
	if instanceID != "" {
		if _, ok := s.envDisabledSet[normalizeInstanceKey(instanceID)]; ok {
			return true
		}
	}
	if instanceName != "" {
		if _, ok := s.envDisabledSet[normalizeInstanceKey(instanceName)]; ok {
			return true
		}
	}
	return false
}

func (s *Service) disabledBySet(instanceID, instanceName string, persisted map[string]struct{}) bool {
	if s.InstanceDisabledByEnv(instanceID, instanceName) {
		return true
	}
	id := normalizeInstanceKey(instanceID)
	if id == "" {
		return false
	}
	_, ok := persisted[id]
	return ok
}

// InstanceAlertsEnabled returns the persisted per-instance switch (default on).
func (s *Service) InstanceAlertsEnabled(ctx context.Context, instanceID string) (bool, error) {
	if s == nil || s.store == nil {
		return true, fmt.Errorf("alert service is unavailable")
	}
	return s.store.InstanceAlertsEnabled(ctx, instanceID)
}

// SetInstanceAlertsEnabled persists the per-instance alert switch. Disabling
// takes effect immediately: active incidents are resolved and pending
// deliveries are skipped. Enabling applies on the next reconciliation cycle;
// callers can trigger an immediate poll refresh.
func (s *Service) SetInstanceAlertsEnabled(ctx context.Context, instanceID string, enabled bool) error {
	if s == nil || s.store == nil {
		return fmt.Errorf("alert service is unavailable")
	}
	id := strings.TrimSpace(instanceID)
	if id == "" {
		return &ValidationError{Field: "instance_id", Message: "is required"}
	}
	s.scopeMu.Lock()
	defer s.scopeMu.Unlock()
	now := s.now()
	if err := s.store.SetInstanceAlertsEnabled(ctx, id, enabled, now); err != nil {
		return err
	}
	if enabled {
		s.Wake()
		return nil
	}
	if _, err := s.store.ResolveInstanceIncidents(ctx, id, now); err != nil {
		return err
	}
	if _, err := s.store.SkipPendingDeliveriesForInstance(ctx, id, disabledInstanceReason, now); err != nil {
		return err
	}
	return nil
}

func channelRank(channel string) int {
	if channel == ChannelSideChat {
		return 0
	}
	return 1
}

// ConfiguredChannels returns the configured channel names in stable order.
func (s *Service) ConfiguredChannels() []string {
	out := make([]string, 0, len(s.order))
	for _, name := range s.order {
		if channel := s.channels[name]; channel != nil && channel.Configured() {
			out = append(out, name)
		}
	}
	return out
}

// ChannelsStatus reports the configured state of every supported channel.
func (s *Service) ChannelsStatus() ChannelsStatus {
	var status ChannelsStatus
	for _, name := range Channels() {
		channel := s.channels[name]
		info := ChannelStatus{}
		if channel != nil {
			info.Configured = channel.Configured()
			if describer, ok := channel.(ChannelDescriber); ok {
				info = describer.ChannelStatus()
			}
		}
		switch name {
		case ChannelSideChat:
			status.SideChat = info
		case ChannelEmail:
			status.Email = info
		}
	}
	return status
}

// Evaluate reconciles the active anomalies reported by the poller. It is
// called after every poll cycle.
func (s *Service) Evaluate(ctx context.Context, active []poller.Anomaly) {
	if s == nil || s.store == nil {
		return
	}
	s.scopeMu.Lock()
	defer s.scopeMu.Unlock()
	persistedDisabled, err := s.store.DisabledInstanceAlertIDs(ctx)
	if err != nil {
		s.logger.Printf("alert: load instance alert switches: %v", err)
		persistedDisabled = nil
	}
	scoped := make([]poller.Anomaly, 0, len(active))
	for _, anomaly := range active {
		if s.disabledBySet(anomaly.InstanceID, anomaly.InstanceName, persistedDisabled) {
			continue
		}
		scoped = append(scoped, anomaly)
	}
	created, err := s.store.Reconcile(ctx, scoped, s.ConfiguredChannels(), s.now())
	if err != nil {
		s.logger.Printf("alert: reconcile anomalies: %v", err)
		return
	}
	if created > 0 {
		s.Wake()
	}
}

// Wake nudges the delivery worker to process pending deliveries immediately.
func (s *Service) Wake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Run processes pending alert deliveries until ctx is cancelled.
func (s *Service) Run(ctx context.Context) {
	s.ProcessDue(ctx)
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
			s.ProcessDue(ctx)
		case <-ticker.C:
			s.ProcessDue(ctx)
		}
	}
}

// ProcessDue sends pending deliveries whose retry time has arrived.
func (s *Service) ProcessDue(ctx context.Context) {
	if s == nil || s.store == nil {
		return
	}
	s.retryMu.Lock()
	defer s.retryMu.Unlock()
	for {
		if ctx.Err() != nil {
			return
		}
		tasks, err := s.store.ListDueDeliveries(ctx, s.now(), deliveryBatchSize)
		if err != nil {
			s.logger.Printf("alert: list due deliveries: %v", err)
			return
		}
		if len(tasks) == 0 {
			return
		}
		for _, task := range tasks {
			s.deliver(ctx, task)
		}
		if len(tasks) < deliveryBatchSize {
			return
		}
	}
}

func (s *Service) deliver(ctx context.Context, task DeliveryTask) {
	now := s.now()
	delivery := task.Delivery
	if s.InstanceDisabledByEnv(task.Notification.InstanceID, task.Notification.InstanceName) {
		s.skipDisabledDelivery(ctx, delivery, now)
		return
	}
	if task.Notification.InstanceID != "" {
		enabled, err := s.store.InstanceAlertsEnabled(ctx, task.Notification.InstanceID)
		if err != nil {
			s.logger.Printf("alert: read instance alert switch: %v", err)
		} else if !enabled {
			s.skipDisabledDelivery(ctx, delivery, now)
			return
		}
	}
	channel := s.channels[delivery.Channel]
	attempts := delivery.Attempts + 1
	if channel == nil || !channel.Configured() {
		_ = s.store.UpdateDelivery(ctx, delivery.ID, DeliveryUpdate{
			Status:    DeliverySkipped,
			Attempts:  attempts,
			LastError: "channel is not configured",
			UpdatedAt: now,
		})
		return
	}
	sendCtx, cancel := context.WithTimeout(ctx, defaultSendTimeout)
	err := channel.Send(sendCtx, task.Notification)
	cancel()
	if err == nil {
		if updateErr := s.store.UpdateDelivery(ctx, delivery.ID, DeliveryUpdate{
			Status:    DeliverySent,
			Attempts:  attempts,
			UpdatedAt: now,
			SentAt:    now,
		}); updateErr != nil {
			s.logger.Printf("alert: mark delivery %s sent: %v", delivery.ID, updateErr)
		}
		return
	}
	summary := truncateRunes(strings.TrimSpace(err.Error()), maxEmailErrorRunes)
	if attempts < s.maxAttempts {
		next := now.Add(s.backoff(attempts))
		s.logger.Printf("alert: delivery %s via %s failed (attempt %d/%d), retrying at %s: %s",
			delivery.ID, delivery.Channel, attempts, s.maxAttempts, next.Format(time.RFC3339), summary)
		if updateErr := s.store.UpdateDelivery(ctx, delivery.ID, DeliveryUpdate{
			Status:        DeliveryPending,
			Attempts:      attempts,
			LastError:     summary,
			NextAttemptAt: next,
			UpdatedAt:     now,
		}); updateErr != nil {
			s.logger.Printf("alert: schedule delivery retry %s: %v", delivery.ID, updateErr)
		}
		return
	}
	s.logger.Printf("alert: delivery %s via %s failed permanently after %d attempts: %s",
		delivery.ID, delivery.Channel, attempts, summary)
	if updateErr := s.store.UpdateDelivery(ctx, delivery.ID, DeliveryUpdate{
		Status:    DeliveryFailed,
		Attempts:  attempts,
		LastError: summary,
		UpdatedAt: now,
	}); updateErr != nil {
		s.logger.Printf("alert: mark delivery %s failed: %v", delivery.ID, updateErr)
	}
}

func (s *Service) skipDisabledDelivery(ctx context.Context, delivery AlertDelivery, now time.Time) {
	_ = s.store.UpdateDelivery(ctx, delivery.ID, DeliveryUpdate{
		Status:    DeliverySkipped,
		Attempts:  delivery.Attempts,
		LastError: disabledInstanceReason,
		UpdatedAt: now,
	})
}

func (s *Service) backoff(attempts int) time.Duration {
	delay := s.retryBase
	for i := 1; i < attempts; i++ {
		delay *= 2
		if delay >= maxRetryDelay {
			return maxRetryDelay
		}
	}
	if delay > maxRetryDelay {
		return maxRetryDelay
	}
	return delay
}

// SendTest creates a test event and synchronously sends it to the requested
// channels (or every configured channel when channels is empty).
func (s *Service) SendTest(ctx context.Context, title, detail string, channels []string) (AlertEvent, []TestResult, error) {
	if s == nil || s.store == nil {
		return AlertEvent{}, nil, fmt.Errorf("alert service is unavailable")
	}
	requested := make([]string, 0, len(channels))
	seen := make(map[string]struct{}, len(channels))
	for _, channel := range channels {
		channel = strings.TrimSpace(channel)
		if channel == "" {
			continue
		}
		if !ValidChannel(channel) {
			return AlertEvent{}, nil, &ValidationError{Field: "channels", Message: "must contain side_chat and/or email"}
		}
		if _, dup := seen[channel]; dup {
			continue
		}
		seen[channel] = struct{}{}
		requested = append(requested, channel)
	}
	if len(requested) == 0 {
		requested = s.ConfiguredChannels()
	}
	if len(requested) == 0 {
		return AlertEvent{}, nil, ErrNoChannels
	}
	now := s.now()
	if strings.TrimSpace(title) == "" {
		title = "Multica Hub 通知通道测试"
	}
	notif := Notification{
		Kind:       EventTest,
		Title:      strings.TrimSpace(title),
		Detail:     strings.TrimSpace(detail),
		OccurredAt: now,
	}
	s.retryMu.Lock()
	defer s.retryMu.Unlock()
	event, err := s.store.CreateTestEvent(ctx, notif, requested, now)
	if err != nil {
		return AlertEvent{}, nil, err
	}
	results := make([]TestResult, 0, len(event.Deliveries))
	for i := range event.Deliveries {
		delivery := &event.Deliveries[i]
		now = s.now()
		channel := s.channels[delivery.Channel]
		if channel == nil || !channel.Configured() {
			message := "channel is not configured"
			delivery.Status = DeliverySkipped
			delivery.Attempts = 1
			delivery.LastError = message
			delivery.NextAttemptAt = time.Time{}
			delivery.UpdatedAt = now
			_ = s.store.UpdateDelivery(ctx, delivery.ID, DeliveryUpdate{
				Status:    DeliverySkipped,
				Attempts:  1,
				LastError: message,
				UpdatedAt: now,
			})
			results = append(results, TestResult{Channel: delivery.Channel, Status: DeliverySkipped, Error: message})
			continue
		}
		sendCtx, cancel := context.WithTimeout(ctx, defaultSendTimeout)
		sendErr := channel.Send(sendCtx, notif)
		cancel()
		delivery.Attempts = 1
		delivery.UpdatedAt = now
		if sendErr != nil {
			message := truncateRunes(strings.TrimSpace(sendErr.Error()), maxEmailErrorRunes)
			delivery.Status = DeliveryFailed
			delivery.LastError = message
			delivery.NextAttemptAt = time.Time{}
			_ = s.store.UpdateDelivery(ctx, delivery.ID, DeliveryUpdate{
				Status:    DeliveryFailed,
				Attempts:  1,
				LastError: message,
				UpdatedAt: now,
			})
			results = append(results, TestResult{Channel: delivery.Channel, Status: DeliveryFailed, Error: message})
			continue
		}
		delivery.Status = DeliverySent
		delivery.LastError = ""
		delivery.NextAttemptAt = time.Time{}
		delivery.SentAt = now
		_ = s.store.UpdateDelivery(ctx, delivery.ID, DeliveryUpdate{
			Status:    DeliverySent,
			Attempts:  1,
			UpdatedAt: now,
			SentAt:    now,
		})
		results = append(results, TestResult{Channel: delivery.Channel, Status: DeliverySent})
	}
	return event, results, nil
}

// ValidationError is a request validation failure with a field name.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return e.Message }

// ErrNoChannels is returned when no alert channel is configured.
var ErrNoChannels = fmt.Errorf("no alert channel is configured")

// ListEvents returns alert events with delivery details.
func (s *Service) ListEvents(ctx context.Context, filter EventFilter) ([]AlertEvent, int, error) {
	return s.store.ListEvents(ctx, filter)
}

// ListIncidents returns alert incident state.
func (s *Service) ListIncidents(ctx context.Context, filter IncidentFilter) ([]AlertIncident, int, error) {
	return s.store.ListIncidents(ctx, filter)
}

// Store returns the underlying alert store.
func (s *Service) Store() *SQLiteStore { return s.store }

// ChannelStatus implements ChannelDescriber for the email notifier.
func (n *EmailNotifier) ChannelStatus() ChannelStatus {
	return ChannelStatus{
		Configured:     n.Configured(),
		Provider:       n.cfg.Provider(),
		RecipientCount: len(n.cfg.To),
	}
}

// ChannelStatus implements ChannelDescriber for the side-chat notifier.
func (n *SideChatNotifier) ChannelStatus() ChannelStatus {
	return ChannelStatus{Configured: n.Configured()}
}
