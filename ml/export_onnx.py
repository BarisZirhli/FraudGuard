"""Export FraudGuard joblib models to ONNX format and verify inference parity."""

from __future__ import annotations

import json
from pathlib import Path

import joblib
import numpy as np
import onnxruntime as ort
from onnxmltools import convert_xgboost
from onnxmltools.convert.common.data_types import FloatTensorType as OnnxMlFloatTensorType
from skl2onnx import convert_sklearn
from skl2onnx.common.data_types import FloatTensorType as SklFloatTensorType


MODELS_DIR = Path(__file__).resolve().parent / "models"
ONNX_DIR = MODELS_DIR / "onnx"
METADATA_PATH = MODELS_DIR / "metadata_v1.json"


def export_supervised_xgb(n_features: int) -> Path:
    model = joblib.load(MODELS_DIR / "fraud_supervised_v1.joblib")
    model.get_booster().feature_names = [f"f{i}" for i in range(n_features)]
    initial_type = [("float_input", OnnxMlFloatTensorType([None, n_features]))]
    onnx_model = convert_xgboost(model, initial_types=initial_type, target_opset=15)
    out_path = ONNX_DIR / "fraud_supervised_v1.onnx"
    out_path.write_bytes(onnx_model.SerializeToString())
    return out_path


def export_iforest(n_features: int) -> Path:
    model = joblib.load(MODELS_DIR / "fraud_iforest_v1.joblib")
    initial_type = [("float_input", SklFloatTensorType([None, n_features]))]
    onnx_model = convert_sklearn(
        model,
        initial_types=initial_type,
        target_opset={"": 15, "ai.onnx.ml": 3},
    )
    out_path = ONNX_DIR / "fraud_iforest_v1.onnx"
    out_path.write_bytes(onnx_model.SerializeToString())
    return out_path


def export_calibrator() -> Path:
    import onnx
    from onnx import TensorProto, helper, numpy_helper

    model = joblib.load(MODELS_DIR / "fraud_calibrator_v1.joblib")
    xs = np.asarray(model.X_thresholds_, dtype=np.float32)
    ys = np.asarray(model.y_thresholds_, dtype=np.float32)

    # Piecewise linear interpolation in ONNX:
    # Clamp x to [xs[0], xs[-1]], then for each segment i in [0, N-2],
    # compute slope * (x - xs[i]) + ys[i] and select the active segment.
    slopes = (ys[1:] - ys[:-1]) / np.maximum(xs[1:] - xs[:-1], 1e-12)
    intercepts = ys[:-1] - slopes * xs[:-1]

    x_in = helper.make_tensor_value_info("float_input", TensorProto.FLOAT, [None, 1])
    y_out = helper.make_tensor_value_info("variable", TensorProto.FLOAT, [None, 1])

    nodes = [
        helper.make_node("Clip", ["float_input", "x_min", "x_max"], ["x_clamped"]),
        helper.make_node("GreaterOrEqual", ["x_clamped", "xs_left"], ["ge_left"]),
        helper.make_node("Less", ["x_clamped", "xs_right"], ["lt_right"]),
        helper.make_node("And", ["ge_left", "lt_right"], ["in_seg"]),
        helper.make_node("Cast", ["in_seg"], ["in_seg_f"], to=TensorProto.FLOAT),
        helper.make_node("Mul", ["x_clamped", "slopes"], ["sx"]),
        helper.make_node("Add", ["sx", "intercepts"], ["seg_vals"]),
        helper.make_node("Mul", ["seg_vals", "in_seg_f"], ["masked_vals"]),
        helper.make_node("ReduceSum", ["masked_vals", "axes"], ["interp_val"], keepdims=1),
        helper.make_node("GreaterOrEqual", ["x_clamped", "x_max"], ["is_max"]),
        helper.make_node("Where", ["is_max", "y_max", "interp_val"], ["variable"]),
    ]

    initializers = [
        numpy_helper.from_array(np.array([1], dtype=np.int64), "axes"),
        numpy_helper.from_array(np.array(xs[0], dtype=np.float32), "x_min"),
        numpy_helper.from_array(np.array(xs[-1], dtype=np.float32), "x_max"),
        numpy_helper.from_array(np.array(ys[-1], dtype=np.float32), "y_max"),
        numpy_helper.from_array(xs[:-1].reshape(1, -1), "xs_left"),
        numpy_helper.from_array(xs[1:].reshape(1, -1), "xs_right"),
        numpy_helper.from_array(slopes.reshape(1, -1), "slopes"),
        numpy_helper.from_array(intercepts.reshape(1, -1), "intercepts"),
    ]

    graph = helper.make_graph(nodes, "isotonic_calibrator", [x_in], [y_out], initializer=initializers)
    onnx_model = helper.make_model(graph, opset_imports=[helper.make_opsetid("", 15)])
    onnx.checker.check_model(onnx_model)

    out_path = ONNX_DIR / "fraud_calibrator_v1.onnx"
    out_path.write_bytes(onnx_model.SerializeToString())
    return out_path


