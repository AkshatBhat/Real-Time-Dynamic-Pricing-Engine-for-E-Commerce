# Local Kubernetes deployment

This runs the whole platform on Docker Desktop's built-in Kubernetes, all in namespace `dpe`:
- Kafka + ZooKeeper, Redis, and Oracle (a StatefulSet with a persistent volume)
- the C++ inference sidecar (2 replicas)
- the pricing engine and event producer
- the API server (2 replicas)
- the Next.js dashboard

The same manifests are the starting point for EKS later. Mostly the image registry, storage class, Service types and secrets change.

## Layout

```text
deploy/k8s/
  kustomization.yaml      config (ConfigMap), local-only secrets, resource list
  infra/                  zookeeper, kafka, redis, oracle (+ oracle-init SQL)
  apps/                   create-topics Job, cpp-inference, pricing-engine, api-server, event-producer, frontend
```

Design notes:
- **One backend image** (`backend/Dockerfile`) contains every Go binary. Each workload picks its `command`. The runtime image includes Oracle Instant Client Basic Lite for `godror`.
- **The C++ sidecar runs 2 replicas behind a headless Service.** gRPC keeps long-lived HTTP/2 connections, so a normal ClusterIP would send every call to one pod. Instead, the Go client dials `dns:///cpp-inference-headless:50051` with the `round_robin` policy. Measured split: 10,031 / 10,032 calls.
- **`pricing-engine` stays at exactly 1 replica.** It reads Kafka partition 0 directly, so a second replica would price each event twice. Scaling it needs a consumer group plus more partitions.
- **`api-server` runs 2 replicas.** It's stateless, and each replica reads `price-updates` for its own WebSocket clients.
- **`enableServiceLinks: false`** is set everywhere. Kubernetes would otherwise inject `KAFKA_PORT=tcp://...`, which breaks the Confluent images.
- **Credentials are local test values** (the same ones as `docker-compose.yml`), set via `secretGenerator`. Replace them with a secret manager before any real deployment.
- **`infra/oracle-init/` is a copy of `oracle-db-scripts/`.** Kustomize can't load files outside its folder. Keep the two in sync.

## Run it

Prerequisite: Docker Desktop → Settings → Kubernetes → enabled. Stop the docker-compose stack first (`docker compose --profile inference stop`) so ports 8080 and 3000 are free.

```bash
# 1. Build images
docker build -f backend/Dockerfile -t dpe-backend:local .
docker build -t dpe-frontend:local frontend
docker build -f cpp-inference/Dockerfile -t dpe-cpp-inference:local .

# 2. Docker Desktop's cluster has its own image store: copy images in
./tools/k8s_load_images.sh

# 3. Deploy
kubectl apply -k deploy/k8s
kubectl -n dpe get pods -w
```

The API is at <http://localhost:8080/price/PA> and the dashboard is at <http://localhost:3000>. Both use LoadBalancer Services, which Docker Desktop maps to localhost.

Note: each image is stored twice (once in Docker, once in the cluster), so this needs several GB of free disk.

Tear down with `kubectl delete namespace dpe`. That also deletes the Oracle volume.

## Load test inside the cluster

```bash
kubectl -n dpe run burst --image=dpe-backend:local --restart=Never --env=KAFKA_BROKERS=kafka:9092 --command -- event-burst -n 20000
kubectl -n dpe run lt --image=dpe-backend:local --restart=Never --command -- api-loadtest -url http://api-server:8080/price/PA -c 1000 -d 30s -think 1s
kubectl -n dpe logs lt
```

## Measured on Docker Desktop Kubernetes (MacBook Apple Silicon, 2026-12-12)

| Test | Result |
|---|---|
| 20,000-event burst, `active` C++ model mode | ~1,050 events/s end to end (≈90M/day capacity). C++ calls split 10,031 / 10,032 across 2 pods. 3 calls timed out (20 ms limit) and were priced by `formula_fallback`: 2 during the first second after startup, 1 later. |
| API, 1,000 simulated users at 1 req/s, 30 s (2 api-server pods) | 30,000 requests, 0 errors, p50 2.7 ms, p95 49.7 ms, **p99 133 ms** |
| API, 1,000 users nonstop, 20 s | **21,700 req/s**, 0 errors, p50 32 ms, p95 139 ms, p99 215 ms |

Not included yet: a HorizontalPodAutoscaler (it needs metrics-server), an Ingress, and NetworkPolicies.
