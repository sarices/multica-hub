package api

import (
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"
)

var (
	issueCSVHeader = []string{"任务", "工作区", "实例", "负责人", "状态", "更新时间"}
	runCSVHeader   = []string{"运行 ID", "Autopilot 名称", "触发方式", "状态", "开始时间", "耗时", "失败原因"}
	utf8BOM        = []byte{0xEF, 0xBB, 0xBF}
)

const (
	issueCSVTimeLayout = "2006-01-02 15:04"
	runCSVTimeLayout   = "2006-01-02 15:04:05"
)

func (h *Handler) handleExportIssues(w http.ResponseWriter, r *http.Request) {
	query, err := parseListQuery(r, defaultIssueLimit)
	if err != nil {
		h.queryError(w, err)
		return
	}
	loc, err := parseExportLocation(r)
	if err != nil {
		h.queryError(w, err)
		return
	}
	ds, err := h.loadDataset(r.Context())
	if err != nil {
		h.internalError(w, err)
		return
	}

	filtered, _ := filterIssues(ds.issues, query)
	filename := exportFilename("tasks", h.now(), loc)
	h.writeCSVDownload(w, r, filename, func(out io.Writer) error {
		return writeIssueCSV(out, filtered, loc)
	})
}

func (h *Handler) handleExportAutopilotRuns(w http.ResponseWriter, r *http.Request) {
	query, err := parseListQuery(r, defaultRunLimit)
	if err != nil {
		h.queryError(w, err)
		return
	}
	loc, err := parseExportLocation(r)
	if err != nil {
		h.queryError(w, err)
		return
	}
	ds, err := h.loadDataset(r.Context())
	if err != nil {
		h.internalError(w, err)
		return
	}

	filtered := filterRuns(ds.runs, query)
	filename := exportFilename("autopilot-runs", h.now(), loc)
	h.writeCSVDownload(w, r, filename, func(out io.Writer) error {
		return writeRunCSV(out, filtered, loc)
	})
}

func parseExportLocation(r *http.Request) (*time.Location, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("tz"))
	if raw == "" {
		return time.Local, nil
	}
	loc, err := time.LoadLocation(raw)
	if err != nil {
		return nil, newQueryError("tz", "tz must be a valid IANA timezone")
	}
	return loc, nil
}

func exportFilename(prefix string, now time.Time, loc *time.Location) string {
	return fmt.Sprintf("%s-%s.csv", prefix, now.In(loc).Format("2006-01-02"))
}

func (h *Handler) writeCSVDownload(w http.ResponseWriter, r *http.Request, filename string, writeRows func(io.Writer) error) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	if _, err := w.Write(utf8BOM); err != nil {
		h.logger.Printf("export CSV %s failed: %v", filename, err)
		return
	}
	if err := writeRows(w); err != nil {
		h.logger.Printf("export CSV %s failed: %v", filename, err)
	}
}

func writeIssueCSV(out io.Writer, issues []Issue, loc *time.Location) error {
	writer := csv.NewWriter(out)
	writer.UseCRLF = true
	if err := writer.Write(issueCSVHeader); err != nil {
		return err
	}
	for _, issue := range issues {
		if err := writer.Write(issueCSVRow(issue, loc)); err != nil {
			return err
		}
	}
	writer.Flush()
	return writer.Error()
}

func writeRunCSV(out io.Writer, runs []AutopilotRun, loc *time.Location) error {
	writer := csv.NewWriter(out)
	writer.UseCRLF = true
	if err := writer.Write(runCSVHeader); err != nil {
		return err
	}
	for _, run := range runs {
		if err := writer.Write(runCSVRow(run, loc)); err != nil {
			return err
		}
	}
	writer.Flush()
	return writer.Error()
}

func issueCSVRow(issue Issue, loc *time.Location) []string {
	title := strings.TrimSpace(issue.Title)
	if title == "" {
		title = "未命名任务"
	}
	identifier := strings.TrimSpace(issue.Identifier)
	if identifier == "" {
		identifier = strings.TrimSpace(issue.ID)
	}
	task := title
	if identifier != "" {
		task = fmt.Sprintf("%s (%s)", title, identifier)
	}

	workspace := strings.TrimSpace(issue.WorkspaceName)
	if workspace == "" {
		workspace = strings.TrimSpace(issue.WorkspaceID)
	}
	if workspace == "" {
		workspace = "—"
	}

	instance := strings.TrimSpace(issue.InstanceName)
	if instance == "" {
		instance = "—"
	}

	assignee := strings.TrimSpace(issue.AssigneeName)
	if assignee == "" {
		if strings.TrimSpace(issue.AssigneeID) != "" {
			assignee = "未知负责人"
		} else {
			assignee = "未指派"
		}
	}

	updatedAt := issue.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = issue.LastActivityAt
	}

	return []string{
		task,
		workspace,
		instance,
		assignee,
		issueCSVStatus(issue),
		formatCSVTime(updatedAt, loc, issueCSVTimeLayout),
	}
}

