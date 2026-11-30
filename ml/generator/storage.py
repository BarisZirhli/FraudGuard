"""Storage exporters for synthetic datasets (Parquet, CSV, SQLite, and PostgreSQL)."""

from __future__ import annotations

import json
from pathlib import Path
import sqlite3
from typing import Mapping

import pandas as pd


def save_tables_to_disk(
    tables: Mapping[str, pd.DataFrame],
    output_dir: Path,
    fmt: str = "parquet",
) -> list[Path]:
    """Write all generated tables to Parquet or CSV files (skip when fmt == 'none')."""
    if fmt == "none":
        return []
    output_dir.mkdir(parents=True, exist_ok=True)
    written: list[Path] = []
    for name, df in tables.items():
        if fmt == "parquet":
            path = output_dir / f"{name}.parquet"
            df.to_parquet(path, index=False)
        elif fmt == "csv":
            path = output_dir / f"{name}.csv"
            df.to_csv(path, index=False)
        else:
            raise ValueError(f"Unsupported output format: {fmt}")
        written.append(path)
    return written


def save_tables_to_sqlite(
    tables: Mapping[str, pd.DataFrame],
    sqlite_path: Path,
) -> Path:
    """Write all generated tables into a local SQLite database."""
    sqlite_path.parent.mkdir(parents=True, exist_ok=True)
    with sqlite3.connect(sqlite_path) as conn:
        for name, df in tables.items():
            out_df = df.copy()
            for col in out_df.columns:
                if out_df[col].apply(lambda v: isinstance(v, (list, dict))).any():
                    out_df[col] = out_df[col].apply(
                        lambda v: json.dumps(v) if isinstance(v, (list, dict)) else v
                    )
            out_df.to_sql(name, conn, if_exists="replace", index=False)
        conn.commit()
    return sqlite_path


def export_sqlite_to_parquet(
    sqlite_path: Path,
    output_dir: Path,
    table_names: list[str] | None = None,
) -> list[Path]:
    """Read tables from SQLite and export them to Parquet for ML training."""
    output_dir.mkdir(parents=True, exist_ok=True)
    written: list[Path] = []
    with sqlite3.connect(sqlite_path) as conn:
        if table_names is None:
            cur = conn.execute("SELECT name FROM sqlite_master WHERE type='table'")
            table_names = [row[0] for row in cur.fetchall()]
        for name in table_names:
            df = pd.read_sql_query(f"SELECT * FROM {name}", conn)
            path = output_dir / f"{name}.parquet"
            df.to_parquet(path, index=False)
            written.append(path)
    return written


def save_tables_to_postgres(
    tables: Mapping[str, pd.DataFrame],
    pg_dsn: str,
) -> None:
    """Bulk-insert generated tables into PostgreSQL using psycopg2."""
    import psycopg2
    from psycopg2.extras import execute_values

    insert_order = [
        "banks",
        "customers",
        "cards",
        "merchants",
        "terminals",
        "devices",
        "transactions",
        "labels",
    ]

    with psycopg2.connect(pg_dsn) as conn:
        with conn.cursor() as cur:
            for name in insert_order:
                if name not in tables:
                    continue
                df = tables[name].copy()
                if df.empty:
                    continue

                # Convert list columns (e.g. bin_prefixes) or NaN safely
                cols = list(df.columns)
                if name == "transactions" and "is_legit_anomaly" in cols:
                    df = df.drop(columns=["is_legit_anomaly", "customer_id", "observed_label", "label_available_at"], errors="ignore")
                    cols = list(df.columns)

                records = []
                for row in df.itertuples(index=False, name=None):
                    clean_row = tuple(
                        None if (isinstance(v, float) and pd.isna(v)) else v
                        for v in row
                    )
                    records.append(clean_row)

                col_sql = ", ".join(cols)
                sql = f"INSERT INTO {name} ({col_sql}) VALUES %s ON CONFLICT DO NOTHING"
                execute_values(cur, sql, records, page_size=5000)
        conn.commit()
