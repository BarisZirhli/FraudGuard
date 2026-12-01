import React from "react";

const tiers = [
  { tier: "L0_APPROVE", threshold: "< 0.0368", action: "Approve" },
  { tier: "L1_MONITOR", threshold: "0.0368 – 0.0549", action: "Approve + Watchlist" },
  { tier: "L2_PUSH", threshold: "0.0549 – 0.0957", action: "Mobile Push" },
  { tier: "L3_SMS_OTP", threshold: "0.0957 – 0.1176", action: "SMS OTP" },
  { tier: "L4_AUDIT_CALL", threshold: "0.1176 – 0.4352", action: "Hold + Audit + Call" },
  { tier: "L5_DECLINE_BLOCK", threshold: ">= 0.4352", action: "Decline + Block" }
];

export default function App() {
  return (
    <main style={{ fontFamily: "system-ui, sans-serif", maxWidth: 960, margin: "2rem auto", padding: "0 1rem" }}>
      <h1>FraudGuard Risk &amp; Anomaly Dashboard</h1>
      <p>ONNX hybrid scoring (XGBoost + Isotonic Calibration + IsolationForest) &amp; L0–L5 tiered verification.</p>
      <table style={{ width: "100%", borderCollapse: "collapse", marginTop: "1.5rem" }}>
        <thead>
          <tr style={{ textAlign: "left", borderBottom: "2px solid #e5e7eb" }}>
            <th style={{ padding: "0.5rem" }}>Tier</th>
            <th style={{ padding: "0.5rem" }}>Hybrid Score</th>
            <th style={{ padding: "0.5rem" }}>Action</th>
          </tr>
        </thead>
        <tbody>
          {tiers.map((row) => (
            <tr key={row.tier} style={{ borderBottom: "1px solid #f3f4f6" }}>
              <td style={{ padding: "0.5rem", fontWeight: 600 }}>{row.tier}</td>
              <td style={{ padding: "0.5rem" }}>{row.threshold}</td>
              <td style={{ padding: "0.5rem" }}>{row.action}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </main>
  );
}
