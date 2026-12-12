# One image for all Go binaries (pricing-engine, api-server, event-producer,
# create-topics, load-test tools). Each Kubernetes workload picks its command.
#   docker build -f backend/Dockerfile -t dpe-backend:local .

# Build on Debian bullseye (glibc 2.31) so the binaries also run on Oracle Linux 9 (glibc 2.34).
FROM golang:1.24-bullseye AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY backend ./backend
COPY tools ./tools
RUN mkdir -p /out && \
    CGO_ENABLED=1 go build -trimpath -o /out/ \
      ./backend/cmd/pricing-engine ./backend/cmd/api-server ./backend/cmd/event-producer \
      ./backend/cmd/event-burst ./backend/cmd/api-loadtest && \
    go build -trimpath -o /out/create-topics ./tools/create_topics.go

# Runtime: Debian + Oracle Instant Client Basic Lite (free download, provides libclntsh for godror).
FROM debian:bookworm-slim
ARG TARGETARCH
RUN apt-get update && \
    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends ca-certificates curl unzip libaio1 && \
    case "${TARGETARCH:-$(dpkg --print-architecture)}" in \
      arm64) IC=instantclient-basiclite-linux-arm64.zip ;; \
      amd64) IC=instantclient-basiclite-linuxx64.zip ;; \
      *) echo "unsupported arch" >&2; exit 1 ;; \
    esac && \
    curl -fsSL -o /tmp/ic.zip "https://download.oracle.com/otn_software/linux/instantclient/${IC}" && \
    unzip -q /tmp/ic.zip -d /opt/oracle && rm /tmp/ic.zip && \
    ln -s /opt/oracle/instantclient_* /opt/oracle/instantclient && \
    echo /opt/oracle/instantclient > /etc/ld.so.conf.d/oracle-instantclient.conf && ldconfig && \
    apt-get purge -y curl unzip && apt-get autoremove -y && rm -rf /var/lib/apt/lists/*
COPY --from=build /out/ /usr/local/bin/
ENV ORACLE_TIMEZONE=UTC
USER 65534:65534
CMD ["api-server"]
