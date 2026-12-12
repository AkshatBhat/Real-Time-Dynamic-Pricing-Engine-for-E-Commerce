# Training image for the pricing model. Nothing is installed on the host.
#   docker build -t dpe-ml ml
#   docker run --rm -v "$PWD:/work" -w /work dpe-ml python ml/train.py
FROM python:3.11-slim

RUN apt-get update && \
    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends libgomp1 && \
    rm -rf /var/lib/apt/lists/*

COPY requirements.txt /tmp/requirements.txt
RUN pip install --no-cache-dir -r /tmp/requirements.txt
