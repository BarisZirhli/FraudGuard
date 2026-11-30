"""8+ realistic fraud scenario injectors with overlapping distributions."""

from __future__ import annotations

from datetime import datetime, timedelta
import hashlib
from typing import Any
import uuid

import numpy as np
import pandas as pd

from ml.generator.transactions import MerchantIndex, _currency_map

SCENARIO_WEIGHTS = {
    "cnp_fraud": 0.24,
    "card_testing": 0.14,
    "stolen_card": 0.14,
    "skimming": 0.10,
    "impossible_travel": 0.10,
    "capacity_breach": 0.08,
    "account_takeover": 0.08,
    "bust_out": 0.06,
    "merchant_collusion": 0.06,
}


def _new_fraud_device(rng: np.random.Generator) -> str:
    raw = f"fraud_dev_{rng.integers(10**12)}_{rng.bytes(8).hex()}"
    return hashlib.sha256(raw.encode("utf-8")).hexdigest()[:32]


def inject_fraud_scenarios(
    normal_df: pd.DataFrame,
    customers_df: pd.DataFrame,
    cards_df: pd.DataFrame,
    merchants_df: pd.DataFrame,
    merchant_index: MerchantIndex,
    spec: dict[str, Any],
    start_date: datetime,
    months: int,
    target_fraud_rate: float,
    rng: np.random.Generator,
) -> pd.DataFrame:
    """Inject all fraud scenarios into the transaction stream at target_fraud_rate."""
    n_normal = len(normal_df)
    target_frauds = max(len(SCENARIO_WEIGHTS) * 2, int(n_normal * target_fraud_rate / (1.0 - target_fraud_rate)))

    total_days = months * 30
    cmap = _currency_map(spec)
    cust_map = {r.customer_id: r for r in customers_df.itertuples(index=False)}
    active_cards = cards_df[cards_df["status"] == "ACTIVE"].reset_index(drop=True)
    for_cities = spec["foreign_cities"]
    dom_cities = [c["city"] for c in spec["domestic_cities"]]

    # Pre-select 3-8 collusive merchants
    high_risk_merchants = merchants_df[merchants_df["risk_level"] == "HIGH"]["merchant_id"].tolist()
    if len(high_risk_merchants) < 5:
        high_risk_merchants = merchants_df["merchant_id"].head(10).tolist()
    collusion_merchants = list(
        rng.choice(high_risk_merchants, size=min(6, len(high_risk_merchants)), replace=False)
    )

    # Index some normal CP transactions for impossible_travel anchors
    cp_normal = normal_df[normal_df["channel"] == "CP"]

    fraud_rows: list[dict[str, Any]] = []

    def _make_row(
        card: pd.Series,
        merchant_id: str,
        ts: datetime,
        amount_try: float,
        channel: str,
        entry_mode: str,
        pin_verified: bool,
        three_ds_result: str | None,
        device_hash: str | None,
        ip_country: str | None,
        billing_shipping_match: bool | None,
        fraud_type: str,
        installment_count: int = 1,
    ) -> dict[str, Any]:
        m_country, m_city, m_lat, m_lon, _, m_mcc = merchant_index.merchant_info[merchant_id]
        term_id, _ = merchant_index.pick_terminal(merchant_id, rng)
        currency, rate = cmap.get(m_country, ("TRY", 1.0))
        amount = float(np.round(amount_try / rate, 2))
        return {
            "transaction_id": str(uuid.UUID(bytes=rng.bytes(16))),
            "card_token": card["card_token"],
            "customer_id": card["customer_id"],
            "merchant_id": merchant_id,
            "terminal_id": term_id,
            "mcc": m_mcc,
            "device_hash": device_hash,
            "amount": amount,
            "currency": currency,
            "amount_try": float(np.round(amount_try, 2)),
            "txn_type": "PURCHASE",
            "channel": channel,
            "entry_mode": entry_mode,
            "pin_verified": pin_verified,
            "three_ds_result": three_ds_result,
            "merchant_country": m_country,
            "merchant_city": m_city,
            "lat": m_lat,
            "lon": m_lon,
            "ip_country": ip_country,
            "billing_shipping_match": billing_shipping_match,
            "installment_count": installment_count,
            "created_at": ts,
            "is_fraud_ground_truth": True,
            "fraud_type": fraud_type,
            "is_legit_anomaly": False,
        }

    # Allocate counts per scenario
    counts = {k: max(2, int(round(target_frauds * w))) for k, w in SCENARIO_WEIGHTS.items()}

    # 1. card_testing (bursts of 3-5 tiny CNP txns within 10 mins)
    rem = counts["card_testing"]
    while rem > 0:
        burst = min(rem, int(rng.integers(3, 6)))
        card = active_cards.iloc[int(rng.integers(0, len(active_cards)))]
        base_ts = start_date + timedelta(
            days=int(rng.integers(5, total_days)),
            hours=int(rng.integers(0, 24)),
            minutes=int(rng.integers(0, 50)),
        )
        dev = _new_fraud_device(rng)
        ip_c = str(rng.choice([fc["country"] for fc in for_cities] + ["TR"], p=[0.11] * len(for_cities) + [1.0 - 0.11 * len(for_cities)]))
        for b in range(burst):
            ts = base_ts + timedelta(seconds=int(rng.integers(15, 110)) * (b + 1))
            mcc = str(rng.choice(["5816", "5999", "4121"]))
            m_id = merchant_index.pick_merchant("Istanbul", "TR", True, mcc, rng)
            amt = float(rng.uniform(10.0, 95.0))
            fraud_rows.append(
                _make_row(
                    card, m_id, ts, amt, "CNP", "ECOM", False,
                    "NONE" if rng.random() < 0.85 else "FAILED",
                    dev, ip_c, bool(rng.random() < 0.25), "card_testing",
                )
            )
        rem -= burst

    # 2. impossible_travel (CP txn far away within 20-90 mins of an anchor CP txn)
    for _ in range(counts["impossible_travel"]):
        if not cp_normal.empty:
            anchor = cp_normal.iloc[int(rng.integers(0, len(cp_normal)))]
            card_matches = active_cards[active_cards["card_token"] == anchor["card_token"]]
            if not card_matches.empty:
                card = card_matches.iloc[0]
                anchor_ts = anchor["created_at"]
                anchor_city = anchor["merchant_city"]
            else:
                card = active_cards.iloc[int(rng.integers(0, len(active_cards)))]
                anchor_ts = start_date + timedelta(days=int(rng.integers(5, total_days)), hours=14)
                anchor_city = cust_map[card["customer_id"]].home_city
        else:
            card = active_cards.iloc[int(rng.integers(0, len(active_cards)))]
            anchor_ts = start_date + timedelta(days=int(rng.integers(5, total_days)), hours=14)
            anchor_city = cust_map[card["customer_id"]].home_city

        ts = anchor_ts + timedelta(minutes=int(rng.integers(18, 75)))
        if rng.random() < 0.55:
            fc = for_cities[int(rng.integers(0, len(for_cities)))]
            city, country = fc["city"], fc["country"]
        else:
            other_dom = [c for c in dom_cities if c != anchor_city]
            city, country = str(rng.choice(other_dom)), "TR"
        mcc = str(rng.choice(["5732", "5944", "5651", "5812"]))
        m_id = merchant_index.pick_merchant(city, country, False, mcc, rng)
        amt = float(np.clip(rng.lognormal(8.2, 0.8), 400.0, card["credit_limit"] * 0.7))
        fraud_rows.append(
            _make_row(
                card, m_id, ts, amt, "CP",
                str(rng.choice(["CHIP", "MAGSTRIPE", "CONTACTLESS"], p=[0.4, 0.35, 0.25])),
                bool(rng.random() < 0.35), None, None, None, None, "impossible_travel",
            )
        )

    # 3. skimming (MAGSTRIPE in foreign country or distant city, pin_verified=False)
    for _ in range(counts["skimming"]):
        card = active_cards.iloc[int(rng.integers(0, len(active_cards)))]
        ts = start_date + timedelta(
            days=int(rng.integers(5, total_days)),
            hours=int(rng.integers(0, 24)),
            minutes=int(rng.integers(0, 60)),
        )
        if rng.random() < 0.75:
            fc = for_cities[int(rng.integers(0, len(for_cities)))]
            city, country = fc["city"], fc["country"]
        else:
            city, country = str(rng.choice(dom_cities)), "TR"
        mcc = str(rng.choice(["5732", "5944", "5651", "5411"]))
        m_id = merchant_index.pick_merchant(city, country, False, mcc, rng)
        amt = float(np.clip(rng.lognormal(8.4, 0.75), 600.0, card["credit_limit"] * 0.8))
        fraud_rows.append(
            _make_row(
                card, m_id, ts, amt, "CP", "MAGSTRIPE", False, None, None, None, None, "skimming",
            )
        )

    # 4. stolen_card (series of contactless txns without PIN in new city)
    rem = counts["stolen_card"]
    while rem > 0:
        burst = min(rem, int(rng.integers(2, 5)))
        card = active_cards.iloc[int(rng.integers(0, len(active_cards)))]
        cust = cust_map[card["customer_id"]]
        other_dom = [c for c in dom_cities if c != cust.home_city]
        city = str(rng.choice(other_dom)) if rng.random() < 0.7 else cust.home_city
        base_ts = start_date + timedelta(
            days=int(rng.integers(5, total_days)),
            hours=int(rng.integers(8, 23)),
            minutes=int(rng.integers(0, 60)),
        )
        for b in range(burst):
            ts = base_ts + timedelta(minutes=int(rng.integers(4, 25)) * (b + 1))
            mcc = str(rng.choice(["5411", "5541", "5812", "5651", "5912"]))
            m_id = merchant_index.pick_merchant(city, "TR", False, mcc, rng)
            amt = float(rng.uniform(350.0, 1490.0))
            fraud_rows.append(
                _make_row(
                    card, m_id, ts, amt, "CP", "CONTACTLESS", False, None, None, None, None, "stolen_card",
                )
            )
        rem -= burst

    # 5. cnp_fraud (new device, ip mismatch, billing_shipping mismatch, risky MCC, overlapping)
    for _ in range(counts["cnp_fraud"]):
        card = active_cards.iloc[int(rng.integers(0, len(active_cards)))]
        ts = start_date + timedelta(
            days=int(rng.integers(5, total_days)),
            hours=int(rng.integers(0, 24)),
            minutes=int(rng.integers(0, 60)),
        )
        mcc = str(rng.choice(["5732", "5816", "5944", "5999", "4511"]))
        fc = for_cities[int(rng.integers(0, len(for_cities)))]
        if rng.random() < 0.45:
            m_id = merchant_index.pick_merchant(fc["city"], fc["country"], True, mcc, rng)
        else:
            m_id = merchant_index.pick_merchant("Istanbul", "TR", True, mcc, rng)
        amt = float(np.clip(rng.lognormal(8.3, 0.9), 250.0, card["credit_limit"] * 0.85))
        three_ds = str(rng.choice(["NONE", "FAILED", "ATTEMPTED", "SUCCESS"], p=[0.45, 0.25, 0.15, 0.15]))
        ip_c = fc["country"] if rng.random() < 0.78 else "TR"
        bs_match = bool(rng.random() < 0.20)
        fraud_rows.append(
            _make_row(
                card, m_id, ts, amt, "CNP", "ECOM", False, three_ds,
                _new_fraud_device(rng), ip_c, bs_match, "cnp_fraud",
            )
        )

    # 6. capacity_breach (extreme amount_to_income / over available_limit)
    for _ in range(counts["capacity_breach"]):
        card = active_cards.iloc[int(rng.integers(0, len(active_cards)))]
        ts = start_date + timedelta(
            days=int(rng.integers(5, total_days)),
            hours=int(rng.choice([1, 2, 3, 4, 15, 22, 23])),
            minutes=int(rng.integers(0, 60)),
        )
        is_cnp = bool(rng.random() < 0.6)
        mcc = str(rng.choice(["5944", "5732", "4511"]))
        m_id = merchant_index.pick_merchant("Istanbul", "TR", is_cnp, mcc, rng)
        amt = float(card["available_limit"] * rng.uniform(0.95, 1.35))
        fraud_rows.append(
            _make_row(
                card, m_id, ts, amt,
                "CNP" if is_cnp else "CP",
                "ECOM" if is_cnp else str(rng.choice(["MAGSTRIPE", "CHIP"])),
                False,
                "NONE" if is_cnp else None,
                _new_fraud_device(rng) if is_cnp else None,
                for_cities[int(rng.integers(0, len(for_cities)))]["country"] if is_cnp else None,
                False if is_cnp else None,
                "capacity_breach",
            )
        )

    # 7. account_takeover (ATO: sudden high-value CNP burst from new device & foreign IP)
    rem = counts["account_takeover"]
    while rem > 0:
        burst = min(rem, int(rng.integers(2, 4)))
        card = active_cards.iloc[int(rng.integers(0, len(active_cards)))]
        base_ts = start_date + timedelta(
            days=int(rng.integers(15, total_days)),
            hours=int(rng.integers(0, 24)),
            minutes=int(rng.integers(0, 60)),
        )
        dev = _new_fraud_device(rng)
        ip_c = for_cities[int(rng.integers(0, len(for_cities)))]["country"]
        for b in range(burst):
            ts = base_ts + timedelta(minutes=int(rng.integers(5, 45)) * (b + 1))
            mcc = str(rng.choice(["5732", "5944", "5999", "4511"]))
            m_id = merchant_index.pick_merchant("Istanbul", "TR", True, mcc, rng)
            amt = float(np.clip(card["credit_limit"] * rng.uniform(0.25, 0.65), 2_000.0, card["credit_limit"] * 0.9))
            fraud_rows.append(
                _make_row(
                    card, m_id, ts, amt, "CNP", "ECOM", False,
                    "ATTEMPTED" if rng.random() < 0.5 else "NONE",
                    dev, ip_c, False, "account_takeover",
                )
            )
        rem -= burst

    # 8. bust_out (rapid limit drain over 2-4 days)
    rem = counts["bust_out"]
    while rem > 0:
        burst = min(rem, int(rng.integers(3, 6)))
        card = active_cards.iloc[int(rng.integers(0, len(active_cards)))]
        base_ts = start_date + timedelta(days=int(rng.integers(20, max(21, total_days - 5))))
        per_txn = max(1_000.0, (card["available_limit"] * 0.92) / burst)
        for b in range(burst):
            ts = base_ts + timedelta(hours=int(rng.integers(4, 20)) * (b + 1))
            is_cnp = bool(rng.random() < 0.65)
            mcc = str(rng.choice(["5732", "5944", "5722", "5999"]))
            m_id = merchant_index.pick_merchant(cust_map[card["customer_id"]].home_city, "TR", is_cnp, mcc, rng)
            amt = float(per_txn * rng.uniform(0.85, 1.15))
            fraud_rows.append(
                _make_row(
                    card, m_id, ts, amt,
                    "CNP" if is_cnp else "CP",
                    "ECOM" if is_cnp else "CHIP",
                    not is_cnp,
                    "SUCCESS" if is_cnp else None,
                    _new_fraud_device(rng) if is_cnp else None,
                    "TR" if is_cnp else None,
                    True if is_cnp else None,
                    "bust_out",
                )
            )
        rem -= burst

    # 9. merchant_collusion (concentrated fraud at specific collusive merchants)
    for _ in range(counts["merchant_collusion"]):
        card = active_cards.iloc[int(rng.integers(0, len(active_cards)))]
        m_id = str(rng.choice(collusion_merchants))
        m_row = merchant_index.merchants.loc[m_id]
        is_cnp = bool(m_row["is_online"])
        ts = start_date + timedelta(
            days=int(rng.integers(10, total_days)),
            hours=int(rng.integers(0, 24)),
            minutes=int(rng.integers(0, 60)),
        )
        amt = float(np.clip(rng.lognormal(8.6, 0.7), 1_500.0, card["credit_limit"] * 0.75))
        fraud_rows.append(
            _make_row(
                card, m_id, ts, amt,
                "CNP" if is_cnp else "CP",
                "ECOM" if is_cnp else "MANUAL",
                False,
                "NONE" if is_cnp else None,
                _new_fraud_device(rng) if is_cnp else None,
                m_row["country"] if is_cnp else None,
                bool(rng.random() < 0.4) if is_cnp else None,
                "merchant_collusion",
            )
        )

    fraud_df = pd.DataFrame(fraud_rows)
    combined = pd.concat([normal_df, fraud_df], ignore_index=True)
    combined = combined.sort_values("created_at").reset_index(drop=True)
    return combined
