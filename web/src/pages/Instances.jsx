import React, { useState } from "react";
import { apiSend, formatTime } from "../api.js";

const EMPTY_FORM = {
  name: "",
  api_url: "",
  owner_pat: "",
  db_host: "",
  db_port: 5432,
  db_name: "multica",
  db_user: "",
  db_password: "",
  db_sslmode: "disable",
};

export default function Instances({ instances, overview, onChanged }) {
  const [form, setForm] = useState(EMPTY_FORM);
  const [showForm, setShowForm] = useState(false);
  const [saving, setSaving] = useState(false);
  const [message, setMessage] = useState("");
  const statusById = new Map((overview?.instances || []).map((s) => [s.id || s.instance_id, s]));

  const update = (key, value) => setForm((prev) => ({ ...prev, [key]: value }));

  const submit = async (event) => {
    event.preventDefault();
    setSaving(true);
    setMessage("");
    try {
      await apiSend("/api/instances", "POST", { ...form, db_port: Number(form.db_port) || 5432 });
      setForm(EMPTY_FORM);
      setShowForm(false);
      setMessage("实例已登记，正在拉取数据。");
      await onChanged();
    } catch (err) {
      setMessage(err.message || "保存失败");
    } finally {
      setSaving(false);
    }
  };

  const remove = async (id) => {
    if (!window.confirm("确认删除该实例登记？")) return;
    try {
      await apiSend(`/api/instances/${id}`, "DELETE");
      await onChanged();
    } catch (err) {
      setMessage(err.message || "删除失败");
    }
  };

  return (
    <div className="stack">
      <div className="card">
        <div className="card-head">
          <h2>实例注册表</h2>
          <button className="btn btn-primary" onClick={() => setShowForm((v) => !v)}>
            {showForm ? "收起表单" : "登记实例"}
          </button>
        </div>
        {message && <div className="notice">{message}</div>}
        {showForm && (
          <form className="form-grid" onSubmit={submit}>
            <label>
              名称
              <input value={form.name} onChange={(e) => update("name", e.target.value)} required placeholder="atelier-demo" />
            </label>
            <label>
              API 地址
              <input value={form.api_url} onChange={(e) => update("api_url", e.target.value)} required placeholder="http://100.79.24.69:8080" />
            </label>
            <label>
              Owner PAT
              <input value={form.owner_pat} onChange={(e) => update("owner_pat", e.target.value)} required type="password" placeholder="mca_pat_..." />
            </label>
            <label>
              数据库主机
              <input value={form.db_host} onChange={(e) => update("db_host", e.target.value)} required placeholder="multica-postgres-1" />
            </label>
            <label>
              数据库端口
              <input value={form.db_port} onChange={(e) => update("db_port", e.target.value)} type="number" />
            </label>
            <label>
              数据库名
              <input value={form.db_name} onChange={(e) => update("db_name", e.target.value)} required />
            </label>
            <label>
              数据库用户
              <input value={form.db_user} onChange={(e) => update("db_user", e.target.value)} required />
            </label>
            <label>
              数据库密码
              <input value={form.db_password} onChange={(e) => update("db_password", e.target.value)} type="password" />
            </label>
            <label>
              SSL 模式
              <select value={form.db_sslmode} onChange={(e) => update("db_sslmode", e.target.value)}>
                {["disable", "allow", "prefer", "require", "verify-ca", "verify-full"].map((mode) => (
                  <option key={mode} value={mode}>{mode}</option>
                ))}
              </select>
            </label>
            <div className="form-actions">
              <button className="btn btn-primary" type="submit" disabled={saving}>
                {saving ? "保存中…" : "保存"}
              </button>
            </div>
          </form>
        )}
        {instances.length === 0 ? (
          <div className="empty small">尚未登记实例。</div>
        ) : (
          <table className="table">
            <thead>
              <tr>
                <th>名称</th>
                <th>API 地址</th>
                <th>数据库</th>
                <th>版本</th>
                <th>状态</th>
                <th>密钥</th>
                <th>登记时间</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {instances.map((inst) => {
                const live = statusById.get(inst.id);
                return (
                  <tr key={inst.id}>
                    <td className="strong">{inst.name}</td>
                    <td className="mono">{inst.api_url}</td>
                    <td className="mono">
                      {inst.db_user}@{inst.db_host}:{inst.db_port}/{inst.db_name}
                    </td>
                    <td>{live?.version || inst.version || "—"}</td>
                    <td>
                      <span className={`pill ${live?.status === "ok" ? "ok" : live?.status === "error" || live?.status === "unsupported" ? "bad" : live ? "warn" : ""}`}>
                        {live?.status === "ok" ? "正常" : live?.status === "degraded" ? "降级" : live?.status === "error" ? "异常" : live?.status === "unsupported" ? "不支持" : live?.status === "pending" ? "待刷新" : "未知"}
                      </span>
                    </td>
                    <td className="muted">
                      PAT {inst.has_owner_pat ? "✓" : "—"} · DB {inst.has_db_password ? "✓" : "—"}
                    </td>
                    <td className="muted">{formatTime(inst.created_at)}</td>
                    <td>
                      <button className="btn btn-danger small" onClick={() => remove(inst.id)}>
                        删除
                      </button>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        )}
      </div>
    </div>
  );
}
