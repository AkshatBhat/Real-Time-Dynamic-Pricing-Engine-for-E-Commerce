# Pricing model

A LightGBM purchase-probability model, trained on real e-commerce events, exported to ONNX and served by the C++ sidecar (`cpp-inference/`) through ONNX Runtime.

## Data

The training data is the **REES46 "eCommerce Events History in Cosmetics Shop"** dataset from Kaggle: <https://www.kaggle.com/datasets/mkechinov/ecommerce-events-history-in-cosmetics-shop>. The data was collected by the Open CDP project; thanks to the REES46 Marketing Platform.

- 5 monthly CSVs, Oct 2019 to Feb 2020, about 20.6M `view` / `cart` / `remove_from_cart` / `purchase` events, each with a price.
- The dataset may not be redistributed, so it is **not in this repo**. `data/` is git-ignored.
- To get it, download the dataset from Kaggle (you need to be signed in) and put the CSVs in `data/raw/`, for example `data/raw/2019-Oct.csv`.

Why this dataset: its events have the same shape as this project's stream, and prices change over time. 65% of products changed price at least once, and November (Black Friday) has heavy discounting. That gives a real signal for how price affects buying.

## Model

Each training row is a `view` or `cart` event. The label is whether the same user bought the same product later in that session (about 7.7% positive).

| Feature | Meaning | Value at serving time |
|---|---|---|
| `rel_price` | price ÷ the product's usual (median) price | candidate price ÷ catalog base price |
| `log_demand` | log1p of the weighted demand over the trailing 24h (view=1, cart=3, purchase=5) | log1p of the Go engine's demand score |
| `is_cart` | the event was a cart (high intent) | 1 for `cart` / `purchase`, else 0 |
| `hour_utc` | hour of day, UTC | taken from the event timestamp |

Monotone constraints guarantee that a higher price never raises the purchase probability, and that higher demand never lowers it.

The data is split by time: train on Oct–Jan, test on Feb 2020.

| Metric (Feb 2020 test set, 2.96M rows) | Value |
|---|---|
| ROC AUC | 0.718 |
| Log loss | 0.2354 (constant-rate baseline 0.2575) |
| ONNX vs LightGBM max probability difference | 1.5e-7 |

## Pricing policy (C++)

For each event, the sidecar scores 46 candidate prices from 0.85× to 1.30× the base price in a single ONNX Runtime batch. It then returns the price with the highest **expected revenue**, which is price × P(purchase). Guardrails keep every price inside that band.

### Known limitation

Prices in this dataset were not randomized. Big discounts coincided with high-traffic periods such as Black Friday, so the model partly confuses "a sale was on" with "the price was lower". As a result, the revenue-maximizing price usually lands 10–15% below base. Proper price elasticity would need randomized price tests (A/B or bandit), or causal methods that control for promotions. Treat this as a demand-aware pricing demo, not a production elasticity estimate.

## Tested but not shipped: richer features

`ml/experiments/feature_experiment.py` adds causal (past-only) features that the live engine doesn't track today:
- **Product history:** the product's smoothed purchase rate and cart rate so far.
- **Shopper session:** events, views, carts and buys so far in the session, seconds since the session started, and how many times this product was already seen in the session.

| Features | Test AUC | Log loss |
|---|---|---|
| Base 4 (live today) | 0.718 | 0.2354 |
| + product history | 0.739 | 0.2325 |
| + session | 0.783 | 0.2210 |
| + both | **0.789** | 0.2197 |

They weren't shipped, for two reasons:
1. **Pricing gets less stable, not better.** With session features the price effect looks weaker, and the revenue-maximizing price jumps to about 1.28× base, close to the guardrail. AUC measures who will buy, not how price changes buying. Price response is still limited by promotion confounding.
2. **The simulated event producer has no real sessions** (random users), so these features would be noise in the live demo.

Shipping them would mean the Go engine tracks per-session and per-product counters in Redis, plus new proto fields. It's worth doing only together with real or replayed session traffic.

## Reproduce

Nothing is installed on the host. Training runs in Docker:

```bash
docker build -t dpe-ml ml
docker run --rm -m 11g -v "$PWD:/work" -w /work dpe-ml python ml/train.py
```

This writes `cpp-inference/model/pricing_model.onnx`, `model_meta.json` (metrics, data source, price-response table) and `parity_vectors.csv`. The C++ parity test uses the CSV. A full run over 5 months takes about 1.5 minutes on a MacBook.
