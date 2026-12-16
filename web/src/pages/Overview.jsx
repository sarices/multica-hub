import React from "react";
import { formatTime } from "../api.js";

const KPI_ITEMS = [
  { key: "instances", label: "接入实例", suffix: "" },
  { key: "online_instances", label: "在线实例", suffix: "" },
  { key: "issues", label: "任务总数", suffix: "" },
  { key: "in_progress_issues", label: "进行中", suffix: "" },
  { key: "blocked_issues", label: "阻塞", suffix: "" },
  { key: "runtimes", label: "运行时", suffix: "" },
  { key: "autopilot_runs", label: "Autopilot 运行", suffix: "" },
  { key: "anomalies", label: "当前异常", suffix: "" },
];

export default function Overview({ overview, loading }) {
  if (loading || !overview) {
    return <div className="empty">正在加载总览…</div>;
  }
  const kpi = overview.kpi || {};
  const instances = overview.instances || [];
  const anomalies = overview.anomalies || [];
  const issues = overview.recent_issues || overview.issues || [];

  return (
    <div className="stack">
      <section className="kpi-grid">
        {KPI_ITEMS.map((item) => (
          <div className="card kpi" key={item.key}>
            <div className="kpi-label">{item.label}</div>
            <div className="kpi-value">{kpi[item.key] ?? 0}</div>
          </div>
        ))}
      </section>

      <section className="grid-2">
        <div className="card">
          <div className="card-head">
            <h2>实例状态</h2>
            <span className="badge">{instances.length} 个实例</span>
          </div>
          {instances.length === 0 ? (
            <div className="empty small">尚未登记任何 Multica 实例，请到「实例」页添加。</div>
          ) : (
            <table className="table">
              <thead>
                <tr>
                  <th>实例</th>
                  <th>版本</th>
                  <th>状态</th>
                  <th>工作区</th>
                  <th>任务</th>
                  <th>运行时</th>
                </tr>
              </thead>
              <tbody>
                {instances.map((inst) => (
                  <tr key={inst.id || inst.instance_id}>
                    <td>
                      <div className="strong">{inst.name}</div>
                      <div className="muted small">{inst.api_url}</div>
                    </td>
                    <td>{inst.version || "—"}</td>
                    <td>
                      <span className={`pill ${inst.status === "ok" ? "ok" : inst.status === "unsupported" ? "bad" : inst.status === "pending" || inst.status === "degraded" ? "warn" : "bad"}`}>
                        {inst.status === "ok" ? "正常" : inst.status === "unsupported" ? "不支持" : inst.status === "pending" ? "待刷新" : inst.status === "degraded" ? "降级" : "异常"}
                      </span>
                      {(inst.error || inst.version_error) && <div className="muted small">{inst.error || inst.version_error}</div>}
                    </td>
                    <td>{inst.counts?.workspaces ?? inst.workspaces ?? 0}</td>
                    <td>{inst.counts?.issues ?? inst.issues ?? 0}</td>
                    <td>
                      {inst.counts?.runtimes_online ?? inst.online_runtimes ?? 0}/{inst.counts?.runtimes ?? inst.runtimes ?? 0}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>

        <div className="card">
          <div className="card-head">
            <h2>异常区</h2>
            <span className={`badge ${anomalies.length ? "badge-bad" : ""}`}>{anomalies.length} 项</span>
          </div>
          {anomalies.length === 0 ? (
            <div className="empty small">当前没有检测到异常。</div>
          ) : (
            <ul className="anomaly-list">
              {anomalies.map((item) => (
                <li key={item.id || item.fingerprint}>
                  <span className={`dot ${item.severity === "critical" || item.severity === "error" ? "bad" : "warn"}`} />
                  <div>
                    <div className="strong">{anomalyMessage(item)}</div>
                    <div className="muted small">
                      {item.instance_name} · {formatTime(item.detected_at)}
                    </div>
                  </div>
                </li>
              ))}
            </ul>
          )}
        </div>
      </section>

      <section className="card">
        <div className="card-head">
          <h2>最近任务</h2>
          <span className="muted small">共 {issues.length} 条</span>
        </div>
        {issues.length === 0 ? (
          <div className="empty small">暂无任务数据。</div>
        ) : (
          <table className="table">
            <thead>
              <tr>
                <th>编号</th>
                <th>标题</th>
                <th>实例</th>
                <th>状态</th>
                <th>优先级</th>
                <th>更新时间</th>
              </tr>
            </thead>
            <tbody>
              {issues.slice(0, 8).map((issue) => (
                <tr key={issue.instance_id + issue.id}>
                  <td className="mono">{issue.identifier}</td>
                  <td>{issue.title}</td>
                  <td>{issue.instance_name}</td>
                  <td>
                    <StatusPill status={issue.status_category || issue.status} stale={issue.stale} />
                  </td>
                  <td>{issue.priority || "—"}</td>
                  <td className="muted">{formatTime(issue.updated_at)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>
    </div>
  );
}

export function StatusPill({ status, stale }) {
  const label = status === "in_progress" ? "进行中" : status === "blocked" ? "阻塞" : status === "done" ? "已完成" : status || "—";
  const cls = status === "done" ? "ok" : status === "blocked" ? "bad" : status === "in_progress" ? "warn" : "";
  return (
    <span className={`pill ${cls}`}>
      {label}
      {stale ? " · 超 24h" : ""}
    </span>
  );
}

function anomalyMessage(item) {
  if (item.message) return item.message;
  if (item.detail) return `${item.title || "异常"}：${item.detail}`;
  return item.title || "未知异常";
}
