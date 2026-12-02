import React, { useEffect, useMemo, useState } from "react";

const API_BASE = import.meta.env.VITE_API_BASE || "";

const L0_L5_POLICY = [
  { tier: "L0_APPROVE", threshold: "< 0.0368", action: "Approve", badge: "badge-approve" },
  { tier: "L1_MONITOR", threshold: "0.0368 – 0.0549", action: "Approve + Watchlist", badge: "badge-monitor" },
  { tier: "L2_PUSH", threshold: "0.0549 – 0.0957", action: "Mobile Push", badge: "badge-monitor" },
  { tier: "L3_SMS_OTP", threshold: "0.0957 – 0.1176", action: "SMS OTP", badge: "badge-audit" },
  { tier: "L4_AUDIT_CALL", threshold: "0.1176 – 0.4352", action: "Hold + Audit + Call", badge: "badge-audit" },
  { tier: "L5_DECLINE_BLOCK", threshold: ">= 0.4352", action: "Decline + Block", badge: "badge-decline" },
];

const SAMPLE_EVENTS = [
  {
    transaction_id: "TX-20261202-88412",
    card_token: "tok_94f1****8a2c",
    amount_try: 18450.0,
    channel: "CP",
    merchant_country: "DE",
    ip_country: "DE",
    gate: "LAYER_1_SHORT_CIRCUIT",
    tier: "L5_DECLINE_BLOCK",
    decision: "DECLINE",
    ml_score: null,
    triggered_rules: ["R101_IMPOSSIBLE_TRAVEL", "R104_SKIMMING_MAGSTRIPE_FOREIGN"],
    analyst_label: "PENDING",
    created_at: "15:46:12",
  },
  {
    transaction_id: "TX-20261202-88409",
    card_token: "tok_31b8****4e10",
    amount_try: 7920.0,
    channel: "CNP",
    merchant_country: "TR",
    ip_country: "NL",
    gate: "ML_ONNX",
    tier: "L4_AUDIT_CALL",
    decision: "STEP_UP",
    ml_score: 0.3412,
    triggered_rules: ["R107_CNP_GEO_MISMATCH", "R110_RISKY_INSTALLMENT_CNP"],
    analyst_label: "PENDING",
    created_at: "15:44:51",
  },
  {
    transaction_id: "TX-20261202-88397",
    card_token: "tok_77c2****19d4",
    amount_try: 0.0,
    channel: "CNP",
    merchant_country: "TR",
    ip_country: "TR",
    gate: "LAYER_0_SHORT_CIRCUIT",
    tier: "L5_DECLINE_BLOCK",
    decision: "DECLINE",
    ml_score: null,
    triggered_rules: ["R001_INVALID_AMOUNT"],
    analyst_label: "CONFIRMED_FRAUD",
    created_at: "15:41:08",
  },
  {
    transaction_id: "TX-20261202-88381",
    card_token: "tok_52a9****6b03",
    amount_try: 4250.0,
    channel: "CNP",
    merchant_country: "TR",
    ip_country: "TR",
    gate: "ML_ONNX",
    tier: "L5_DECLINE_BLOCK",
    decision: "DECLINE",
    ml_score: 0.6845,
    triggered_rules: ["R108_HIGH_RISK_MCC", "R112_BEHAVIORAL_SPEND_SPIKE"],
    analyst_label: "PENDING",
    created_at: "15:38:27",
  },
  {
    transaction_id: "TX-20261202-88365",
    card_token: "tok_19e0****7c51",
    amount_try: 6400.0,
    channel: "CNP",
    merchant_country: "TR",
    ip_country: "GB",
    gate: "ML_ONNX",
    tier: "L4_AUDIT_CALL",
    decision: "STEP_UP",
    ml_score: 0.2194,
    triggered_rules: ["R106_CNP_NO_3DS_HIGH_AMOUNT"],
    analyst_label: "FALSE_POSITIVE",
    created_at: "15:32:19",
  },
];

function tierBadgeClass(tier) {
  if (tier === "L5_DECLINE_BLOCK") return "badge badge-decline";
  if (tier === "L4_AUDIT_CALL" || tier === "L3_SMS_OTP") return "badge badge-audit";
  if (tier === "L0_APPROVE") return "badge badge-approve";
  return "badge badge-monitor";
}