def verify_parity(n_sup: int, n_unsup: int) -> None:
    rng = np.random.default_rng(42)
    x_sup = rng.normal(size=(16, n_sup)).astype(np.float32)
    x_unsup = rng.normal(size=(16, n_unsup)).astype(np.float32)

    xgb_model = joblib.load(MODELS_DIR / "fraud_supervised_v1.joblib")
    xgb_sess = ort.InferenceSession(str(ONNX_DIR / "fraud_supervised_v1.onnx"))
    xgb_ref = xgb_model.predict_proba(x_sup)[:, 1]
    xgb_ort = xgb_sess.run(None, {"float_input": x_sup})[1]
    if isinstance(xgb_ort, list):
        xgb_ort_probs = np.array([row[1] for row in xgb_ort], dtype=np.float32)
    else:
        xgb_ort_probs = np.asarray(xgb_ort)[:, 1]
    print(f"XGBoost max abs diff: {np.max(np.abs(xgb_ref - xgb_ort_probs)):.6e}")

    cal_model = joblib.load(MODELS_DIR / "fraud_calibrator_v1.joblib")
    cal_sess = ort.InferenceSession(str(ONNX_DIR / "fraud_calibrator_v1.onnx"))
    cal_input = xgb_ref.astype(np.float32).reshape(-1, 1)
    cal_ref = cal_model.predict(xgb_ref)
    cal_ort = np.asarray(cal_sess.run(None, {"float_input": cal_input})[0]).reshape(-1)
    print(f"Calibrator max abs diff: {np.max(np.abs(cal_ref - cal_ort)):.6e}")

    ifo_model = joblib.load(MODELS_DIR / "fraud_iforest_v1.joblib")
    ifo_sess = ort.InferenceSession(str(ONNX_DIR / "fraud_iforest_v1.onnx"))
    ifo_ref = ifo_model.decision_function(x_unsup)
    ifo_ort_outputs = ifo_sess.run(None, {"float_input": x_unsup})
    ifo_ort = np.asarray(ifo_ort_outputs[1]).reshape(-1)
    print(f"IsolationForest max abs diff: {np.max(np.abs(ifo_ref - ifo_ort)):.6e}")


def main() -> None:
    ONNX_DIR.mkdir(parents=True, exist_ok=True)
    metadata = json.loads(METADATA_PATH.read_text(encoding="utf-8"))
    n_sup = len(metadata["supervised_features"])
    n_unsup = len(metadata["unsupervised_features"])

    sup_path = ONNX_DIR / "fraud_supervised_v1.onnx"
    if not sup_path.exists():
        sup_path = export_supervised_xgb(n_sup)
    ifo_path = ONNX_DIR / "fraud_iforest_v1.onnx"
    if not ifo_path.exists():
        ifo_path = export_iforest(n_unsup)
    cal_path = export_calibrator()

    print(f"Exported: {sup_path}")
    print(f"Exported: {ifo_path}")
    print(f"Exported: {cal_path}")

    verify_parity(n_sup, n_unsup)


if __name__ == "__main__":
    main()
