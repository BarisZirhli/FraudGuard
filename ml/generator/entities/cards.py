"""Generate synthetic cards (1-3 per customer, tokenized PAN)."""

from __future__ import annotations

from datetime import datetime, timedelta
import hashlib
from typing import Any

import numpy as np
import pandas as pd

CARD_SCHEMES = ["VISA", "MC", "TROY"]
CARD_SCHEME_PROBS = [0.42, 0.43, 0.15]

CARDS_PER_CUSTOMER_CHOICES = [1, 2, 3]
CARDS_PER_CUSTOMER_PROBS = [0.62, 0.30, 0.08]

TYPE_LIMIT_MULTIPLIER = {
    "student": 0.75,
    "classic": 1.0,
    "gold": 1.4,
    "platinum": 2.0,
    "business": 2.5,
}
MIN_CREDIT_LIMIT_TRY = 5_000.0
# Beta(1.5, 6.0) models typical right-skewed credit utilization (~20% mean)
UTILIZATION_BETA_ALPHA = 1.5
UTILIZATION_BETA_BETA = 6.0
UTILIZATION_IMPACT_FACTOR = 0.5

CARD_STATUS_CHOICES = ["ACTIVE", "BLOCKED", "LOST"]
CARD_STATUS_PROBS = [0.975, 0.015, 0.010]

INTL_PROB_THRESHOLD = 0.05
INTL_ENABLED_HIGH_PROB = 0.85
INTL_ENABLED_LOW_PROB = 0.45

CNP_RATIO_THRESHOLD = 0.25
ECOM_ENABLED_HIGH_PROB = 0.92
ECOM_ENABLED_LOW_PROB = 0.65

MIN_CARD_AGE_DAYS = 30


def generate_cards(
    customers_df: pd.DataFrame,
    banks_df: pd.DataFrame,
    spec: dict[str, Any],
    start_date: datetime,
    rng: np.random.Generator,
) -> pd.DataFrame:
    """Generate cards table matching fraudguard.md Section 9 (no raw PAN)."""
    issuer_banks = banks_df[banks_df["role"].isin(["ISSUER", "BOTH"])]
    if issuer_banks.empty:
        issuer_banks = banks_df
    issuer_ids = issuer_banks["bank_id"].tolist()

    personas_cfg = spec["personas"]

    rows = []
    card_seq = 0
    for cust in customers_df.itertuples(index=False):
        p_cfg = personas_cfg[cust.persona]
        n_cards = int(rng.choice(CARDS_PER_CUSTOMER_CHOICES, p=CARDS_PER_CUSTOMER_PROBS))
        c_types = list(p_cfg["card_types"].keys())
        c_probs = np.array(list(p_cfg["card_types"].values()), dtype=float)
        c_probs /= c_probs.sum()

        mult_low, mult_high = p_cfg["limit_income_mult"]
        for _ in range(n_cards):
            card_seq += 1
            card_type = str(rng.choice(c_types, p=c_probs))
            mult = float(rng.uniform(mult_low, mult_high)) * TYPE_LIMIT_MULTIPLIER[card_type]
            credit_limit = float(np.round(max(MIN_CREDIT_LIMIT_TRY, cust.monthly_income * mult), -2))
            util = float(rng.beta(UTILIZATION_BETA_ALPHA, UTILIZATION_BETA_BETA))
            available_limit = float(np.round(credit_limit * (1.0 - util * UTILIZATION_IMPACT_FACTOR), 2))

            status = str(rng.choice(CARD_STATUS_CHOICES, p=CARD_STATUS_PROBS))
            intl_enabled = bool(
                rng.random() < (INTL_ENABLED_HIGH_PROB if p_cfg["intl_prob"] > INTL_PROB_THRESHOLD else INTL_ENABLED_LOW_PROB)
            )
            ecom_enabled = bool(
                rng.random() < (ECOM_ENABLED_HIGH_PROB if p_cfg["cnp_ratio"] > CNP_RATIO_THRESHOLD else ECOM_ENABLED_LOW_PROB)
            )

            max_age_days = max(MIN_CARD_AGE_DAYS, (start_date - cust.customer_since).days)
            issued_at = start_date - timedelta(days=int(rng.integers(MIN_CARD_AGE_DAYS, max_age_days + 1)))

            token_raw = f"fg_tok_{cust.customer_id}_{card_seq}_{rng.integers(10**9)}"
            card_token = "tok_" + hashlib.sha256(token_raw.encode("utf-8")).hexdigest()[:24]

            rows.append(
                {
                    "card_token": card_token,
                    "customer_id": cust.customer_id,
                    "issuer_bank_id": str(rng.choice(issuer_ids)),
                    "card_type": card_type,
                    "scheme": str(rng.choice(CARD_SCHEMES, p=CARD_SCHEME_PROBS)),
                    "credit_limit": credit_limit,
                    "available_limit": available_limit,
                    "status": status,
                    "intl_enabled": intl_enabled,
                    "ecom_enabled": ecom_enabled,
                    "issued_at": issued_at,
                }
            )

    return pd.DataFrame(rows)
