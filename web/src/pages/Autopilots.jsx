import React from "react";
import { formatTime } from "../api.js";

export default function Autopilots({ runs }) {
  const failed = runs.filter((run) => run.failed).length;
  return (
    <div className="stack">
      <div className="kpi-grid three">
        <div className="card kpi">
          <div className="kpi-label">运行总数</div>
          <div className="kpi-value">{runs.length}</div>
        </div>
        <div className="card kpi">
          <div className="kpi-label">失败运行</div>
          <div className="kpi-value danger">{failed}</div>
        </div>
        <div className="card kpi">
          <div className="kpi-label">成功率</div>
          <div className="kpi-value">{runs.length ? `${Math.round(((runs.length - failed) / runs.length) * 100)}%` : "—"}</div>
        </div>
      </div>
      <div className="card">
        <div className="card-head">
          <h2>Autopilot 运行记录</h2>
          <span className="badge">{runs.length} 条</span>
        </div>
        {runs.length === 0 ? (
          <div className="empty small">暂无 Autopilot 运行记录。</div>
        ) : (
          <table className="table">
            <thead>
              <tr>
                <th>Autopilot</th>
                <th>实例</th>
                <th>状态</th>
                <th>触发时间</th>
                <th>完成时间</th>
                <th>失败原因</th>
              </tr>
            </thead>
            <tbody>
              {runs.map((run) => (
                <tr key={run.instance_id + run.id}>
                  <td className="strong">{run.autopilot_name || run.autopilot_id}</td>
                  <td>{run.instance_name}</td>
                  <td>
                    <span className={`pill ${run.failed ? "bad" : run.status === "succeeded" || run.status === "completed" ? "ok" : "warn"}`}>
                      {run.status || "—"}
                    </span>
                  </td>
                  <td className="muted">{formatTime(run.triggered_at)}</td>
                  <td className="muted">{formatTime(run.completed_at)}</td>
                  <td className="muted">{run.failure_reason || "—"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </div>
  );
}
