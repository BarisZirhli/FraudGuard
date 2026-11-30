"""CLI entrypoint for FraudGuard 9-step synthetic data generator."""

from __future__ import annotations

import argparse
from datetime import datetime, timezone
from pathlib import Path
import time
from typing import Any

import numpy as np
import pandas as pd

from ml.generator.config import GeneratorConfig
from ml.generator.entities.banks import generate_banks
from ml.generator.entities.cards import generate_cards
from ml.generator.entities.customers import generate_customers
from ml.generator.entities.devices import generate_devices
from ml.generator.entities.merchants import generate_merchants_and_terminals
from ml.generator.fraud_scenarios import inject_fraud_scenarios
from ml.generator.helper import apply_live_fx_rates_to_spec
from ml.generator.labels import generate_labels
from ml.generator.storage import save_tables_to_disk, save_tables_to_postgres, save_tables_to_sqlite
from ml.generator.transactions import MerchantIndex, generate_normal_transactions


def validate_referential_integrity(tables: dict[str, pd.DataFrame]) -> None:
    """Verify zero referential integrity errors across all generated tables."""
    bank_ids = set(tables["banks"]["bank_id"])
    cust_ids = set(tables["customers"]["customer_id"])
    card_tokens = set(tables["cards"]["card_token"])
    merchant_ids = set(tables["merchants"]["merchant_id"])
    terminal_ids = set(tables["terminals"]["terminal_id"])
    txn_ids = set(tables["transactions"]["transaction_id"])

    assert set(tables["cards"]["customer_id"]).issubset(cust_ids), "Orphan customer_id in cards"
    assert set(tables["cards"]["issuer_bank_id"]).issubset(bank_ids), "Orphan issuer_bank_id in cards"
    assert set(tables["merchants"]["acquirer_bank_id"]).issubset(bank_ids), "Orphan acquirer_bank_id in merchants"
    assert set(tables["terminals"]["merchant_id"]).issubset(merchant_ids), "Orphan merchant_id in terminals"
    assert set(tables["devices"]["customer_id"]).issubset(cust_ids), "Orphan customer_id in devices"

    txns = tables["transactions"]
    assert set(txns["card_token"]).issubset(card_tokens), "Orphan card_token in transactions"
    assert set(txns["merchant_id"]).issubset(merchant_ids), "Orphan merchant_id in transactions"
    assert set(txns["terminal_id"]).issubset(terminal_ids), "Orphan terminal_id in transactions"
    assert set(tables["labels"]["transaction_id"]).issubset(txn_ids), "Orphan transaction_id in labels"


def run_generation(cfg: GeneratorConfig) -> dict[str, pd.DataFrame]:
    """Execute the 9-step synthetic generation pipeline."""
    t0 = time.perf_counter()
    rng = np.random.default_rng(cfg.seed)
    spec = cfg.load_spec()
    spec, fx_source, fx_rates = apply_live_fx_rates_to_spec(spec, use_live_fx=cfg.use_live_fx)

    # 1. Banks
    banks_df = generate_banks(cfg.num_banks, rng)
    # 2. Customers
    customers_df = generate_customers(cfg.num_customers, spec, cfg.start_date, rng)
    # 3. Cards
    cards_df = generate_cards(customers_df, banks_df, spec, cfg.start_date, rng)
    # 4. Merchants & Terminals
    merchants_df, terminals_df = generate_merchants_and_terminals(
        cfg.num_merchants, banks_df, spec, rng, seed=cfg.seed
    )
    # 5. Devices
    devices_df = generate_devices(customers_df, cfg.start_date, rng)

    merchant_index = MerchantIndex(merchants_df, terminals_df)

    # 6 & 8. Normal Transactions + Legit Anomalies
    normal_df = generate_normal_transactions(
        customers_df=customers_df,
        cards_df=cards_df,
        devices_df=devices_df,
        merchant_index=merchant_index,
        spec=spec,
        start_date=cfg.start_date,
        months=cfg.months,
        legit_anomaly_rate=cfg.legit_anomaly_rate,
        rng=rng,
    )

    # 7. Fraud Injection
    txns_df = inject_fraud_scenarios(
        normal_df=normal_df,
        customers_df=customers_df,
        cards_df=cards_df,
        merchants_df=merchants_df,
        merchant_index=merchant_index,
        spec=spec,
        start_date=cfg.start_date,
        months=cfg.months,
        target_fraud_rate=cfg.target_fraud_rate,
        rng=rng,
    )

    # 9. Observed Labels
    txns_df, labels_df = generate_labels(
        transactions_df=txns_df,
        friendly_fraud_noise_rate=cfg.friendly_fraud_noise_rate,
        missed_fraud_rate=cfg.missed_fraud_rate,
        rng=rng,
        calibration=cfg.label_calibration,
    )

    # Optional exact transaction cap (preserves fraud scenarios & referential integrity)
    if cfg.max_transactions is not None and len(txns_df) > cfg.max_transactions:
        fraud_part = txns_df[txns_df["is_fraud_ground_truth"]]
        n_fraud = min(len(fraud_part), max(1, int(round(cfg.max_transactions * cfg.target_fraud_rate))))
        if len(fraud_part) > n_fraud:
            fraud_part = fraud_part.sample(n=n_fraud, random_state=cfg.seed)
        n_normal_keep = cfg.max_transactions - len(fraud_part)
        normal_part = txns_df[~txns_df["is_fraud_ground_truth"]].sample(
            n=max(0, n_normal_keep), random_state=cfg.seed
        )
        txns_df = (
            pd.concat([fraud_part, normal_part], ignore_index=True)
            .sort_values("created_at")
            .reset_index(drop=True)
        )
        kept_ids = set(txns_df["transaction_id"])
        labels_df = labels_df[labels_df["transaction_id"].isin(kept_ids)].reset_index(drop=True)

    tables = {
        "banks": banks_df,
        "customers": customers_df,
        "cards": cards_df,
        "merchants": merchants_df,
        "terminals": terminals_df,
        "devices": devices_df,
        "transactions": txns_df,
        "labels": labels_df,
    }

    validate_referential_integrity(tables)
    elapsed = time.perf_counter() - t0
    _print_summary(tables, elapsed, fx_source=fx_source, fx_rates=fx_rates)
    return tables


