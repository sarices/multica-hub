import React from "react";
import { formatTime } from "../api.js";

export default function Runtimes({ runtimes }) {
  const online = runtimes.filter((rt) => rt.online).length;
  return (
    <div className="stack">
      <div className="kpi-grid three">
        <div className="card kpi">
          <div className="kpi-label">运行时总数</div>
          <div className="kpi-value">{runtimes.length}</div>
        </div>
        <div className="card kpi">
          <div className="kpi-label">在线</div>
          <div className="kpi-value ok">{online}</div>
        </div>
        <div className="card kpi">
          <div className="kpi-label">离线 / 异常</div>
          <div className="kpi-value danger">{runtimes.length - online}</div>
        </div>
      </div>
      <div className="card">
        <div className="card-head">
          <h2>运行时列表</h2>
          <span className="badge">{runtimes.length} 个</span>
        </div>
        {runtimes.length === 0 ? (
          <div className="empty small">暂无运行时数据。</div>
        ) : (
          <table className="table">
            <thead>
              <tr>
                <th>名称</th>
                <th>实例</th>
                <th>状态</th>
                <th>Provider</th>
                <th>模式</th>
                <th>最后心跳</th>
              </tr>
            </thead>
            <tbody>
              {runtimes.map((rt) => (
                <tr key={rt.instance_id + rt.id}>
                  <td className="strong">{rt.name}</td>
                  <td>{rt.instance_name}</td>
                  <td>
                    <span className={`pill ${rt.online ? "ok" : "bad"}`}>{rt.status || "unknown"}</span>
                  </td>
                  <td>{rt.provider || "—"}</td>
                  <td>{rt.runtime_mode || "—"}</td>
                  <td className="muted">{formatTime(rt.last_seen_at)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </div>
  );
}
