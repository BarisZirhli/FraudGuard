"""Normal transaction time-series & legitimate anomaly generator."""

from __future__ import annotations

from collections import defaultdict
from datetime import datetime, timedelta
from typing import Any
import uuid

import numpy as np
import pandas as pd


class MerchantIndex:
    """Fast O(1) lookup index for merchants and their terminals."""

    def __init__(self, merchants_df: pd.DataFrame, terminals_df: pd.DataFrame) -> None:
        self.merchants = merchants_df.set_index("merchant_id", drop=False)
        self.merchant_info: dict[str, tuple[str, str, float, float, bool, str]] = {
            row.merchant_id: (row.country, row.city, float(row.lat), float(row.lon), bool(row.is_online), row.mcc)
            for row in merchants_df.itertuples(index=False)
        }
        self.terms_by_merchant: dict[str, list[tuple[str, str]]] = defaultdict(list)
        for row in terminals_df.itertuples(index=False):
            self.terms_by_merchant[row.merchant_id].append((row.terminal_id, row.type))

        self.by_city_online_mcc: dict[tuple[str, bool, str], list[str]] = defaultdict(list)
        self.by_country_online_mcc: dict[tuple[str, bool, str], list[str]] = defaultdict(list)
        self.by_country_online: dict[tuple[str, bool], list[str]] = defaultdict(list)
        self.online_merchants: list[str] = []
        self.physical_merchants: list[str] = []

        for row in merchants_df.itertuples(index=False):
            self.by_city_online_mcc[(row.city, row.is_online, row.mcc)].append(row.merchant_id)
            self.by_country_online_mcc[(row.country, row.is_online, row.mcc)].append(row.merchant_id)
            self.by_country_online[(row.country, row.is_online)].append(row.merchant_id)
            if row.is_online:
                self.online_merchants.append(row.merchant_id)
            else:
                self.physical_merchants.append(row.merchant_id)

    def pick_merchant(
        self,
        city: str,
        country: str,
        is_online: bool,
        mcc: str,
        rng: np.random.Generator,
    ) -> str:
        candidates = self.by_city_online_mcc.get((city, is_online, mcc))
        if not candidates:
            candidates = self.by_country_online_mcc.get((country, is_online, mcc))
        if not candidates:
            candidates = self.by_country_online.get((country, is_online))
        if not candidates:
            candidates = self.online_merchants if is_online else self.physical_merchants
        return candidates[int(rng.integers(0, len(candidates)))]

    def pick_terminal(
        self,
        merchant_id: str,
        rng: np.random.Generator,
        prefer_type: str | None = None,
    ) -> tuple[str, str]:
        terms = self.terms_by_merchant[merchant_id]
        if prefer_type:
            filtered = [t for t in terms if t[1] == prefer_type]
            if filtered:
                return filtered[int(rng.integers(0, len(filtered)))]
        return terms[int(rng.integers(0, len(terms)))]


# Base hourly weights 0..23 (TR local time); peak activity 11:00-21:00
BASE_HOURLY_WEIGHTS = np.array(
    [
        0.012, 0.006, 0.004, 0.003, 0.003, 0.005,
        0.015, 0.030, 0.048, 0.058, 0.064, 0.068,
        0.072, 0.070, 0.068, 0.066, 0.068, 0.072,
        0.076, 0.078, 0.072, 0.058, 0.040, 0.024,
    ],
    dtype=float,
)
NIGHT_HOUR_CUTOFF = 6
PAYDAY_DAYS = (1, 2, 3, 15, 16)
PAYDAY_BOOST = 1.35
WEEKEND_BOOST = 1.15

PREFERRED_MCC_PROB = 0.80
RECURRING_SUBSCRIPTION_MCCS = ("5816", "5999")
RECURRING_SUBSCRIPTION_PROB = 0.06
MIN_TXN_AMOUNT_TRY = 15.0
MAX_LIMIT_UTILIZATION_RATIO = 0.85
MIN_INSTALLMENT_AMOUNT_TRY = 1000.0
REFUND_RATE = 0.012
REFUND_DELAY_DAYS_RANGE = (1, 8)  # [1, 7] days


def _build_hour_probs(night_factor: float) -> np.ndarray:
    base = BASE_HOURLY_WEIGHTS.copy()
    base[0:NIGHT_HOUR_CUTOFF] *= night_factor
    base /= base.sum()
    return base


def _currency_map(spec: dict[str, Any]) -> dict[str, tuple[str, float]]:
    cmap: dict[str, tuple[str, float]] = {"TR": ("TRY", 1.0)}
    for fc in spec["foreign_cities"]:
        cmap[fc["country"]] = (fc["currency"], float(fc["rate_to_try"]))
    return cmap


