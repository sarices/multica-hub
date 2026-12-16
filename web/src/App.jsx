import React, { useCallback, useEffect, useState } from "react";
import { apiGet, apiSend, formatTime } from "./api.js";
import Overview from "./pages/Overview.jsx";
import Instances from "./pages/Instances.jsx";
import Issues from "./pages/Issues.jsx";
import Autopilots from "./pages/Autopilots.jsx";
import Runtimes from "./pages/Runtimes.jsx";

const NAV = [
  { key: "overview", label: "总览", icon: "◎" },
  { key: "instances", label: "实例", icon: "⬡" },
  { key: "issues", label: "任务", icon: "☰" },
  { key: "autopilots", label: "Autopilot", icon: "◈" },
  { key: "runtimes", label: "运行时", icon: "▤" },
];

export default function App() {
  const [page, setPage] = useState("overview");
  const [overview, setOverview] = useState(null);
  const [instances, setInstances] = useState([]);
  const [issues, setIssues] = useState([]);
  const [autopilotRuns, setAutopilotRuns] = useState([]);
  const [runtimes, setRuntimes] = useState([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [refreshing, setRefreshing] = useState(false);

  const load = useCallback(async () => {
    try {
      const [ov, inst, iss, ap, rt] = await Promise.all([
        apiGet("/api/overview"),
        apiGet("/api/instances?limit=500"),
        apiGet("/api/issues?limit=500"),
        apiGet("/api/autopilot-runs?limit=500"),
        apiGet("/api/runtimes?limit=500"),
      ]);
      setOverview(ov);
      setInstances(inst.instances || []);
      setIssues(iss.issues || []);
      setAutopilotRuns(ap.runs || []);
      setRuntimes(rt.runtimes || []);
      setError("");
    } catch (err) {
      setError(err.message || "加载失败");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    load();
    const timer = setInterval(load, 60_000);
    return () => clearInterval(timer);
  }, [load]);

  const refreshNow = async () => {
    setRefreshing(true);
    try {
      await apiSend("/api/refresh", "POST");
      await new Promise((resolve) => setTimeout(resolve, 800));
      await load();
    } catch (err) {
      setError(err.message || "刷新失败");
    } finally {
      setRefreshing(false);
    }
  };

  const renderPage = () => {
    switch (page) {
      case "instances":
        return <Instances instances={instances} overview={overview} onChanged={load} />;
      case "issues":
        return <Issues issues={issues} />;
      case "autopilots":
        return <Autopilots runs={autopilotRuns} />;
      case "runtimes":
        return <Runtimes runtimes={runtimes} />;
      default:
        return <Overview overview={overview} loading={loading} />;
    }
  };

  return (
    <div className="layout">
      <aside className="sidebar">
        <div className="brand">
          <span className="brand-mark">M</span>
          <div>
            <div className="brand-name">Multica Hub</div>
            <div className="brand-sub">多实例管理后台</div>
          </div>
        </div>
        <nav className="nav">
          {NAV.map((item) => (
            <button
              key={item.key}
              className={`nav-item ${page === item.key ? "active" : ""}`}
              onClick={() => setPage(item.key)}
            >
              <span className="nav-icon">{item.icon}</span>
              {item.label}
            </button>
          ))}
        </nav>
        <div className="sidebar-foot">
          <div className="foot-dot" />
          只读模式 · M1
        </div>
      </aside>
      <main className="main">
        <header className="topbar">
          <div>
            <h1>{NAV.find((n) => n.key === page)?.label}</h1>
            <p className="muted">
              数据刷新于 {formatTime(overview?.refreshed_at)} · 每 60 秒自动轮询
            </p>
          </div>
          <button className="btn btn-primary" onClick={refreshNow} disabled={refreshing}>
            {refreshing ? "刷新中…" : "立即刷新"}
          </button>
        </header>
        {error && <div className="alert-error">{error}</div>}
        <div className="content">{renderPage()}</div>
      </main>
    </div>
  );
}
