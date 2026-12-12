"""Train the purchase-probability model served by the C++ inference sidecar.

Data: REES46 "eCommerce Events History in Cosmetics Shop" (Kaggle), five months
Oct 2019 - Feb 2020 (data/raw/*.csv, ~20.6M events). Not committed; see ml/README.md for how to download it.
Train on Oct-Jan, test on Feb 2020 (time split, no shuffling).

Each training row is a `view` or `cart` event. The label is 1 if the same user
bought the same product later in the same session.

Features (order matters, the C++ side builds the same vector):
  0 rel_price     price / the product's own median price (train split), i.e. how
                  far the product is from its usual price. 65% of products changed
                  price at least once (e.g. Black Friday), so this carries a real
                  own-price elasticity signal. At serving: candidate / base price.
  1 log_demand    log1p(product's weighted demand over the trailing 24h),
                  weights view=1, cart=3, purchase=5 (same as the Go engine).
  2 is_cart       1 for cart events, 0 for views.
  3 hour_utc      hour of day (UTC) of the event.

Monotone constraints: higher relative price never raises purchase probability;
higher demand never lowers it. This keeps the price search in C++ well-behaved.

Run (inside the training image, nothing installed on the host):
  docker build -t dpe-ml ml
  docker run --rm -v "$PWD:/work" -w /work dpe-ml python ml/train.py
"""

from __future__ import annotations

import argparse
import glob
import json
import time
from datetime import datetime, timezone
from pathlib import Path

import lightgbm as lgb
import numpy as np
import onnxruntime as ort
import pandas as pd
from onnxmltools import convert_lightgbm
from onnxmltools.convert.common.data_types import FloatTensorType
from sklearn.metrics import log_loss, roc_auc_score

FEATURES = ["rel_price", "log_demand", "is_cart", "hour_utc"]
MONOTONE = [-1, 1, 0, 0]
EVENT_WEIGHTS = {"view": 1.0, "cart": 3.0, "purchase": 5.0}
REL_PRICE_CLIP = (0.2, 5.0)


def load_events(pattern: str) -> pd.DataFrame:
    parts = []
    for path in sorted(glob.glob(pattern)):
        part = pd.read_csv(
            path,
            usecols=["event_time", "event_type", "product_id", "price", "user_session"],
            dtype={"event_type": "category", "product_id": "int64", "price": "float64",
                   "user_session": "string[pyarrow]"},
        )
        parts.append(part[part.price > 0])
        print(f"loaded {path}: {len(part):,} rows")
    if not parts:
        raise SystemExit(f"no files match {pattern}")
    df = pd.concat(parts, ignore_index=True)
    df["event_type"] = df.event_type.astype("category")
    df["user_session"] = pd.factorize(df.user_session)[0].astype(np.int32)
    df["t"] = pd.to_datetime(df.event_time.str.replace(" UTC", "", regex=False), utc=True)
    return df.drop(columns="event_time").sort_values(["product_id", "t"], kind="stable")


def add_demand(df: pd.DataFrame) -> pd.DataFrame:
    df["w"] = df.event_type.astype(str).map(EVENT_WEIGHTS).fillna(0.0)
    rolled = (
        df.set_index("t").groupby("product_id", sort=False)["w"].rolling("24h").sum()
    )
    # df is sorted by (product_id, t), which is exactly the groupby/rolling output order.
    df["demand24"] = rolled.to_numpy()
    df["log_demand"] = np.log1p(df.demand24)
    return df


def label_events(df: pd.DataFrame) -> pd.DataFrame:
    purchases = df[df.event_type == "purchase"][["user_session", "product_id", "t"]]
    first_buy = purchases.groupby(["user_session", "product_id"]).t.min().rename("buy_t")
    rows = df[df.event_type.isin(["view", "cart"])].join(first_buy, on=["user_session", "product_id"])
    rows["y"] = (rows.buy_t.notna() & (rows.buy_t >= rows.t)).astype(np.int8)
    rows["is_cart"] = (rows.event_type == "cart").astype(np.float32)
    rows["hour_utc"] = rows.t.dt.hour.astype(np.float32)
    return rows


