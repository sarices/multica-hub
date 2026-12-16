import React, { useMemo, useState } from "react";
import { formatTime } from "../api.js";
import { StatusPill } from "./Overview.jsx";

export default function Issues({ issues }) {
  const [filter, setFilter] = useState("all");
  const categoryOf = (issue) => issue.status_category || issue.status || "";
  const filtered = useMemo(() => {
    if (filter === "all") return issues;
    return issues.filter((issue) => categoryOf(issue) === filter || (filter === "stale" && issue.stale));
  }, [issues, filter]);

  const counts = {
    all: issues.length,
    in_progress: issues.filter((i) => categoryOf(i) === "in_progress").length,
    blocked: issues.filter((i) => categoryOf(i) === "blocked").length,
    stale: issues.filter((i) => i.stale).length,
  };

  return (
    <div className="card">
      <div className="card-head">
        <h2>全部任务</h2>
        <div className="tabs">
          {[
            ["all", "全部"],
            ["in_progress", "进行中"],
            ["blocked", "阻塞"],
            ["stale", "超 24h"],
          ].map(([key, label]) => (
            <button key={key} className={`tab ${filter === key ? "active" : ""}`} onClick={() => setFilter(key)}>
              {label} {counts[key]}
            </button>
          ))}
        </div>
      </div>
      {filtered.length === 0 ? (
        <div className="empty small">没有符合条件的任务。</div>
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
            {filtered.map((issue) => (
              <tr key={issue.instance_id + issue.id}>
                <td className="mono">{issue.identifier || issue.id.slice(0, 8)}</td>
                <td>{issue.title}</td>
                <td>{issue.instance_name}</td>
                <td>
                  <StatusPill status={categoryOf(issue)} stale={issue.stale} />
                </td>
                <td>{issue.priority || "—"}</td>
                <td className="muted">{formatTime(issue.updated_at)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  );
}
