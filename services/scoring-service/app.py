"""FraudGuard Scoring Service — ONNX Runtime inference.

Hot path (/score): runs only supervised XGBoost + Isotonic calibrator for low latency.
Async/shadow path (/anomaly): runs IsolationForest for zero-day / drift monitoring.
"""

from __future__ import annotations

import json
import os
import time
from concurrent import futures
from pathlib import Path
from typing import Dict, List, Optional

import grpc
import numpy as np
import onnxruntime as ort
from fastapi import FastAPI, HTTPException
from fastapi.responses import PlainTextResponse
from pydantic import BaseModel, Field

from pb import fraudguard_pb2, fraudguard_pb2_grpc


MODEL_DIR = Path(os.getenv("MODEL_DIR", "/app/models"))
ONNX_DIR = MODEL_DIR / "onnx"
METADATA_PATH = MODEL_DIR / "metadata_v1.json"
ENABLE_ANOMALY_MODEL = os.getenv("ENABLE_ANOMALY_MODEL", "true").lower() == "true"
SERVICE_START_TIME = time.monotonic()

app = FastAPI(title="FraudGuard Scoring Service", version="1.1.0")


class ScoreRequest(BaseModel):
    transaction_id: str
    features: Dict[str, float] = Field(default_factory=dict)


class ScoreResponse(BaseModel):
    transaction_id: str
    supervised_raw: float
    supervised_calibrated: float
    tier: str


class AnomalyResponse(BaseModel):
    transaction_id: str
    iforest_raw: float
    unsupervised_score: float


class ModelRegistry:
    def __init__(self) -> None:
        self.metadata = json.loads(METADATA_PATH.read_text(encoding="utf-8"))
        self.sup_features: List[str] = self.metadata["supervised_features"]
        self.unsup_features: List[str] = self.metadata["unsupervised_features"]
        self.thresholds: Dict[str, float] = self.metadata["l0_l5_thresholds"]

        self.sup_sess = ort.InferenceSession(str(ONNX_DIR / "fraud_supervised_v1.onnx"))
        self.cal_sess = ort.InferenceSession(str(ONNX_DIR / "fraud_calibrator_v1.onnx"))
        self.ifo_sess: Optional[ort.InferenceSession] = (
            ort.InferenceSession(str(ONNX_DIR / "fraud_iforest_v1.onnx"))
            if ENABLE_ANOMALY_MODEL
            else None
        )

    def _vectorize(self, feature_names: List[str], payload: Dict[str, float]) -> np.ndarray:
        vec = [float(payload.get(name, 0.0)) for name in feature_names]
        return np.asarray([vec], dtype=np.float32)

    def _map_tier(self, score: float) -> str:
        if score >= self.thresholds["L5"]:
            return "L5_DECLINE_BLOCK"
        if score >= self.thresholds["L4"]:
            return "L4_AUDIT_CALL"
        if score >= self.thresholds["L3"]:
            return "L3_SMS_OTP"
        if score >= self.thresholds["L2"]:
            return "L2_PUSH"
        if score >= self.thresholds["L1"]:
            return "L1_MONITOR"
        return "L0_APPROVE"

    def score_hot_path(self, payload: Dict[str, float]) -> dict:
        x_sup = self._vectorize(self.sup_features, payload)
        sup_out = self.sup_sess.run(None, {"float_input": x_sup})[1]
        if isinstance(sup_out, list):
            sup_raw = float(sup_out[0][1])
        else:
            sup_raw = float(np.asarray(sup_out)[0, 1])

        cal_in = np.asarray([[sup_raw]], dtype=np.float32)
        sup_cal = float(np.asarray(self.cal_sess.run(None, {"float_input": cal_in})[0]).reshape(-1)[0])
        sup_cal = float(np.clip(sup_cal, 0.0, 1.0))

        return {
            "supervised_raw": round(sup_raw, 6),
            "supervised_calibrated": round(sup_cal, 6),
            "tier": self._map_tier(sup_cal),
        }

    def score_anomaly(self, payload: Dict[str, float]) -> dict:
        if self.ifo_sess is None:
            raise RuntimeError("IsolationForest anomaly model is disabled")
        x_unsup = self._vectorize(self.unsup_features, payload)
        ifo_raw = float(np.asarray(self.ifo_sess.run(None, {"float_input": x_unsup})[1]).reshape(-1)[0])
        unsup_score = float(1.0 / (1.0 + np.exp(ifo_raw * 5.0)))
        return {
            "iforest_raw": round(ifo_raw, 6),
            "unsupervised_score": round(unsup_score, 6),
        }


