package alert

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sarices/multica-hub/backend/internal/config"
)

func TestEmailResendSend(t *testing.T) {
	var gotAuth, gotPath string
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"email-1"}`))
	}))
	defer server.Close()

	cfg := config.EmailConfig{
		To:            []string{"ops@example.com", "owner@example.com"},
		From:          "no-reply@example.com",
		SubjectPrefix: "[Multica Hub]",
		ResendAPIKey:  "re_secret_key",
		ResendBaseURL: server.URL,
	}
	notifier := NewEmailNotifier(cfg, 5*time.Second, "https://hub.example.com")
	n := Notification{
		Kind:         EventTriggered,
		InstanceName: "demo",
		Severity:     "error",
		Title:        "Autopilot 运行失败：每日巡检",
		Detail:       "upstream timeout",
		OccurredAt:   time.Date(2026, 12, 17, 4, 0, 0, 0, time.UTC),
	}
	if err := notifier.Send(context.Background(), n); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if gotAuth != "Bearer re_secret_key" || gotPath != "/emails" {
		t.Fatalf("auth=%q path=%q", gotAuth, gotPath)
	}
	if gotBody["from"] != "no-reply@example.com" {
		t.Fatalf("from = %v", gotBody["from"])
	}
	to, _ := gotBody["to"].([]any)
	if len(to) != 2 {
		t.Fatalf("to = %v", gotBody["to"])
	}
	subject, _ := gotBody["subject"].(string)
	if subject != "[Multica Hub] [严重] Autopilot 运行失败：每日巡检 — demo" {
		t.Fatalf("subject = %q", subject)
	}
	text, _ := gotBody["text"].(string)
	if !strings.Contains(text, "标题：Autopilot 运行失败：每日巡检") || !strings.Contains(text, "详情：upstream timeout") {
		t.Fatalf("text = %q", text)
	}
}

func TestEmailResendErrorRedactsKey(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"message":"invalid from address","name":"validation_error"}`))
	}))
	defer server.Close()
	cfg := config.EmailConfig{
		To: []string{"ops@example.com"}, From: "no-reply@example.com",
		ResendAPIKey: "re_super_secret", ResendBaseURL: server.URL,
	}
	notifier := NewEmailNotifier(cfg, 5*time.Second, "")
	err := notifier.Send(context.Background(), Notification{Kind: EventTest, Title: "test"})
	if err == nil {
		t.Fatal("Send succeeded on HTTP 422")
	}
	if !strings.Contains(err.Error(), "resend HTTP 422") || !strings.Contains(err.Error(), "invalid from address") {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "re_super_secret") {
		t.Fatalf("error leaked API key: %v", err)
	}
}

func TestEmailSubjectTestPrefix(t *testing.T) {
	n := NewEmailNotifier(config.EmailConfig{
		To: []string{"ops@example.com"}, From: "no-reply@example.com",
		SubjectPrefix: "[Hub]", ResendAPIKey: "re_k",
	}, time.Second, "")
	got := n.subject(Notification{Kind: EventTest, Title: "通道测试"})
	if got != "[Hub] 测试告警：通道测试" {
		t.Fatalf("subject = %q", got)
	}
	n2 := NewEmailNotifier(config.EmailConfig{
		To: []string{"ops@example.com"}, From: "no-reply@example.com",
	}, time.Second, "")
	if got := n2.subject(Notification{Kind: EventTest, Title: "通道测试"}); got != "测试告警：通道测试" {
		t.Fatalf("subject without prefix = %q", got)
	}
}

func TestEmailSMTPPlain(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer listener.Close()
	done := make(chan string, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			done <- ""
			return
		}
		defer conn.Close()
		reader := bufio.NewReader(conn)
		write := func(line string) { _, _ = conn.Write([]byte(line + "\r\n")) }
		write("220 localhost ESMTP")
		var data strings.Builder
		inData := false
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				break
			}
			line = strings.TrimRight(line, "\r\n")
			if inData {
				if line == "." {
					inData = false
					write("250 OK queued")
					continue
				}
				data.WriteString(line + "\n")
				continue
			}
			upper := strings.ToUpper(line)
			switch {
			case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
				write("250-localhost")
				write("250 8BITMIME")
			case strings.HasPrefix(upper, "MAIL FROM"):
				write("250 OK")
			case strings.HasPrefix(upper, "RCPT TO"):
				write("250 OK")
			case upper == "DATA":
				inData = true
				write("354 End data with <CR><LF>.<CR><LF>")
			case upper == "QUIT":
				write("221 bye")
				done <- data.String()
				return
			default:
				write("250 OK")
			}
		}
		done <- data.String()
	}()

	host, portText, _ := net.SplitHostPort(listener.Addr().String())
	port, _ := strconv.Atoi(portText)
	cfg := config.EmailConfig{
		To:       []string{"ops@example.com"},
		From:     "no-reply@example.com",
		SMTPHost: host,
		SMTPPort: port,
		SMTPTLS:  "none",
	}
	notifier := NewEmailNotifier(cfg, 5*time.Second, "")
	if err := notifier.Send(context.Background(), Notification{
		Kind: EventTriggered, InstanceName: "demo", Severity: "warning",
		Title: "任务超时未更新", Detail: "已 25 小时未更新",
	}); err != nil {
		t.Fatalf("Send SMTP: %v", err)
	}
	message := <-done
	for _, want := range []string{
		"From: no-reply@example.com",
		"To: ops@example.com",
		"Subject: ",
		"Content-Type: text/plain; charset=UTF-8",
		"标题：任务超时未更新",
	} {
		if !strings.Contains(message, want) {
			t.Fatalf("message missing %q:\n%s", want, message)
		}
	}
	if strings.Contains(message, "\nFrom:") && !strings.Contains(message, "\r\nFrom:") {
		t.Fatalf("message must use CRLF line endings: %q", fmt.Sprintf("%q", message))
	}
}