def _print_summary(
    tables: dict[str, pd.DataFrame],
    elapsed_s: float,
    fx_source: str = "static",
    fx_rates: dict[str, float] | None = None,
) -> None:
    txns = tables["transactions"]
    n_txns = len(txns)
    n_gt_fraud = int(txns["is_fraud_ground_truth"].sum())
    n_obs_fraud = int((txns["observed_label"] == "FRAUD").sum())
    n_legit_anom = int(txns["is_legit_anomaly"].sum())

    print(f"\n=== FraudGuard Synthetic Generation Complete ({elapsed_s:.2f}s) ===")
    if fx_rates:
        rates_str = ", ".join(f"{k}={v:.4f}" for k, v in sorted(fx_rates.items()) if k != "TRY")
        print(f"  FX rates ({fx_source}): {rates_str}")
    for name, df in tables.items():
        print(f"  {name:<14}: {len(df):>10,} rows")
    print(f"  Ground-truth fraud : {n_gt_fraud:,} / {n_txns:,} ({n_gt_fraud / max(1, n_txns):.4%})")
    print(f"  Observed FRAUD     : {n_obs_fraud:,} / {n_txns:,} ({n_obs_fraud / max(1, n_txns):.4%})")
    print(f"  Legit anomalies    : {n_legit_anom:,}")
    print("  Fraud scenario breakdown:")
    sc = txns[txns["is_fraud_ground_truth"]]["fraud_type"].value_counts()
    for k, v in sc.items():
        print(f"    - {k:<20}: {v:,}")


def parse_args(argv: list[str] | None = None) -> GeneratorConfig:
    parser = argparse.ArgumentParser(description="FraudGuard Synthetic Data Generator")
    parser.add_argument("--banks", type=int, default=8, help="Number of banks (5-10)")
    parser.add_argument("--customers", type=int, default=10_000, help="Number of customers")
    parser.add_argument("--merchants", type=int, default=2_000, help="Number of merchants")
    parser.add_argument("--months", type=int, default=8, help="Months of transaction history")
    parser.add_argument("--fraud-rate", type=float, default=0.0055, help="Target fraud rate (0.002-0.01)")
    parser.add_argument("--legit-anomaly-rate", type=float, default=0.004, help="Legit anomaly rate")
    parser.add_argument("--seed", type=int, default=42, help="Random seed")
    parser.add_argument("--output-dir", type=Path, default=Path("data/synthetic"), help="Output directory")
    parser.add_argument("--format", choices=["parquet", "csv", "none"], default="parquet", help="Output file format")
    parser.add_argument("--max-transactions", type=int, default=None, help="Cap total generated transactions")
    parser.add_argument("--sqlite-db", type=Path, default=None, help="Optional SQLite DB path to store tables")
    parser.add_argument("--pg-dsn", type=str, default=None, help="Optional PostgreSQL DSN for bulk insert")
    parser.add_argument("--no-live-fx", action="store_true", help="Disable live FX API lookup and use static YAML rates")
    args = parser.parse_args(argv)

    return GeneratorConfig(
        num_banks=args.banks,
        num_customers=args.customers,
        num_merchants=args.merchants,
        months=args.months,
        target_fraud_rate=args.fraud_rate,
        legit_anomaly_rate=args.legit_anomaly_rate,
        seed=args.seed,
        output_dir=args.output_dir,
        output_format=args.format,
        pg_dsn=args.pg_dsn,
        sqlite_db=args.sqlite_db,
        max_transactions=args.max_transactions,
        use_live_fx=not args.no_live_fx,
    )


def main(argv: list[str] | None = None) -> None:
    cfg = parse_args(argv)
    tables = run_generation(cfg)
    written = save_tables_to_disk(tables, cfg.output_dir, fmt=cfg.output_format)
    if written:
        print(f"  Saved {len(written)} files to {cfg.output_dir.resolve()}")
    if cfg.sqlite_db:
        db_path = save_tables_to_sqlite(tables, cfg.sqlite_db)
        print(f"  Saved tables to SQLite DB: {db_path.resolve()}")
    if cfg.pg_dsn:
        save_tables_to_postgres(tables, cfg.pg_dsn)
        print("  Inserted tables into PostgreSQL.")


if __name__ == "__main__":
    main()
