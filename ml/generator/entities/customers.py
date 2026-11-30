"""Generate synthetic customers with 6-persona distribution."""

from __future__ import annotations

from datetime import datetime, timedelta
from typing import Any
import uuid

import numpy as np
import pandas as pd


def _age_band(age: int) -> str:
    if age < 25:
        return "18-24"
    if age < 35:
        return "25-34"
    if age < 45:
        return "35-44"
    if age < 55:
        return "45-54"
    if age < 65:
        return "55-64"
    return "65+"


def _income_band(income: float) -> str:
    if income < 15_000:
        return "LOW"
    if income < 35_000:
        return "LOWER_MID"
    if income < 80_000:
        return "MID"
    if income < 150_000:
        return "HIGH"
    return "VERY_HIGH"


def generate_customers(
    num_customers: int,
    spec: dict[str, Any],
    start_date: datetime,
    rng: np.random.Generator,
) -> pd.DataFrame:
    """Generate customers table matching fraudguard.md Section 9 & 10."""
    personas_cfg = spec["personas"]
    persona_names = list(personas_cfg.keys())
    persona_weights = np.array([personas_cfg[p]["weight"] for p in persona_names], dtype=float)
    persona_weights /= persona_weights.sum()

    cities = spec["domestic_cities"]
    city_weights = np.array([c["weight"] for c in cities], dtype=float)
    city_weights /= city_weights.sum()

    chosen_personas = rng.choice(persona_names, size=num_customers, p=persona_weights)
    chosen_city_idx = rng.choice(len(cities), size=num_customers, p=city_weights)

    tenure_days = rng.integers(90, 365 * 10, size=num_customers)
    risk_segments = rng.choice(["LOW", "MEDIUM", "HIGH"], size=num_customers, p=[0.70, 0.24, 0.06])

    rows = []
    for i in range(num_customers):
        p_name = str(chosen_personas[i])
        p_cfg = personas_cfg[p_name]
        age_min, age_max = p_cfg["age_range"]
        age = int(rng.integers(age_min, age_max + 1))
        occ = str(rng.choice(p_cfg["occupation_groups"]))
        income = float(
            np.round(
                np.exp(
                    rng.normal(p_cfg["income_lognormal_mu"], p_cfg["income_lognormal_sigma"])
                ),
                -2,
            )
        )
        income = max(5_000.0, income)

        c = cities[int(chosen_city_idx[i])]
        # Slight jitter around city center (~5 km)
        lat = float(np.round(c["lat"] + rng.normal(0.0, 0.045), 6))
        lon = float(np.round(c["lon"] + rng.normal(0.0, 0.045), 6))

        customer_since = start_date - timedelta(days=int(tenure_days[i]))

        rows.append(
            {
                "customer_id": str(uuid.UUID(bytes=rng.bytes(16))),
                "persona": p_name,
                "age": age,
                "age_band": _age_band(age),
                "occupation_group": occ,
                "monthly_income": income,
                "income_band": _income_band(income),
                "home_city": c["city"],
                "home_lat": lat,
                "home_lon": lon,
                "customer_since": customer_since,
                "risk_segment": str(risk_segments[i]),
            }
        )

    return pd.DataFrame(rows)
