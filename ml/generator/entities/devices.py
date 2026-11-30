"""Generate legitimate customer devices for CNP transactions."""

from __future__ import annotations

from datetime import datetime, timedelta
import hashlib

import numpy as np
import pandas as pd

DEVICES_PER_CUSTOMER_CHOICES = [1, 2, 3]
DEVICES_PER_CUSTOMER_PROBS = [0.65, 0.28, 0.07]
MIN_DEVICE_AGE_DAYS = 5
MIN_MAX_AGE_DAYS = 10


def generate_devices(
    customers_df: pd.DataFrame,
    start_date: datetime,
    rng: np.random.Generator,
) -> pd.DataFrame:
    """Generate devices table matching fraudguard.md Section 9."""
    rows = []
    dev_seq = 0
    for cust in customers_df.itertuples(index=False):
        n_devices = int(rng.choice(DEVICES_PER_CUSTOMER_CHOICES, p=DEVICES_PER_CUSTOMER_PROBS))
        max_age_days = max(MIN_MAX_AGE_DAYS, (start_date - cust.customer_since).days)
        for _ in range(n_devices):
            dev_seq += 1
            raw = f"dev_{cust.customer_id}_{dev_seq}_{rng.integers(10**9)}"
            device_hash = hashlib.sha256(raw.encode("utf-8")).hexdigest()[:32]
            first_seen_at = start_date - timedelta(days=int(rng.integers(MIN_DEVICE_AGE_DAYS, max_age_days + 1)))
            rows.append(
                {
                    "device_hash": device_hash,
                    "customer_id": cust.customer_id,
                    "ip_country": "TR",
                    "first_seen_at": first_seen_at,
                }
            )

    return pd.DataFrame(rows)