registry: ModelRegistry | None = None
grpc_server: grpc.Server | None = None
GRPC_PORT = os.getenv("GRPC_PORT", "9089")


class ScoringServiceServicer(fraudguard_pb2_grpc.ScoringServiceServicer):
    def ScoreTransaction(self, request, context):
        if registry is None:
            context.abort(grpc.StatusCode.UNAVAILABLE, "Models not loaded")
        features = dict(request.features)
        result = registry.score_hot_path(features)
        return fraudguard_pb2.ScoreResponse(
            transaction_id=request.transaction_id,
            supervised_raw=result["supervised_raw"],
            supervised_calibrated=result["supervised_calibrated"],
            unsupervised_score=0.0,
            hybrid_score=result["supervised_calibrated"],
            tier=result["tier"],
        )


@app.on_event("startup")
def load_models() -> None:
    global registry, grpc_server
    registry = ModelRegistry()
    grpc_server = grpc.server(futures.ThreadPoolExecutor(max_workers=8))
    fraudguard_pb2_grpc.add_ScoringServiceServicer_to_server(
        ScoringServiceServicer(), grpc_server
    )
    grpc_server.add_insecure_port(f"[::]:{GRPC_PORT}")
    grpc_server.start()


@app.on_event("shutdown")
def stop_grpc() -> None:
    if grpc_server is not None:
        grpc_server.stop(grace=5)


@app.get("/health")
def health() -> dict:
    if registry is None:
        raise HTTPException(status_code=503, detail="Models not loaded")
    models = ["fraud_supervised_v1.onnx", "fraud_calibrator_v1.onnx"]
    if registry.ifo_sess is not None:
        models.append("fraud_iforest_v1.onnx")
    return {
        "status": "ok",
        "service": "scoring-service",
        "models": models,
    }


@app.get("/metrics", response_class=PlainTextResponse)
def metrics() -> PlainTextResponse:
    uptime = time.monotonic() - SERVICE_START_TIME
    models_loaded = 1 if registry is not None else 0
    body = (
        "# HELP fraudguard_service_up Whether the service is up (1 = up).\n"
        "# TYPE fraudguard_service_up gauge\n"
        'fraudguard_service_up{service="scoring-service"} 1\n'
        "# HELP fraudguard_service_uptime_seconds Service uptime in seconds.\n"
        "# TYPE fraudguard_service_uptime_seconds gauge\n"
        f'fraudguard_service_uptime_seconds{{service="scoring-service"}} {uptime:.3f}\n'
        "# HELP fraudguard_scoring_models_loaded Whether ONNX models are loaded (1 = loaded).\n"
        "# TYPE fraudguard_scoring_models_loaded gauge\n"
        f'fraudguard_scoring_models_loaded{{service="scoring-service"}} {models_loaded}\n'
    )
    return PlainTextResponse(
        content=body,
        media_type="text/plain; version=0.0.4; charset=utf-8",
    )


@app.post("/score", response_model=ScoreResponse)
def score_transaction(req: ScoreRequest) -> ScoreResponse:
    if registry is None:
        raise HTTPException(status_code=503, detail="Models not loaded")
    result = registry.score_hot_path(req.features)
    return ScoreResponse(transaction_id=req.transaction_id, **result)


@app.post("/anomaly", response_model=AnomalyResponse)
def detect_anomaly(req: ScoreRequest) -> AnomalyResponse:
    if registry is None:
        raise HTTPException(status_code=503, detail="Models not loaded")
    if registry.ifo_sess is None:
        raise HTTPException(status_code=503, detail="Anomaly model disabled")
    result = registry.score_anomaly(req.features)
    return AnomalyResponse(transaction_id=req.transaction_id, **result)
