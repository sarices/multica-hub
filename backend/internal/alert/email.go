package alert

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"github.com/sarices/multica-hub/backend/internal/config"
)

const maxEmailErrorRunes = 256

// EmailNotifier sends alert emails through Resend's HTTP API or SMTP.
type EmailNotifier struct {
	cfg           config.EmailConfig
	timeout       time.Duration
	publicURL     string
	httpClient    *http.Client
	resendBaseURL string
}

// NewEmailNotifier creates an email notifier from configuration.
func NewEmailNotifier(cfg config.EmailConfig, timeout time.Duration, publicURL string) *EmailNotifier {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	baseURL := strings.TrimRight(cfg.ResendBaseURL, "/")
	if baseURL == "" {
		baseURL = "https://api.resend.com"
	}
	return &EmailNotifier{
		cfg:           cfg,
		timeout:       timeout,
		publicURL:     publicURL,
		httpClient:    &http.Client{Timeout: timeout},
		resendBaseURL: baseURL,
	}
}

// Name returns the channel name.
func (n *EmailNotifier) Name() string { return ChannelEmail }

// Configured reports whether recipients and a provider are configured.
func (n *EmailNotifier) Configured() bool { return n.cfg.Enabled() }

// Send delivers one alert email.
func (n *EmailNotifier) Send(ctx context.Context, notif Notification) error {
	if !n.cfg.Enabled() {
		return fmt.Errorf("email channel is not configured")
	}
	subject := n.subject(notif)
	body := FormatText(notif, n.publicURL)
	switch n.cfg.Provider() {
	case "resend":
		return n.sendResend(ctx, subject, body)
	case "smtp":
		return n.sendSMTP(ctx, subject, body)
	default:
		return fmt.Errorf("email provider is not configured")
	}
}

func (n *EmailNotifier) subject(notif Notification) string {
	prefix := strings.TrimSpace(n.cfg.SubjectPrefix)
	title := sanitizeHeaderValue(notif.Title)
	if title == "" {
		title = "告警通知"
	}
	var subject string
	if notif.Kind == EventTest {
		subject = title
		if prefix != "" {
			subject = prefix + " 测试告警：" + title
		} else {
			subject = "测试告警：" + title
		}
	} else {
		label := severityLabel(notif.Severity)
		if label == "" {
			label = "告警"
		}
		subject = fmt.Sprintf("[%s] %s", label, title)
		if name := sanitizeHeaderValue(notif.InstanceName); name != "" {
			subject += " — " + name
		}
		if prefix != "" {
			subject = prefix + " " + subject
		}
	}
	return subject
}

type resendSendRequest struct {
	From    string   `json:"from"`
	To      []string `json:"to"`
	Subject string   `json:"subject"`
	Text    string   `json:"text"`
}

func (n *EmailNotifier) sendResend(ctx context.Context, subject, body string) error {
	payload, err := json.Marshal(resendSendRequest{
		From:    n.cfg.From,
		To:      n.cfg.To,
		Subject: subject,
		Text:    body,
	})
	if err != nil {
		return fmt.Errorf("encode resend payload: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, n.resendBaseURL+"/emails", bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("build resend request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+n.cfg.ResendAPIKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := n.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("resend request failed: %w", err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	summary := strings.TrimSpace(string(respBody))
	var parsed struct {
		Message string `json:"message"`
		Name    string `json:"name"`
	}
	if json.Unmarshal(respBody, &parsed) == nil && parsed.Message != "" {
		summary = parsed.Message
	}
	return fmt.Errorf("resend HTTP %d: %s", resp.StatusCode, truncateRunes(summary, maxEmailErrorRunes))
}

func (n *EmailNotifier) sendSMTP(ctx context.Context, subject, body string) error {
	addr := net.JoinHostPort(n.cfg.SMTPHost, strconv.Itoa(n.cfg.SMTPPort))
	message := buildSMTPMessage(n.cfg.From, n.cfg.To, subject, body)
	envelopeFrom := n.cfg.From
	if parsed, err := mail.ParseAddress(n.cfg.From); err == nil {
		envelopeFrom = parsed.Address
	}

	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(n.timeout)
	}
	dialer := &net.Dialer{Timeout: time.Until(deadline)}

	var conn net.Conn
	var err error
	if n.cfg.SMTPTLS == "tls" {
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{
			ServerName: n.cfg.SMTPHost,
			MinVersion: tls.VersionTLS12,
		})
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("smtp dial %s: %w", addr, err)
	}
	_ = conn.SetDeadline(deadline)

	client, err := smtp.NewClient(conn, n.cfg.SMTPHost)
	if err != nil {
		conn.Close()
		return fmt.Errorf("smtp handshake: %w", err)
	}
	defer client.Close()
	if err := client.Hello("multica-hub"); err != nil {
		return fmt.Errorf("smtp helo: %w", err)
	}
	if n.cfg.SMTPTLS == "starttls" {
		if err := client.StartTLS(&tls.Config{
			ServerName: n.cfg.SMTPHost,
			MinVersion: tls.VersionTLS12,
		}); err != nil {
			return fmt.Errorf("smtp starttls: %w", err)
		}
		if err := client.Hello("multica-hub"); err != nil {
			return fmt.Errorf("smtp helo after starttls: %w", err)
		}
	}
	if n.cfg.SMTPUsername != "" {
		auth := smtp.PlainAuth("", n.cfg.SMTPUsername, n.cfg.SMTPPassword, n.cfg.SMTPHost)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("smtp auth: %w", err)
		}
	}
	if err := client.Mail(envelopeFrom); err != nil {
		return fmt.Errorf("smtp mail from: %w", err)
	}
	for _, recipient := range n.cfg.To {
		if err := client.Rcpt(recipient); err != nil {
			return fmt.Errorf("smtp rcpt to: %w", err)
		}
	}
	writer, err := client.Data()
	if err != nil {
		return fmt.Errorf("smtp data: %w", err)
	}
	if _, err := writer.Write([]byte(message)); err != nil {
		_ = writer.Close()
		return fmt.Errorf("smtp write message: %w", err)
	}
	if err := writer.Close(); err != nil {
		return fmt.Errorf("smtp finish message: %w", err)
	}
	if err := client.Quit(); err != nil {
		return fmt.Errorf("smtp quit: %w", err)
	}
	return nil
}

func buildSMTPMessage(from string, to []string, subject, body string) string {
	var b strings.Builder
	b.WriteString("From: " + sanitizeHeaderValue(from) + "\r\n")
	b.WriteString("To: " + sanitizeHeaderValue(strings.Join(to, ", ")) + "\r\n")
	b.WriteString("Subject: " + mime.QEncoding.Encode("UTF-8", sanitizeHeaderValue(subject)) + "\r\n")
	b.WriteString("Date: " + time.Now().UTC().Format(time.RFC1123Z) + "\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	b.WriteString("Content-Transfer-Encoding: 8bit\r\n\r\n")
	normalized := strings.ReplaceAll(body, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\n", "\r\n")
	b.WriteString(normalized)
	if !strings.HasSuffix(normalized, "\r\n") {
		b.WriteString("\r\n")
	}
	return b.String()
}

func sanitizeHeaderValue(value string) string {
	value = strings.ReplaceAll(value, "\r", " ")
	value = strings.ReplaceAll(value, "\n", " ")
	return strings.TrimSpace(value)
}

func truncateRunes(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max]) + "…"
}
