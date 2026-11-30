"""Live FX rate fetcher using a public API with graceful fallback."""

from __future__ import annotations

import logging
from typing import Any

import requests

logger = logging.getLogger(__name__)

PUBLIC_FX_API_URL = "https://open.er-api.com/v6/latest/{base}"


def fetch_live_fx_rates(
    base_currency: str = "TRY",
    fallback_rates: dict[str, float] | None = None,
    timeout: float = 5.0,
) -> tuple[dict[str, float], str]:
    """Fetch live FX rates relative to base_currency (rate_to_try) from public API.

    Returns a tuple of (rates_to_try_dict, source_name).
    Falls back to `fallback_rates` if the API is unreachable or returns invalid data.
    """
    rates: dict[str, float] = dict(fallback_rates or {})
    rates[base_currency] = 1.0

    url = PUBLIC_FX_API_URL.format(base=base_currency)
    try:
        resp = requests.get(url, timeout=timeout)
        resp.raise_for_status()
        payload = resp.json()
        if payload.get("result") != "success" or not isinstance(payload.get("rates"), dict):
            raise ValueError(f"Unexpected FX API payload: {payload.get('result')}")

        api_rates = payload["rates"]
        for curr, per_base in api_rates.items():
            if isinstance(per_base, (int, float)) and per_base > 0:
                rates[curr] = round(1.0 / float(per_base), 4)
        rates[base_currency] = 1.0
        return rates, "open.er-api.com"
    except (requests.RequestException, ValueError, KeyError, ZeroDivisionError) as exc:
        logger.warning("Live FX fetch failed (%s); using fallback rates.", exc)
        return rates, "fallback"


def apply_live_fx_rates_to_spec(
    spec: dict[str, Any],
    use_live_fx: bool = True,
    timeout: float = 5.0,
) -> tuple[dict[str, Any], str, dict[str, float]]:
    """Update `foreign_cities` in spec with live FX rates if enabled."""
    foreign_cities = spec.get("foreign_cities", [])
    fallback_rates = {
        fc["currency"]: float(fc["rate_to_try"])
        for fc in foreign_cities
        if "currency" in fc and "rate_to_try" in fc
    }

    if not use_live_fx:
        fallback_rates["TRY"] = 1.0
        return spec, "static", fallback_rates

    live_rates, source = fetch_live_fx_rates(
        base_currency="TRY",
        fallback_rates=fallback_rates,
        timeout=timeout,
    )

    updated_spec = dict(spec)
    updated_cities = []
    used_rates: dict[str, float] = {"TRY": 1.0}
    for fc in foreign_cities:
        fc_copy = dict(fc)
        curr = fc_copy["currency"]
        if curr in live_rates:
            fc_copy["rate_to_try"] = live_rates[curr]
            used_rates[curr] = live_rates[curr]
        updated_cities.append(fc_copy)

    updated_spec["foreign_cities"] = updated_cities
    return updated_spec, source, used_rates