function formatTRY(amount) {
  return new Intl.NumberFormat("tr-TR", {
    style: "currency",
    currency: "TRY",
    minimumFractionDigits: 2,
  }).format(amount);
}

export default function App() {
  const [activeNav, setActiveNav] = useState("audit");
  const [filterTab, setFilterTab] = useState("ALL");
  const [query, setQuery] = useState("");
  const [events, setEvents] = useState(SAMPLE_EVENTS);
  const [selectedId, setSelectedId] = useState(SAMPLE_EVENTS[0].transaction_id);
  const [liveConnected, setLiveConnected] = useState(false);

  const fetchAuditSnapshot = async () => {
    try {
      const res = await fetch(`${API_BASE}/api/v1/audit/declines?limit=50`);
      if (!res.ok) throw new Error("audit unavailable");
      const data = await res.json();
      if (Array.isArray(data.items) && data.items.length > 0) {
        setEvents(data.items);
        setSelectedId((prev) => prev || data.items[0].transaction_id);
      }
      setLiveConnected(true);
    } catch {
      setLiveConnected(false);
    }
  };

  useEffect(() => {
    const es = new EventSource(`${API_BASE}/api/v1/audit/stream`);

    es.onopen = () => {
      setLiveConnected(true);
    };

    es.addEventListener("snapshot", (msg) => {
      try {
        const data = JSON.parse(msg.data);
        if (Array.isArray(data.items) && data.items.length > 0) {
          setEvents(data.items);
          setSelectedId((prev) => prev || data.items[0].transaction_id);
        }
        setLiveConnected(true);
      } catch {
        // Ignore malformed snapshot frame
      }
    });

    es.addEventListener("audit_event", (msg) => {
      try {
        const incoming = JSON.parse(msg.data);
        setEvents((prev) => {
          const filtered = prev.filter((e) => e.transaction_id !== incoming.transaction_id);
          return [incoming, ...filtered].slice(0, 200);
        });
        setLiveConnected(true);
      } catch {
        // Ignore malformed event frame
      }
    });

    es.onerror = () => {
      setLiveConnected(false);
    };

    return () => {
      es.close();
    };
  }, []);

  const filteredEvents = useMemo(() => {
    return events.filter((ev) => {
      if (filterTab === "DECLINE" && ev.decision !== "DECLINE") return false;
      if (filterTab === "AUDIT" && ev.tier !== "L4_AUDIT_CALL") return false;
      if (filterTab === "SHORT_CIRCUIT" && !ev.gate.includes("SHORT_CIRCUIT")) return false;
      if (query.trim() !== "") {
        const q = query.trim().toLowerCase();
        const hit =
          ev.transaction_id.toLowerCase().includes(q) ||
          ev.card_token.toLowerCase().includes(q) ||
          ev.triggered_rules.some((r) => r.toLowerCase().includes(q));
        if (!hit) return false;
      }
      return true;
    });
  }, [events, filterTab, query]);

  const selectedEvent = useMemo(
    () => filteredEvents.find((e) => e.transaction_id === selectedId) || filteredEvents[0] || null,
    [filteredEvents, selectedId]
  );

  const kpis = useMemo(() => {
    const declines = events.filter((e) => e.decision === "DECLINE").length;
    const auditQueue = events.filter((e) => e.tier === "L4_AUDIT_CALL" && e.analyst_label === "PENDING").length;
    const shortCircuits = events.filter((e) => e.gate.includes("SHORT_CIRCUIT")).length;
    const scRate = events.length > 0 ? Math.round((shortCircuits / events.length) * 100) : 0;
    return { declines, auditQueue, shortCircuits, scRate };
  }, [events]);

  const submitLabel = async (txId, label) => {
    setEvents((prev) =>
      prev.map((ev) => (ev.transaction_id === txId ? { ...ev, analyst_label: label } : ev))
    );
    try {
      await fetch(`${API_BASE}/api/v1/labels/`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ transaction_id: txId, label }),
      });
    } catch {
      // Keeps optimistic local state when backend is offline.
    }
  };

  return (
    <div className="app-shell">
      <aside className="sidebar">
        <div className="brand">
          <div className="brand-mark">FG</div>
          <div>
            <div className="brand-title">FraudGuard</div>
            <div className="brand-sub">Card Risk Operations</div>
          </div>
        </div>

        <nav className="nav-section">
          <div className="nav-label">Monitoring</div>
          <button
            className={`nav-item ${activeNav === "audit" ? "active" : ""}`}
            onClick={() => setActiveNav("audit")}
          >
            <span>Audit &amp; Declines</span>
            <span className="nav-count">{events.length}</span>
          </button>
          <button
            className={`nav-item ${activeNav === "policy" ? "active" : ""}`}
            onClick={() => setActiveNav("policy")}
          >
            <span>L0–L5 Policy</span>
            <span className="nav-count">6</span>
          </button>
        </nav>

        <div className="sidebar-footer">
          <div>
            <span className={`status-dot ${liveConnected ? "online" : "offline"}`} />
            {liveConnected ? "SSE Live Stream Active" : "Preview Dataset (SSE Offline)"}
          </div>
          <div className="mono">XGBoost + Calibrator ONNX</div>
        </div>
      </aside>

      <div className="main-area">
        <header className="topbar">
          <div>
            <h1 className="topbar-title">
              {activeNav === "audit" ? "Audit & Decline Monitor" : "L0–L5 Risk Tier Policy"}
            </h1>
            <div className="topbar-subtitle">
              Pre-ML rule short-circuiting, ONNX hybrid scoring &amp; analyst feedback queue
            </div>
          </div>

          <div className="topbar-actions">
            <input
              type="text"
              className="search-input"
              placeholder="Search TX ID, card token, rule..."
              value={query}
              onChange={(e) => setQuery(e.target.value)}
            />
            <button className="btn btn-primary" onClick={fetchAuditSnapshot}>
              Sync Now
            </button>
          </div>
        </header>

        <main className="content">
          {activeNav === "audit" ? (
            <>
              <section className="kpi-grid">
                <div className="kpi-card">
                  <div className="kpi-label">Declined (L5)</div>
                  <div className="kpi-value">{kpis.declines}</div>
                  <div className="kpi-meta">Hard blocks &amp; score &ge; 0.4352</div>
                </div>
                <div className="kpi-card">
                  <div className="kpi-label">Pending Audit (L4)</div>
                  <div className="kpi-value">{kpis.auditQueue}</div>
                  <div className="kpi-meta">Requires analyst verification</div>
                </div>
                <div className="kpi-card">
                  <div className="kpi-label">Pre-ML Short-Circuit</div>
                  <div className="kpi-value">{kpis.scRate}%</div>
                  <div className="kpi-meta">{kpis.shortCircuits} stopped before ONNX</div>
                </div>
                <div className="kpi-card">
                  <div className="kpi-label">Active Rules</div>
                  <div className="kpi-value">16</div>
                  <div className="kpi-meta">2 Layer 0 &middot; 14 Layer 1</div>
                </div>
              </section>

              <section className="workspace-split">
                <div className="panel">
                  <div className="panel-header">
                    <h2 className="panel-title">Flagged Transactions</h2>
                    <div className="filter-tabs">
                      {[
                        { id: "ALL", label: "All" },
                        { id: "DECLINE", label: "Declines" },
                        { id: "AUDIT", label: "L4 Audit" },
                        { id: "SHORT_CIRCUIT", label: "Short-Circuit" },
                      ].map((t) => (
                        <button
                          key={t.id}
                          className={`tab-btn ${filterTab === t.id ? "active" : ""}`}
                          onClick={() => setFilterTab(t.id)}
                        >
                          {t.label}
                        </button>
                      ))}
                    </div>
                  </div>

                  <div className="table-wrap">
                    <table className="data-table">
                      <thead>
                        <tr>
                          <th>Time</th>
                          <th>Transaction ID</th>
                          <th>Card</th>
                          <th>Amount</th>
                          <th>Gate</th>
                          <th>Tier</th>
                          <th>ML Score</th>
                          <th>Label</th>
                        </tr>
                      </thead>
                      <tbody>
                        {filteredEvents.map((ev) => (
                          <tr
                            key={ev.transaction_id}
                            className={
                              selectedEvent?.transaction_id === ev.transaction_id ? "selected" : ""
                            }
                            onClick={() => setSelectedId(ev.transaction_id)}
                          >
                            <td className="mono">{ev.created_at}</td>
                            <td className="mono">{ev.transaction_id}</td>
                            <td className="mono">{ev.card_token}</td>
                            <td className="mono">{formatTRY(ev.amount_try)}</td>
                            <td>
                              <span className="rule-chip">
                                {ev.gate.replace("_SHORT_CIRCUIT", "")}
                              </span>
                            </td>
                            <td>
                              <span className={tierBadgeClass(ev.tier)}>{ev.tier}</span>
                            </td>
                            <td className="mono">
                              {ev.ml_score !== null ? ev.ml_score.toFixed(4) : "—"}
                            </td>
                            <td>
                              <span
                                className={
                                  ev.analyst_label === "CONFIRMED_FRAUD"
                                    ? "badge badge-decline"
                                    : ev.analyst_label === "FALSE_POSITIVE"
                                    ? "badge badge-approve"
                                    : "badge badge-monitor"
                                }
                              >
                                {ev.analyst_label}
                              </span>
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                </div>

                <aside className="panel">
                  <div className="panel-header">
                    <h2 className="panel-title">Case Inspector</h2>
                  </div>
                  {selectedEvent ? (
                    <div className="inspector-body">
                      <div className="detail-grid">
                        <span className="detail-key">Transaction</span>
                        <span className="detail-val mono">{selectedEvent.transaction_id}</span>

                        <span className="detail-key">Card Token</span>
                        <span className="detail-val mono">{selectedEvent.card_token}</span>

                        <span className="detail-key">Amount</span>
                        <span className="detail-val mono">{formatTRY(selectedEvent.amount_try)}</span>

                        <span className="detail-key">Channel / Geo</span>
                        <span className="detail-val mono">
                          {selectedEvent.channel} &middot; IP:{selectedEvent.ip_country} / M:
                          {selectedEvent.merchant_country}
                        </span>

                        <span className="detail-key">Decision Gate</span>
                        <span className="detail-val mono">{selectedEvent.gate}</span>

                        <span className="detail-key">Calibrated Score</span>
                        <span className="detail-val mono">
                          {selectedEvent.ml_score !== null
                            ? selectedEvent.ml_score.toFixed(4)
                            : "Bypassed (Rule Short-Circuit)"}
                        </span>
                      </div>

                      <hr className="divider" />

                      <div>
                        <div className="kpi-label" style={{ marginBottom: 8 }}>
                          Triggered Rules
                        </div>
                        <div style={{ display: "flex", flexWrap: "wrap", gap: 6 }}>
                          {selectedEvent.triggered_rules.map((r) => (
                            <span key={r} className="rule-chip">
                              {r}
                            </span>
                          ))}
                        </div>
                      </div>

                      <hr className="divider" />

                      <div>
                        <div className="kpi-label" style={{ marginBottom: 8 }}>
                          Analyst Disposition
                        </div>
                        <div className="action-row">
                          <button
                            className="btn btn-danger"
                            onClick={() =>
                              submitLabel(selectedEvent.transaction_id, "CONFIRMED_FRAUD")
                            }
                          >
                            Confirm Fraud
                          </button>
                          <button
                            className="btn btn-success"
                            onClick={() =>
                              submitLabel(selectedEvent.transaction_id, "FALSE_POSITIVE")
                            }
                          >
                            False Positive
                          </button>
                        </div>
                      </div>
                    </div>
                  ) : (
                    <div className="inspector-body">Select a transaction to inspect.</div>
                  )}
                </aside>
              </section>
            </>
          ) : (
            <section className="panel">
              <div className="panel-header">
                <h2 className="panel-title">L0–L5 Calibration Thresholds</h2>
              </div>
              <div className="table-wrap">
                <table className="data-table">
                  <thead>
                    <tr>
                      <th>Tier</th>
                      <th>Calibrated Probability</th>
                      <th>Enforcement Action</th>
                    </tr>
                  </thead>
                  <tbody>
                    {L0_L5_POLICY.map((row) => (
                      <tr key={row.tier}>
                        <td>
                          <span className={row.badge}>{row.tier}</span>
                        </td>
                        <td className="mono">{row.threshold}</td>
                        <td>{row.action}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </section>
          )}
        </main>
      </div>
    </div>
  );
}
