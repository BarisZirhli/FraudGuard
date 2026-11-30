"""Export tables from SQLite (or PostgreSQL) to Parquet for ML model training."""

from __future__ import annotations

import argparse
from pathlib import Path

from ml.generator.storage import export_sqlite_to_parquet


def main(argv: list[str] | None = None) -> None:
    parser = argparse.ArgumentParser(description="Export FraudGuard DB tables to Parquet")
    parser.add_argument("--sqlite-db", type=Path, default=Path("data/fraudguard.db"), help="SQLite DB path")
    parser.add_argument("--output-dir", type=Path, default=Path("data/synthetic"), help="Parquet output directory")
    parser.add_argument(
        "--tables",
        nargs="+",
        default=["transactions"],
        help="Tables to export (default: transactions; use 'all' for all tables)",
    )
    args = parser.parse_args(argv)

    table_names = None if args.tables == ["all"] else args.tables
    written = export_sqlite_to_parquet(args.sqlite_db, args.output_dir, table_names=table_names)
    print(f"Exported {len(written)} Parquet file(s) from {args.sqlite_db} -> {args.output_dir}")


if __name__ == "__main__":
    main()