func issueCSVStatus(issue Issue) string {
	switch normalizedStatus(issue.Status) {
	case "todo":
		return "待办"
	case "in_progress":
		return "进行中"
	case "in_review":
		return "待评审"
	case "blocked":
		return "阻塞"
	case "done":
		return "已完成"
	case "cancelled":
		return "已取消"
	}
	if name := strings.TrimSpace(issue.StatusName); name != "" {
		return name
	}
	if status := strings.TrimSpace(issue.Status); status != "" {
		return status
	}
	return "未知状态"
}

func runCSVRow(run AutopilotRun, loc *time.Location) []string {
	runID := strings.TrimSpace(run.ID)
	if runID == "" {
		runID = "—"
	}
	autopilotName := strings.TrimSpace(run.AutopilotName)
	if autopilotName == "" {
		autopilotName = strings.TrimSpace(run.AutopilotID)
	}
	if autopilotName == "" {
		autopilotName = "—"
	}
	startedAt := run.TriggeredAt
	if startedAt.IsZero() {
		startedAt = run.CreatedAt
	}

	return []string{
		runID,
		autopilotName,
		triggerSourceCSVLabel(run.Source),
		runCSVStatusLabel(run.Status),
		formatCSVTime(startedAt, loc, runCSVTimeLayout),
		runCSVDuration(run),
		runCSVFailureReason(run),
	}
}

func triggerSourceCSVLabel(source string) string {
	raw := strings.TrimSpace(source)
	switch normalizedStatus(raw) {
	case "":
		return "—"
	case "schedule":
		return "定时调度"
	case "manual":
		return "手动"
	case "webhook":
		return "Webhook"
	case "api":
		return "API"
	default:
		return raw
	}
}

func runCSVStatusLabel(status string) string {
	raw := strings.TrimSpace(status)
	switch normalizedStatus(raw) {
	case "completed":
		return "成功"
	case "issue_created":
		return "已创建任务"
	case "running":
		return "运行中"
	case "failed":
		return "失败"
	case "skipped":
		return "已跳过"
	case "pending":
		return "等待中"
	case "":
		return "未知状态"
	default:
		return raw
	}
}

func runCSVDuration(run AutopilotRun) string {
	if run.DurationMS > 0 {
		return formatCSVDuration(run.DurationMS)
	}
	status := normalizedStatus(run.Status)
	if status == "running" || status == "pending" {
		return "进行中"
	}
	return "—"
}

func formatCSVDuration(ms int64) string {
	if ms < 1000 {
		return fmt.Sprintf("%dms", ms)
	}
	totalSeconds := int64(math.Round(float64(ms) / 1000))
	if totalSeconds < 60 {
		return fmt.Sprintf("%ds", totalSeconds)
	}
	minutes := totalSeconds / 60
	seconds := totalSeconds % 60
	if minutes < 60 {
		if seconds == 0 {
			return fmt.Sprintf("%dm", minutes)
		}
		return fmt.Sprintf("%dm %ds", minutes, seconds)
	}
	hours := minutes / 60
	remainingMinutes := minutes % 60
	if remainingMinutes == 0 {
		return fmt.Sprintf("%dh", hours)
	}
	return fmt.Sprintf("%dh %dm", hours, remainingMinutes)
}

func runCSVFailureReason(run AutopilotRun) string {
	reason := strings.TrimSpace(run.FailureReason)
	code := strings.TrimSpace(run.ReasonCode)
	switch {
	case reason != "" && code != "" && reason != code:
		return fmt.Sprintf("%s (%s)", reason, code)
	case reason != "":
		return reason
	case code != "":
		return code
	}
	if run.Failed || normalizedStatus(run.Status) == "failed" {
		return "接口未返回失败原因"
	}
	return "—"
}

func formatCSVTime(value time.Time, loc *time.Location, layout string) string {
	if value.IsZero() || value.Year() <= 1 {
		return "—"
	}
	return value.In(loc).Format(layout)
}

func normalizedStatus(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}
