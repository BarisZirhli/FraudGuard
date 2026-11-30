"""Generate synthetic banks (ISSUER, ACQUIRER, BOTH)."""

from __future__ import annotations

import string
import uuid

import numpy as np
import pandas as pd

MIN_BANKS = 5
MAX_BANKS = 20
BANK_ROLES = ["BOTH", "ISSUER", "ACQUIRER"]
# Most major retail banks act as both issuer and acquirer
BANK_ROLE_PROBS = [0.6, 0.2, 0.2]
BIN_COUNT_RANGE = (2, 5)  # [min, max) BIN prefixes per bank
BIN_LEADING_DIGITS = ["4", "5", "9"]  # 4=Visa, 5=Mastercard, 9=Domestic/Troy


def generate_banks(num_banks: int, rng: np.random.Generator) -> pd.DataFrame:
    """Generate banks table matching fraudguard.md Section 9."""
    num_banks = max(MIN_BANKS, min(num_banks, MAX_BANKS))

    rows = []
    used_bins: set[str] = set()
    for i in range(num_banks):
        name = f"Bank {string.ascii_uppercase[i]}"
        role = str(rng.choice(BANK_ROLES, p=BANK_ROLE_PROBS))
        bins = []
        for _ in range(int(rng.integers(*BIN_COUNT_RANGE))):
            while True:
                prefix = str(rng.choice(BIN_LEADING_DIGITS)) + f"{rng.integers(10000, 99999)}"
                if prefix not in used_bins:
                    used_bins.add(prefix)
                    bins.append(prefix)
                    break

        rows.append(
            {
                "bank_id": str(uuid.UUID(bytes=rng.bytes(16))),
                "name": name,
                "country": "TR",
                "role": role,
                "bin_prefixes": bins,
            }
        )

    return pd.DataFrame(rows)
