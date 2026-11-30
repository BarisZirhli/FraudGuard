"""Tests for FraudGuard synthetic data generator (Faz 1 DoD)."""

from __future__ import annotations

from pathlib import Path
import re

import pandas as pd

from ml.generator.config import GeneratorConfig
from ml.generator.generate import run_generation, validate_referential_integrity
from ml.generator.storage import save_tables_to_disk


def test_generator_end_to_end(tmp_path: Path) -> None:
    cfg = GeneratorConfig(
        num_banks=6,
        num_customers=500,
        num_merchants=300,
        months=4,
        target_fraud_rate=0.006,
        legit_anomaly_rate=0.005,
        seed=123,
        output_dir=tmp_path,
        output_format="parquet",
    )
    tables = run_generation(cfg)
    validate_referential_integrity(tables)

    # Check all required tables exist and are non-empty
    expected_tables = {
        "banks",
        "customers",
        "cards",
        "merchants",
        "terminals",
        "devices",
        "transactions",
        "labels",
    }
    assert set(tables.keys()) == expected_tables
    for name, df in tables.items():
        assert not df.empty, f"{name} should not be empty"

    # Check 6 personas are represented
    assert list(tables["banks"]["name"]) == ["Bank A", "Bank B", "Bank C", "Bank D", "Bank E", "Bank F"]
    personas = set(tables["customers"]["persona"].unique())
    assert personas == {
        "student",
        "min_wage",
        "white_collar",
        "high_income",
        "retired",
        "frequent_traveler",
    }

    # Check PCI-DSS: no raw PANs in cards (card_token starts with tok_)
    assert tables["cards"]["card_token"].str.startswith("tok_").all()
    assert not any(re.fullmatch(r"\d{16}", str(t)) for t in tables["cards"]["card_token"])

    # Check fraud rate is within 0.2% - 1.0% band
    txns = tables["transactions"]
    fraud_rate = float(txns["is_fraud_ground_truth"].mean())
    assert 0.002 <= fraud_rate <= 0.01, f"Fraud rate {fraud_rate:.4%} outside [0.2%, 1.0%]"

    # Check all 9 fraud scenarios are present
    scenarios = set(txns[txns["is_fraud_ground_truth"]]["fraud_type"].unique())
    expected_scenarios = {
        "card_testing",
        "impossible_travel",
        "skimming",
        "stolen_card",
        "cnp_fraud",
        "capacity_breach",
        "account_takeover",
        "bust_out",
        "merchant_collusion",
    }
    assert expected_scenarios.issubset(scenarios)

    # Check legit anomalies are present and not marked as fraud
    legit_anom = txns[txns["is_legit_anomaly"]]
    assert len(legit_anom) > 0
    assert not legit_anom["is_fraud_ground_truth"].any()

    # Check delayed & noisy observed labels
    assert txns["mcc"].notna().all()
    assert {"PURCHASE", "REFUND", "CASH_WITHDRAWAL", "RECURRING"}.issubset(set(txns["txn_type"].unique()))
    assert set(txns["observed_label"].unique()).issubset({"FRAUD", "LEGIT"})
    assert (pd.to_datetime(txns["label_available_at"], utc=True) > pd.to_datetime(txns["created_at"], utc=True)).all()

    # Check disk export
    written = save_tables_to_disk(tables, tmp_path, fmt="parquet")
    assert len(written) == len(expected_tables)
    for p in written:
        assert p.exists() and p.stat().st_size > 0


def test_live_fx_rates_and_fallback(monkeypatch) -> None:
    from ml.generator.helper.fx_rates import apply_live_fx_rates_to_spec, fetch_live_fx_rates

    # Live API check
    rates, source = fetch_live_fx_rates(
        base_currency="TRY",
        fallback_rates={"USD": 50.8, "EUR": 55.5, "GBP": 66.20, "AED": 13.85, "AZN": 29.88},
        timeout=5.0,
    )
    assert rates["TRY"] == 1.0
    for curr in ("USD", "EUR", "GBP", "AED", "AZN"):
        assert curr in rates and rates[curr] > 0

    # Fallback check when network fails
    import requests

    def _fail(*args, **kwargs):
        raise requests.ConnectionError("offline")

    monkeypatch.setattr(requests, "get", _fail)
    fb_rates, fb_source = fetch_live_fx_rates(
        base_currency="TRY",
        fallback_rates={"USD": 50.8, "EUR": 55.5},
    )
    assert fb_source == "fallback"
    assert fb_rates["USD"] == 50.8
    assert fb_rates["EUR"] == 55.5

    # Spec update check
    cfg = GeneratorConfig()
    spec = cfg.load_spec()
    updated_spec, spec_src, used = apply_live_fx_rates_to_spec(spec, use_live_fx=False)
    assert spec_src == "static"
    assert used["TRY"] == 1.0
    assert updated_spec["foreign_cities"][0]["rate_to_try"] > 0


def test_sqlite_1000_and_export_parquet(tmp_path: Path) -> None:
    import sqlite3
    from ml.generator.storage import export_sqlite_to_parquet, save_tables_to_disk, save_tables_to_sqlite

    db_path = tmp_path / "fraudguard.db"
    parquet_dir = tmp_path / "parquet_out"

    cfg = GeneratorConfig(
        num_banks=6,
        num_customers=120,
        num_merchants=100,
        months=2,
        max_transactions=1000,
        output_format="none",
        sqlite_db=db_path,
        use_live_fx=False,
        seed=7,
    )
    tables = run_generation(cfg)
    assert len(tables["transactions"]) == 1000
    assert len(tables["labels"]) == 1000
    assert save_tables_to_disk(tables, parquet_dir, fmt="none") == []

    save_tables_to_sqlite(tables, db_path)
    assert db_path.exists()

    with sqlite3.connect(db_path) as conn:
        cnt = conn.execute("SELECT COUNT(*) FROM transactions").fetchone()[0]
        assert cnt == 1000

    written = export_sqlite_to_parquet(db_path, parquet_dir)
    assert len(written) == 8
    txns_pq = pd.read_parquet(parquet_dir / "transactions.parquet")
    assert len(txns_pq) == 1000
