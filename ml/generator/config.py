"""Configuration, calibration constants, and YAML loader for FraudGuard synthetic data generator."""

from __future__ import annotations

from dataclasses import dataclass, field
from datetime import datetime, timezone
from pathlib import Path
from typing import Any

import yaml

DEFAULT_PERSONAS_PATH = Path(__file__).parent / "personas.yaml"

SECONDS_PER_DAY = 86_400


@dataclass(frozen=True)
class LabelCalibration:
    """Operational delay windows (in seconds) and source shares for observed labels.

    Based on typical card-issuer feedback channels:
    - CUSTOMER_APP / SMS: real-time or near-real-time customer dispute/confirmation (minutes)
    - AUDIT: internal fraud ops review queue (hours)
    - CHARGEBACK: interbank dispute cycle (days to weeks)
    - TIMEOUT: uncontested window expiry defaulted to LEGIT (30-60 days)
    """

    # Fraud label source cumulative probability cutoffs:
    # 18% CUSTOMER_APP, 7% SMS, 20% AUDIT, 55% CHARGEBACK
    fraud_app_cutoff: float = 0.18
    fraud_sms_cutoff: float = 0.25
    fraud_audit_cutoff: float = 0.45

    # Legitimate label source cumulative probability cutoffs:
    # 4% CUSTOMER_APP, 1% AUDIT, 95% TIMEOUT
    legit_app_cutoff: float = 0.04
    legit_audit_cutoff: float = 0.05

    # Delay ranges (min_seconds, max_seconds)
    fraud_app_delay_range: tuple[int, int] = (60, 1_800)
    fraud_sms_delay_range: tuple[int, int] = (120, 3_600)
    fraud_audit_delay_range: tuple[int, int] = (3_600, 24 * 3_600)
    fraud_chargeback_delay_range: tuple[int, int] = (5 * SECONDS_PER_DAY, 45 * SECONDS_PER_DAY)

    friendly_fraud_delay_range: tuple[int, int] = (7 * SECONDS_PER_DAY, 45 * SECONDS_PER_DAY)
    legit_app_delay_range: tuple[int, int] = (30, 900)
    legit_audit_delay_range: tuple[int, int] = (3_600, 12 * 3_600)
    timeout_delay_range: tuple[int, int] = (30 * SECONDS_PER_DAY, 60 * SECONDS_PER_DAY)


@dataclass
class GeneratorConfig:
    """Configuration for synthetic dataset generation."""

    num_banks: int = 8
    num_customers: int = 10_000
    num_merchants: int = 2_000
    months: int = 8
    start_date: datetime = field(
        default_factory=lambda: datetime(2026, 1, 1, 0, 0, 0, tzinfo=timezone.utc)
    )
    # Typical card-network fraud rate band is 0.2% - 1.0%; default targets midpoint (0.55%).
    target_fraud_rate: float = 0.0055
    # Legitimate high-spend anomalies (wedding, holiday, appliance renewal, campaign) to test false-positive resilience.
    legit_anomaly_rate: float = 0.004
    # Share of legitimate transactions falsely disputed by cardholders ("friendly fraud").
    friendly_fraud_noise_rate: float = 0.0005
    # Share of ground-truth fraud never reported/detected before timeout window expires.
    missed_fraud_rate: float = 0.08
    label_calibration: LabelCalibration = field(default_factory=LabelCalibration)

    seed: int = 42
    output_dir: Path = Path("data/synthetic")
    output_format: str = "parquet"  # parquet | csv | none
    pg_dsn: str | None = None
    sqlite_db: Path | None = None
    max_transactions: int | None = None
    use_live_fx: bool = True
    personas_path: Path = DEFAULT_PERSONAS_PATH

    def load_spec(self) -> dict[str, Any]:
        """Load personas, MCC catalog, and city coordinates from YAML."""
        with self.personas_path.open("r", encoding="utf-8") as fh:
            return yaml.safe_load(fh)
