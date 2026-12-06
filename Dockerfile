# Build stage
FROM golang:1.25-bookworm AS builder

# Build dependencies. Everything Loom ships is pure Go (CGO off).
RUN apt-get update && apt-get install -y --no-install-recommends \
    git ca-certificates tzdata openssh-client \
    && rm -rf /var/lib/apt/lists/*

# Set working directory
WORKDIR /build

# Copy go mod files
COPY go.mod ./
COPY go.sum ./

# Download dependencies
RUN go mod download

# Copy source code
COPY . .

# Build the main application (CGO not required; postgres driver is pure Go)
RUN CGO_ENABLED=0 GOOS=linux go build \
    -ldflags="-w -s" \
    -o loom \
    ./cmd/loom

# Build the project agent for per-project containers
RUN CGO_ENABLED=0 GOOS=linux go build \
    -ldflags="-w -s" \
    -o loom-project-agent \
    ./cmd/loom-project-agent

# Build the connectors microservice
RUN CGO_ENABLED=0 GOOS=linux go build \
    -ldflags="-w -s" \
    -o connectors-service \
    ./cmd/connectors-service

# Runtime stage
FROM debian:bookworm-slim

# Runtime dependencies: git and ssh for project clones, Docker CLI for
# per-project containers. Tasks live in a central tracker (GitHub Issues by
# default), so there is no local task database to run.
RUN apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
    ca-certificates tzdata git openssh-client wget docker.io docker-compose \
    && rm -rf /var/lib/apt/lists/*

# Create non-root user and docker group for Docker socket access
# Use GID 988 to match host docker socket (may need adjustment on different systems)
# docker.io creates the docker group; adjust its GID then create the loom user
RUN groupmod -g 988 docker && \
    groupadd -g 1000 loom && \
    useradd -u 1000 -g loom -m -s /bin/bash loom && \
    usermod -aG docker loom

# Set working directory
WORKDIR /app

# Copy binaries from builder
COPY --from=builder /build/loom /app/loom
COPY --from=builder /build/loom-project-agent /app/loom-project-agent
COPY --from=builder /build/connectors-service /app/connectors-service

# Copy config file
COPY --from=builder /build/config.yaml /app/config.yaml

# Copy personas directory
COPY --from=builder /build/personas /app/personas

# Copy workflows directory
COPY --from=builder /build/workflows /app/workflows

# Copy web static files
COPY --from=builder /build/web/static /app/web/static

# Projects (including loom-self) are cloned at runtime, not copied at build time.

# Copy scripts (entrypoint, git askpass helper)
COPY --from=builder /build/scripts /app/scripts
RUN chmod +x /app/scripts/entrypoint.sh

# Install git-askpass-helper for token authentication
COPY scripts/git-askpass-helper.sh /usr/local/bin/git-askpass-helper
RUN chmod +x /usr/local/bin/git-askpass-helper

# Create SSH directory for mounted keys and set permissions
RUN mkdir -p /home/loom/.ssh && \
    chown -R loom:loom /home/loom/.ssh && \
    chmod 700 /home/loom/.ssh

# Create data directory for project clones and keys
RUN mkdir -p /app/data/projects /app/data/keys && chown -R loom:loom /app/data

# Change ownership
RUN chown -R loom:loom /app

# Switch to non-root user
USER loom

# Configure git identity and SSH
RUN git config --global user.name "Loom Agent" && \
    git config --global user.email "loom@localhost" && \
    git config --global core.sshCommand "ssh -o UserKnownHostsFile=/home/loom/.ssh/known_hosts -o StrictHostKeyChecking=accept-new"

# Expose port (if needed in future)
EXPOSE 8080

# Entrypoint keeps PID 1 reaping children and runs loom
ENTRYPOINT ["/app/scripts/entrypoint.sh"]
