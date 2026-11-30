"""Delayed and noisy observed label generation (Section 5.1 & Section 9)."""

from __future__ import annotations

import uuid

import numpy as np
import pandas as pd

from ml.generator.config import LabelCalibration


def generate_labels(
    transactions_df: pd.DataFrame,
    friendly_fraud_noise_rate: float,
    missed_fraud_rate: float,
    rng: np.random.Generator,
    calibration: LabelCalibration | None = None,
) -> tuple[pd.DataFrame, pd.DataFrame]:
    """Generate `labels` table and attach `observed_label` + `label_available_at` to transactions."""
    cal = calibration or LabelCalibration()
    n = len(transactions_df)
    is_gt_fraud = transactions_df["is_fraud_ground_truth"].to_numpy(dtype=bool)
    created_at = pd.to_datetime(transactions_df["created_at"], utc=True)

    observed_labels = np.empty(n, dtype=object)
    sources = np.empty(n, dtype=object)
    delay_seconds = np.zeros(n, dtype=float)

    # Pre-draw uniform random numbers for label noise and feedback channel selection
    r_noise = rng.random(n)
    r_src = rng.random(n)

    for i in range(n):
        if is_gt_fraud[i]:
            if r_noise[i] < missed_fraud_rate:
                # Unreported / missed fraud -> times out as LEGIT
                observed_labels[i] = "LEGIT"
                sources[i] = "TIMEOUT"
                delay_seconds[i] = float(rng.integers(*cal.timeout_delay_range))
            else:
                observed_labels[i] = "FRAUD"
                p = r_src[i]
                if p < cal.fraud_app_cutoff:
                    sources[i] = "CUSTOMER_APP"
                    delay_seconds[i] = float(rng.integers(*cal.fraud_app_delay_range))
                elif p < cal.fraud_sms_cutoff:
                    sources[i] = "SMS"
                    delay_seconds[i] = float(rng.integers(*cal.fraud_sms_delay_range))
                elif p < cal.fraud_audit_cutoff:
                    sources[i] = "AUDIT"
                    delay_seconds[i] = float(rng.integers(*cal.fraud_audit_delay_range))
                else:
                    sources[i] = "CHARGEBACK"
                    delay_seconds[i] = float(rng.integers(*cal.fraud_chargeback_delay_range))
        else:
            if r_noise[i] < friendly_fraud_noise_rate:
                # Friendly fraud noise: legitimate transaction disputed as FRAUD
                observed_labels[i] = "FRAUD"
                sources[i] = "CHARGEBACK"
                delay_seconds[i] = float(rng.integers(*cal.friendly_fraud_delay_range))
            else:
                observed_labels[i] = "LEGIT"
                p = r_src[i]
                if p < cal.legit_app_cutoff:
                    sources[i] = "CUSTOMER_APP"
                    delay_seconds[i] = float(rng.integers(*cal.legit_app_delay_range))
                elif p < cal.legit_audit_cutoff:
                    sources[i] = "AUDIT"
                    delay_seconds[i] = float(rng.integers(*cal.legit_audit_delay_range))
                else:
                    sources[i] = "TIMEOUT"
                    delay_seconds[i] = float(rng.integers(*cal.timeout_delay_range))

    label_available_at = created_at + pd.to_timedelta(delay_seconds, unit="s")

    txns_out = transactions_df.copy()
    txns_out["observed_label"] = observed_labels
    txns_out["label_available_at"] = label_available_at

    labels_df = pd.DataFrame(
        {
            "label_id": [str(uuid.UUID(bytes=rng.bytes(16))) for _ in range(n)],
            "transaction_id": txns_out["transaction_id"].values,
            "label": observed_labels,
            "source": sources,
            "labeled_at": label_available_at,
            "label_available_at": label_available_at,
        }
    )

    return txns_out, labels_df