def main() -> None:
    ap = argparse.ArgumentParser()
    ap.add_argument("--data", default="data/raw/*.csv", help="CSV glob")
    ap.add_argument("--out", default="cpp-inference/model")
    ap.add_argument("--test-from", default="2020-02-01", help="UTC date where the test split starts")
    args = ap.parse_args()

    t0 = time.time()
    df = add_demand(load_events(args.data))
    rows = label_events(df)
    split = pd.Timestamp(args.test_from, tz="UTC")
    train_mask = rows.t < split

    # Each product's usual price from the train window only (no test leakage).
    usual_price = rows[train_mask].groupby("product_id").price.median()
    rows["rel_price"] = (rows.price / rows.product_id.map(usual_price)).clip(*REL_PRICE_CLIP)
    rows = rows[rows.rel_price.notna()]
    train_mask = rows.t < split

    X = rows[FEATURES].to_numpy(np.float32)
    y = rows.y.to_numpy()
    X_tr, y_tr, X_te, y_te = X[train_mask], y[train_mask], X[~train_mask], y[~train_mask]
    print(f"rows: train={len(y_tr):,} test={len(y_te):,} positive_rate={y.mean():.3%} "
          f"(prep {time.time() - t0:.0f}s)")

    params = dict(
        objective="binary", learning_rate=0.05, num_leaves=31, min_child_samples=200,
        feature_fraction=1.0, bagging_fraction=0.8, bagging_freq=1, lambda_l2=1.0,
        monotone_constraints=MONOTONE, monotone_constraints_method="advanced",
        verbose=-1, seed=7,
    )
    dtrain = lgb.Dataset(X_tr, y_tr, feature_name=FEATURES)
    dvalid = lgb.Dataset(X_te, y_te, reference=dtrain)
    booster = lgb.train(params, dtrain, num_boost_round=600, valid_sets=[dvalid],
                        callbacks=[lgb.early_stopping(50, verbose=False)])

    p_te = booster.predict(X_te, num_iteration=booster.best_iteration)
    base_rate = y_tr.mean()
    metrics = {
        "auc": round(float(roc_auc_score(y_te, p_te)), 4),
        "logloss": round(float(log_loss(y_te, p_te)), 5),
        "logloss_constant_baseline": round(float(log_loss(y_te, np.full_like(p_te, base_rate))), 5),
        "best_iteration": int(booster.best_iteration),
        "train_rows": int(len(y_tr)),
        "test_rows": int(len(y_te)),
        "test_positive_rate": round(float(y_te.mean()), 5),
    }
    print("metrics:", metrics)

    # Price-response sanity check: purchase probability vs relative price at a few demand levels.
    grid = np.round(np.arange(0.8, 1.31, 0.05), 2)
    response = {}
    for demand in (1, 20, 200):
        Xg = np.array([[r, np.log1p(demand), 0.0, 14.0] for r in grid], np.float32)
        pg = booster.predict(Xg, num_iteration=booster.best_iteration)
        response[f"demand_{demand}"] = {f"{r:.2f}": round(float(p), 5) for r, p in zip(grid, pg)}
    print("price response (view, 14:00 UTC):", json.dumps(response, indent=1))

    # Export to ONNX (raw probability tensor, no ZipMap) and check parity with LightGBM.
    out = Path(args.out)
    out.mkdir(parents=True, exist_ok=True)
    onnx_model = convert_lightgbm(
        booster, initial_types=[("features", FloatTensorType([None, len(FEATURES)]))],
        zipmap=False, target_opset=15,
    )
    model_path = out / "pricing_model.onnx"
    model_path.write_bytes(onnx_model.SerializeToString())

    sess = ort.InferenceSession(str(model_path), providers=["CPUExecutionProvider"])
    outputs = [o.name for o in sess.get_outputs()]
    sample = X_te[np.random.default_rng(7).choice(len(X_te), 2000, replace=False)]
    p_lgb = booster.predict(sample, num_iteration=booster.best_iteration)
    p_onnx = sess.run(None, {"features": sample})[1][:, 1]
    max_diff = float(np.max(np.abs(p_lgb - p_onnx)))
    print(f"onnx outputs={outputs} parity max_abs_diff={max_diff:.2e}")
    if max_diff > 1e-5:
        raise SystemExit("ONNX parity check failed")

    version = "lgbm-rees46-" + datetime.now(timezone.utc).strftime("%Y%m%d")
    meta = {
        "model_version": version,
        "features": FEATURES,
        "monotone_constraints": MONOTONE,
        "onnx_input": "features",
        "onnx_probability_output": outputs[1],
        "data": {
            "source": "REES46 eCommerce Events History in Cosmetics Shop (Kaggle, mkechinov)",
            "url": "https://www.kaggle.com/datasets/mkechinov/ecommerce-events-history-in-cosmetics-shop",
            "files": sorted(Path(f).name for f in glob.glob(args.data)),
            "test_split_from_utc": args.test_from,
        },
        "metrics": metrics,
        "onnx_parity_max_abs_diff": max_diff,
        "price_response": response,
    }
    (out / "model_meta.json").write_text(json.dumps(meta, indent=2) + "\n")

    # Fixed vectors for the C++ parity test.
    vectors = [{"features": [float(v) for v in row], "probability": float(p)}
               for row, p in zip(sample[:50], p_onnx[:50])]
    with (out / "parity_vectors.csv").open("w") as fh:  # easy to parse from the C++ test
        fh.write(",".join(FEATURES) + ",probability\n")
        for v in vectors:
            fh.write(",".join(f"{x:.9g}" for x in v["features"]) + f",{v['probability']:.9g}\n")
    print(f"wrote {model_path} ({model_path.stat().st_size / 1024:.0f} KB), model_meta.json, "
          f"parity_vectors.csv in {time.time() - t0:.0f}s")


if __name__ == "__main__":
    main()