def generate_normal_transactions(
    customers_df: pd.DataFrame,
    cards_df: pd.DataFrame,
    devices_df: pd.DataFrame,
    merchant_index: MerchantIndex,
    spec: dict[str, Any],
    start_date: datetime,
    months: int,
    legit_anomaly_rate: float,
    rng: np.random.Generator,
) -> pd.DataFrame:
    """Generate realistic normal transaction time series + legit anomalies."""
    total_days = months * 30
    personas_cfg = spec["personas"]
    mcc_cfg = spec["mcc_catalog"]
    all_mccs = list(mcc_cfg.keys())
    cmap = _currency_map(spec)

    # Pre-index customer info & devices
    cust_map = {row.customer_id: row for row in customers_df.itertuples(index=False)}
    dev_by_cust: dict[str, list[str]] = defaultdict(list)
    for row in devices_df.itertuples(index=False):
        dev_by_cust[row.customer_id].append(row.device_hash)

    cards_by_cust: dict[str, list[Any]] = defaultdict(list)
    for row in cards_df.itertuples(index=False):
        if row.status == "ACTIVE":
            cards_by_cust[row.customer_id].append(row)

    # Precompute day weights (payday + weekend boost)
    day_offsets = np.arange(total_days)
    day_weights = np.ones(total_days, dtype=float)
    for d in day_offsets:
        dt = start_date + timedelta(days=int(d))
        if dt.day in PAYDAY_DAYS:
            day_weights[d] *= PAYDAY_BOOST
        if dt.weekday() >= 5:
            day_weights[d] *= WEEKEND_BOOST
    day_weights /= day_weights.sum()

    hour_probs_by_persona = {
        p: _build_hour_probs(cfg["night_activity_factor"])
        for p, cfg in personas_cfg.items()
    }

    dom_cities = [c["city"] for c in spec["domestic_cities"]]
    for_cities = spec["foreign_cities"]

    rows: list[dict[str, Any]] = []

    for cust_id, cust_cards in cards_by_cust.items():
        cust = cust_map[cust_id]
        p_cfg = personas_cfg[cust.persona]
        hour_probs = hour_probs_by_persona[cust.persona]

        n_txns = int(rng.poisson(p_cfg["monthly_txn_mean"] * months))
        if n_txns <= 0:
            continue

        # Travel blocks for travelers / high income / occasional domestic trips
        travel_windows: list[tuple[int, int, str, str]] = []
        if rng.random() < p_cfg["travel_prob"] * months * 0.25:
            n_trips = int(rng.integers(1, 4))
            for _ in range(n_trips):
                t_start = int(rng.integers(5, max(6, total_days - 6)))
                t_len = int(rng.integers(2, 6))
                if rng.random() < p_cfg["intl_prob"] * 2.5:
                    fc = for_cities[int(rng.integers(0, len(for_cities)))]
                    travel_windows.append((t_start, t_start + t_len, fc["city"], fc["country"]))
                else:
                    dc = str(rng.choice(dom_cities))
                    travel_windows.append((t_start, t_start + t_len, dc, "TR"))

        chosen_days = rng.choice(day_offsets, size=n_txns, p=day_weights)
        chosen_hours = rng.choice(24, size=n_txns, p=hour_probs)
        chosen_mins = rng.integers(0, 60, size=n_txns)
        chosen_secs = rng.integers(0, 60, size=n_txns)

        pref_mccs = p_cfg["preferred_mccs"]
        cust_devs = dev_by_cust.get(cust_id, [])

        for idx in range(n_txns):
            card = cust_cards[int(rng.integers(0, len(cust_cards)))]
            d_off = int(chosen_days[idx])
            ts = start_date + timedelta(
                days=d_off,
                hours=int(chosen_hours[idx]),
                minutes=int(chosen_mins[idx]),
                seconds=int(chosen_secs[idx]),
            )

            # Determine location (home vs travel window)
            loc_city = cust.home_city
            loc_country = "TR"
            for tw_s, tw_e, tw_city, tw_country in travel_windows:
                if tw_s <= d_off <= tw_e:
                    loc_city = tw_city
                    loc_country = tw_country
                    break

            # Pick MCC (80% preferred, 20% any)
            if rng.random() < PREFERRED_MCC_PROB:
                mcc = pref_mccs[int(rng.integers(0, len(pref_mccs)))]
            else:
                mcc = all_mccs[int(rng.integers(0, len(all_mccs)))]
            m_info = mcc_cfg[mcc]

            # Channel: CNP vs CP
            cnp_prob = 0.5 * p_cfg["cnp_ratio"] + 0.5 * m_info["online_prob"]
            if not card.ecom_enabled:
                cnp_prob = 0.0
            is_cnp = bool(rng.random() < cnp_prob)
            channel = "CNP" if is_cnp else "CP"

            # Foreign online shopping for intl-enabled cards
            if is_cnp and card.intl_enabled and loc_country == "TR":
                if rng.random() < p_cfg["intl_prob"] * 0.5:
                    fc = for_cities[int(rng.integers(0, len(for_cities)))]
                    loc_city = fc["city"]
                    loc_country = fc["country"]
            elif not is_cnp and loc_country != "TR" and not card.intl_enabled:
                loc_city = cust.home_city
                loc_country = "TR"

            merchant_id = merchant_index.pick_merchant(
                city=loc_city,
                country=loc_country,
                is_online=is_cnp,
                mcc=mcc,
                rng=rng,
            )
            m_country, m_city, m_lat, m_lon, _, m_mcc = merchant_index.merchant_info[merchant_id]
            term_id, term_type = merchant_index.pick_terminal(merchant_id, rng)

            # Transaction type
            if term_type == "ATM" or m_mcc == "6011":
                txn_type = "CASH_WITHDRAWAL"
            elif is_cnp and m_mcc in RECURRING_SUBSCRIPTION_MCCS and rng.random() < RECURRING_SUBSCRIPTION_PROB:
                txn_type = "RECURRING"
            else:
                txn_type = "PURCHASE"

            # Amount
            amount_try = float(
                np.exp(rng.normal(m_info["mu"], m_info["sigma"])) * p_cfg["amount_multiplier"]
            )
            amount_try = float(
                np.round(np.clip(amount_try, MIN_TXN_AMOUNT_TRY, card.credit_limit * MAX_LIMIT_UTILIZATION_RATIO), 2)
            )

            currency, rate = cmap.get(m_country, ("TRY", 1.0))
            amount = float(np.round(amount_try / rate, 2))

            # Installments
            installment_count = 1
            if (
                txn_type == "PURCHASE"
                and currency == "TRY"
                and amount_try >= MIN_INSTALLMENT_AMOUNT_TRY
                and rng.random() < m_info["installment_prob"]
            ):
                r_inst = rng.random()
                if r_inst < 0.20:
                    installment_count = 2
                elif r_inst < 0.55:
                    installment_count = 3
                elif r_inst < 0.80:
                    installment_count = 6
                elif r_inst < 0.92:
                    installment_count = 9
                else:
                    installment_count = 12

            # Entry mode, PIN, 3DS, Device
            if is_cnp:
                entry_mode = "ECOM"
                pin_verified = False
                three_ds_result = "NONE" if txn_type == "RECURRING" else ("SUCCESS" if rng.random() < 0.88 else "NONE")
                device_hash = (
                    cust_devs[int(rng.integers(0, len(cust_devs)))] if cust_devs else None
                )
                ip_country = "TR" if rng.random() < 0.97 else m_country
                billing_shipping_match = bool(rng.random() < 0.96)
            else:
                if txn_type == "CASH_WITHDRAWAL":
                    entry_mode = "CHIP"
                    pin_verified = True
                else:
                    r_em = rng.random()
                    if r_em < 0.55:
                        entry_mode = "CHIP"
                        pin_verified = bool(rng.random() < 0.96)
                    elif r_em < 0.98:
                        entry_mode = "CONTACTLESS"
                        pin_verified = bool(amount_try > 1500.0)
                    else:
                        entry_mode = "MAGSTRIPE"
                        pin_verified = bool(rng.random() < 0.50)
                three_ds_result = None
                device_hash = None
                ip_country = None
                billing_shipping_match = None

            row_dict = {
                "transaction_id": str(uuid.UUID(bytes=rng.bytes(16))),
                "card_token": card.card_token,
                "customer_id": cust_id,
                "merchant_id": merchant_id,
                "terminal_id": term_id,
                "mcc": m_mcc,
                "device_hash": device_hash,
                "amount": amount,
                "currency": currency,
                "amount_try": amount_try,
                "txn_type": txn_type,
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
                "is_fraud_ground_truth": False,
                "fraud_type": None,
                "is_legit_anomaly": False,
            }
            rows.append(row_dict)

            # Paired REFUND 1-7 days after a PURCHASE (~1.2% rate)
            if txn_type == "PURCHASE" and rng.random() < 0.012:
                refund_ts = ts + timedelta(days=int(rng.integers(1, 8)), minutes=int(rng.integers(10, 600)))
                refund_row = dict(row_dict)
                refund_row["transaction_id"] = str(uuid.UUID(bytes=rng.bytes(16)))
                refund_row["txn_type"] = "REFUND"
                refund_row["installment_count"] = 1
                refund_row["created_at"] = refund_ts
                rows.append(refund_row)

    # Inject Step 8: Legitimate Anomalies (wedding, holiday_travel, appliance_renewal, campaign)
    n_legit_anomalies = max(4, int(len(rows) * legit_anomaly_rate))
    active_cards = cards_df[cards_df["status"] == "ACTIVE"]
    if not active_cards.empty:
        anomaly_kinds = ["wedding", "holiday_travel", "appliance_renewal", "campaign_shopping"]
        for i in range(n_legit_anomalies):
            kind = anomaly_kinds[i % len(anomaly_kinds)]
            card = active_cards.iloc[int(rng.integers(0, len(active_cards)))]
            cust = cust_map[card["customer_id"]]
            cust_devs = dev_by_cust.get(cust.customer_id, [])
            d_off = int(rng.integers(10, max(11, total_days - 5)))
            base_ts = start_date + timedelta(
                days=d_off,
                hours=int(rng.integers(10, 20)),
                minutes=int(rng.integers(0, 60)),
            )

            if kind == "wedding":
                mcc = str(rng.choice(["5944", "5722", "7011"]))
                is_cnp = False
                loc_city, loc_country = cust.home_city, "TR"
                amount_try = float(np.round(min(card["credit_limit"] * 0.85, cust.monthly_income * rng.uniform(1.8, 3.5)), 2))
                installment_count = int(rng.choice([6, 9, 12]))
            elif kind == "holiday_travel":
                mcc = str(rng.choice(["4511", "7011", "5812"]))
                is_cnp = False
                if card["intl_enabled"] and rng.random() < 0.4:
                    fc = for_cities[int(rng.integers(0, len(for_cities)))]
                    loc_city, loc_country = fc["city"], fc["country"]
                else:
                    loc_city = str(rng.choice(["Antalya", "Izmir", "Istanbul"]))
                    loc_country = "TR"
                amount_try = float(np.round(min(card["credit_limit"] * 0.70, rng.uniform(8_000, 35_000)), 2))
                installment_count = 3
            elif kind == "appliance_renewal":
                mcc = str(rng.choice(["5722", "5732"]))
                is_cnp = False
                loc_city, loc_country = cust.home_city, "TR"
                amount_try = float(np.round(min(card["credit_limit"] * 0.80, rng.uniform(15_000, 65_000)), 2))
                installment_count = int(rng.choice([6, 9, 12]))
            else:  # campaign_shopping
                mcc = str(rng.choice(["5999", "5651", "5732"]))
                is_cnp = True
                loc_city, loc_country = cust.home_city, "TR"
                amount_try = float(np.round(min(card["credit_limit"] * 0.45, rng.uniform(3_000, 18_000)), 2))
                installment_count = 3

            merchant_id = merchant_index.pick_merchant(loc_city, loc_country, is_cnp, mcc, rng)
            m_country, m_city, m_lat, m_lon, _, m_mcc = merchant_index.merchant_info[merchant_id]
            term_id, _ = merchant_index.pick_terminal(merchant_id, rng)
            currency, rate = cmap.get(m_country, ("TRY", 1.0))
            amount = float(np.round(amount_try / rate, 2))

            rows.append(
                {
                    "transaction_id": str(uuid.UUID(bytes=rng.bytes(16))),
                    "card_token": card["card_token"],
                    "customer_id": cust.customer_id,
                    "merchant_id": merchant_id,
                    "terminal_id": term_id,
                    "mcc": m_mcc,
                    "device_hash": (cust_devs[0] if (is_cnp and cust_devs) else None),
                    "amount": amount,
                    "currency": currency,
                    "amount_try": max(500.0, amount_try),
                    "txn_type": "PURCHASE",
                    "channel": "CNP" if is_cnp else "CP",
                    "entry_mode": "ECOM" if is_cnp else "CHIP",
                    "pin_verified": not is_cnp,
                    "three_ds_result": "SUCCESS" if is_cnp else None,
                    "merchant_country": m_country,
                    "merchant_city": m_city,
                    "lat": m_lat,
                    "lon": m_lon,
                    "ip_country": "TR" if is_cnp else None,
                    "billing_shipping_match": True if is_cnp else None,
                    "installment_count": installment_count,
                    "created_at": base_ts,
                    "is_fraud_ground_truth": False,
                    "fraud_type": None,
                    "is_legit_anomaly": True,
                }
            )

    df = pd.DataFrame(rows)
    return df
