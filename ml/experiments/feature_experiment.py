"""Experiment: how much do session + product-history features add over the 4 serving features?
All extra features are causal (only events strictly before the current one)."""
import sys
sys.path.insert(0, "/work/ml")  # run: docker run --rm -m 11g -v "$PWD:/work" -w /work dpe-ml python ml/experiments/feature_experiment.py
import time
import numpy as np, pandas as pd, lightgbm as lgb
from sklearn.metrics import roc_auc_score, log_loss
import train as T

t0 = time.time()
df = T.add_demand(T.load_events("data/raw/*.csv"))
et = df.event_type.astype(str)
df["is_view"] = (et == "view").astype(np.int32)
df["is_cartev"] = (et == "cart").astype(np.int32)
df["is_buy"] = (et == "purchase").astype(np.int32)

# Product history (df is sorted by product, t): cumulative counts before this event.
g = df.groupby("product_id", sort=False)
df["p_views"] = g.is_view.cumsum() - df.is_view
df["p_carts"] = g.is_cartev.cumsum() - df.is_cartev
df["p_buys"] = g.is_buy.cumsum() - df.is_buy
df["p_buy_rate"] = (df.p_buys + 1) / (df.p_views + 30)          # smoothed
df["p_cart_rate"] = (df.p_carts + 1) / (df.p_views + 10)

# Session so far (sort by session, time).
df = df.sort_values(["user_session", "t"], kind="stable")
s = df.groupby("user_session", sort=False)
df["s_events"] = s.cumcount()
df["s_views"] = s.is_view.cumsum() - df.is_view
df["s_carts"] = s.is_cartev.cumsum() - df.is_cartev
df["s_buys"] = s.is_buy.cumsum() - df.is_buy
df["s_secs"] = (df.t - s.t.transform("min")).dt.total_seconds()
df["s_same_product"] = df.groupby(["user_session", "product_id"], sort=False).cumcount()
print(f"features built in {time.time()-t0:.0f}s")

rows = T.label_events(df)
split = pd.Timestamp("2020-02-01", tz="UTC")
tr = rows.t < split
usual = rows[tr].groupby("product_id").price.median()
rows["rel_price"] = (rows.price / rows.product_id.map(usual)).clip(*T.REL_PRICE_CLIP)
rows = rows[rows.rel_price.notna()]
tr = (rows.t < split).to_numpy()
y = rows.y.to_numpy()

BASE = T.FEATURES
PRODUCT = ["p_buy_rate", "p_cart_rate"]
SESSION = ["s_events", "s_views", "s_carts", "s_buys", "s_secs", "s_same_product"]

def fit(feats):
    X = rows[feats].to_numpy(np.float32)
    mono = [{"rel_price": -1, "log_demand": 1}.get(f, 0) for f in feats]
    params = dict(objective="binary", learning_rate=0.05, num_leaves=63, min_child_samples=200,
                  bagging_fraction=0.8, bagging_freq=1, lambda_l2=1.0, monotone_constraints=mono,
                  monotone_constraints_method="advanced", verbose=-1, seed=7)
    d = lgb.Dataset(X[tr], y[tr], feature_name=feats)
    v = lgb.Dataset(X[~tr], y[~tr], reference=d)
    b = lgb.train(params, d, 800, valid_sets=[v], callbacks=[lgb.early_stopping(50, verbose=False)])
    p = b.predict(X[~tr], num_iteration=b.best_iteration)
    gain = dict(sorted(zip(feats, b.feature_importance("gain")), key=lambda kv: -kv[1]))
    return b, roc_auc_score(y[~tr], p), log_loss(y[~tr], p), gain

results = {}
for name, feats in [("base (4, live today)", BASE), ("+ product history", BASE + PRODUCT),
                    ("+ session", BASE + SESSION), ("+ both", BASE + PRODUCT + SESSION)]:
    b, auc, ll, gain = fit(feats)
    results[name] = (b, feats)
    top = ", ".join(f"{k}" for k in list(gain)[:4])
    print(f"{name:22s} AUC={auc:.4f} logloss={ll:.4f} top={top}")

# Does the richer model change the pricing decision? Revenue argmax for a typical view event.
b, feats = results["+ both"]
grid = np.round(np.arange(0.85, 1.301, 0.01), 2)
med = rows[~tr][feats].median()
for label, over in [("typical view", {}), ("2nd look, has carts", {"s_same_product": 1, "s_carts": 2, "s_events": 8})]:
    X = np.tile(med.to_numpy(np.float32), (len(grid), 1))
    for k, v in over.items():
        X[:, feats.index(k)] = v
    X[:, feats.index("rel_price")] = grid
    p = b.predict(X, num_iteration=b.best_iteration)
    best = grid[np.argmax(grid * p)]
    print(f"{label:22s} p_buy@1.00={p[list(grid).index(1.0)]:.4f} revenue-best ratio={best:.2f}")
print(f"done in {time.time()-t0:.0f}s")
