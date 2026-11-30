"""Generate synthetic merchants and terminals."""

from __future__ import annotations

from typing import Any
import uuid

from faker import Faker
import numpy as np
import pandas as pd


def generate_merchants_and_terminals(
    num_merchants: int,
    banks_df: pd.DataFrame,
    spec: dict[str, Any],
    rng: np.random.Generator,
    seed: int = 42,
) -> tuple[pd.DataFrame, pd.DataFrame]:
    """Generate merchants and terminals tables matching fraudguard.md Section 9."""
    fake = Faker("en_US")
    fake.seed_instance(seed)

    acquirer_banks = banks_df[banks_df["role"].isin(["ACQUIRER", "BOTH"])]
    if acquirer_banks.empty:
        acquirer_banks = banks_df
    acquirer_ids = acquirer_banks["bank_id"].tolist()

    mcc_cfg = spec["mcc_catalog"]
    mccs = list(mcc_cfg.keys())

    dom_cities = spec["domestic_cities"]
    dom_weights = np.array([c["weight"] for c in dom_cities], dtype=float)
    dom_weights /= dom_weights.sum()

    for_cities = spec["foreign_cities"]

    merchant_rows = []
    terminal_rows = []

    for i in range(num_merchants):
        merchant_id = f"MCH_{i + 1:06d}"
        mcc = str(rng.choice(mccs))
        mcc_info = mcc_cfg[mcc]
        is_online = bool(rng.random() < mcc_info["online_prob"])

        # ~12% foreign merchants (online + travel/retail)
        is_foreign = bool(rng.random() < 0.12)
        if is_foreign:
            fc = for_cities[int(rng.integers(0, len(for_cities)))]
            country = fc["country"]
            city = fc["city"]
            lat = float(np.round(fc["lat"] + rng.normal(0.0, 0.03), 6))
            lon = float(np.round(fc["lon"] + rng.normal(0.0, 0.03), 6))
        else:
            dc = dom_cities[int(rng.choice(len(dom_cities), p=dom_weights))]
            country = "TR"
            city = dc["city"]
            lat = float(np.round(dc["lat"] + rng.normal(0.0, 0.04), 6))
            lon = float(np.round(dc["lon"] + rng.normal(0.0, 0.04), 6))

        risk_prob = min(0.85, mcc_info["risk_score"] * 0.4)
        risk_level = "HIGH" if rng.random() < risk_prob * 0.35 else (
            "MEDIUM" if rng.random() < risk_prob else "LOW"
        )

        # Keep merchant names clean & fast
        company = fake.company() if i < 500 else f"{city} {mcc_info['name'].split('/')[0].strip()} #{i + 1}"

        merchant_rows.append(
            {
                "merchant_id": merchant_id,
                "name": company,
                "mcc": mcc,
                "acquirer_bank_id": str(rng.choice(acquirer_ids)),
                "country": country,
                "city": city,
                "lat": lat,
                "lon": lon,
                "is_online": is_online,
                "risk_level": risk_level,
            }
        )

        # Terminals: online merchants get VIRTUAL, physical merchants get POS (and occasionally ATM)
        if is_online:
            n_terms = int(rng.integers(1, 3))
            for t in range(n_terms):
                terminal_rows.append(
                    {
                        "terminal_id": f"TRM_{i + 1:06d}_{t + 1}",
                        "merchant_id": merchant_id,
                        "type": "VIRTUAL",
                    }
                )
        else:
            n_terms = int(rng.integers(1, 4))
            for t in range(n_terms):
                t_type = "ATM" if mcc == "6011" else "POS"
                terminal_rows.append(
                    {
                        "terminal_id": f"TRM_{i + 1:06d}_{t + 1}",
                        "merchant_id": merchant_id,
                        "type": t_type,
                    }
                )

    return pd.DataFrame(merchant_rows), pd.DataFrame(terminal_rows)
