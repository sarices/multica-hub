package alert

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sarices/multica-hub/backend/internal/config"
	"github.com/sarices/multica-hub/backend/internal/instance"
	"github.com/sarices/multica-hub/backend/internal/multica"
)

// InstanceProvider is the subset of the instance registry the side-chat
// notifier needs.
type InstanceProvider interface {
	Get(ctx context.Context, instanceID string) (*instance.View, error)
	Credentials(ctx context.Context, instanceID string) (instance.Credentials, error)
}

// SettingStore persists the auto-created chat session id.
type SettingStore interface {
	GetSetting(ctx context.Context, key string) (string, bool, error)
	SetSetting(ctx context.Context, key, value string, now time.Time) error
	DeleteSetting(ctx context.Context, key string) error
}

// ChatClient is the mutating Multica chat surface used by the notifier.
// *multica.Client implements it.
type ChatClient interface {
	CreateChatSession(ctx context.Context, workspaceID, agentID, title string) (*multica.ChatSession, error)
	SendChatMessage(ctx context.Context, workspaceID, sessionID, content string) (*multica.ChatMessageResult, error)
}

// SideChatNotifier posts alerts into a Multica chat session so they appear in
// the instance's chat / side-chat list.
type SideChatNotifier struct {
	cfg       config.SideChatConfig
	instances InstanceProvider
	settings  SettingStore
	timeout   time.Duration
	publicURL string
	newClient func(cfg multica.Config) (ChatClient, error)
}

// NewSideChatNotifier creates a side-chat notifier.
func NewSideChatNotifier(cfg config.SideChatConfig, instances InstanceProvider, settings SettingStore, timeout time.Duration, publicURL string) *SideChatNotifier {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	return &SideChatNotifier{
		cfg:       cfg,
		instances: instances,
		settings:  settings,
		timeout:   timeout,
		publicURL: publicURL,
		newClient: func(cfg multica.Config) (ChatClient, error) {
			return multica.NewClient(cfg)
		},
	}
}

// Name returns the channel name.
func (n *SideChatNotifier) Name() string { return ChannelSideChat }

// Configured reports whether all required side-chat settings are present.
func (n *SideChatNotifier) Configured() bool { return n.cfg.Complete() }

// Send posts one alert message into the configured chat session.
func (n *SideChatNotifier) Send(ctx context.Context, notif Notification) error {
	if !n.cfg.Complete() {
		return fmt.Errorf("side chat channel is not configured")
	}
	if n.instances == nil || n.settings == nil {
		return fmt.Errorf("side chat channel dependencies are unavailable")
	}
	view, err := n.instances.Get(ctx, n.cfg.InstanceID)
	if err != nil {
		return fmt.Errorf("load side chat instance: %w", err)
	}
	creds, err := n.instances.Credentials(ctx, n.cfg.InstanceID)
	if err != nil {
		return fmt.Errorf("decrypt side chat instance credentials: %w", err)
	}
	if strings.TrimSpace(creds.OwnerPAT) == "" {
		return fmt.Errorf("side chat instance has no owner PAT configured")
	}
	client, err := n.newClient(multica.Config{
		BaseURL: view.APIURL,
		Token:   creds.OwnerPAT,
		Timeout: n.timeout,
	})
	if err != nil {
		return fmt.Errorf("create side chat client: %w", err)
	}
	content := FormatText(notif, n.publicURL)
	key := n.sessionKey()

	sessionID := strings.TrimSpace(n.cfg.SessionID)
	explicit := sessionID != ""
	if sessionID == "" {
		stored, ok, err := n.settings.GetSetting(ctx, key)
		if err != nil {
			return err
		}
		if ok && strings.TrimSpace(stored) != "" {
			sessionID = strings.TrimSpace(stored)
		}
	}
	if sessionID == "" {
		created, err := n.createSession(ctx, client)
		if err != nil {
			return err
		}
		sessionID = created
	}
	_, sendErr := client.SendChatMessage(ctx, n.cfg.WorkspaceID, sessionID, content)
	if sendErr == nil {
		return nil
	}
	if explicit || !isChatSessionGone(sendErr) {
		return fmt.Errorf("send side chat message: %w", describeSideChatError(sendErr))
	}
	// The cached session was deleted or archived upstream; drop it and create a
	// fresh session once.
	_ = n.settings.DeleteSetting(ctx, key)
	created, err := n.createSession(ctx, client)
	if err != nil {
		return err
	}
	if _, err := client.SendChatMessage(ctx, n.cfg.WorkspaceID, created, content); err != nil {
		return fmt.Errorf("send side chat message after recreating session: %w", describeSideChatError(err))
	}
	return nil
}

func describeSideChatError(err error) error {
	var httpErr *multica.HTTPError
	if errors.As(err, &httpErr) && httpErr.Code == "agent_runtime_required" {
		return fmt.Errorf("%w (bind a runtime to the configured alert agent in Multica)", err)
	}
	return err
}

func (n *SideChatNotifier) createSession(ctx context.Context, client ChatClient) (string, error) {
	session, err := client.CreateChatSession(ctx, n.cfg.WorkspaceID, n.cfg.AgentID, n.cfg.Title)
	if err != nil {
		return "", fmt.Errorf("create side chat session: %w", err)
	}
	sessionID := strings.TrimSpace(session.ID)
	if sessionID == "" {
		return "", fmt.Errorf("create side chat session: empty session id")
	}
	if err := n.settings.SetSetting(ctx, n.sessionKey(), sessionID, time.Now().UTC()); err != nil {
		return "", err
	}
	return sessionID, nil
}

func (n *SideChatNotifier) sessionKey() string {
	return "side_chat_session:" + n.cfg.InstanceID + ":" + n.cfg.WorkspaceID + ":" + n.cfg.AgentID
}

func isChatSessionGone(err error) bool {
	if errors.Is(err, multica.ErrNotFound) {
		return true
	}
	var httpErr *multica.HTTPError
	if errors.As(err, &httpErr) {
		if httpErr.StatusCode == 400 || httpErr.StatusCode == 404 {
			lower := strings.ToLower(httpErr.Message)
			if strings.Contains(lower, "archived") || strings.Contains(lower, "not found") {
				return true
			}
		}
	}
	return false
}
