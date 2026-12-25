# Build stage
FROM docker.io/library/golang:1.27-alpine AS builder

WORKDIR /app

RUN apk add --no-cache git ca-certificates

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build -a -installsuffix cgo -o order-service ./cmd/server

# Runtime stage
FROM docker.io/library/alpine:3.24

WORKDIR /app

# Upgrade OS packages so a rebuild picks up Alpine security fixes before the base tag is republished
RUN apk upgrade --no-cache && \
    apk add --no-cache ca-certificates wget

RUN addgroup -g 1000 appgroup && \
    adduser -u 1000 -G appgroup -s /bin/sh -D appuser

COPY --from=builder /app/order-service .

RUN chown -R appuser:appgroup /app

USER appuser

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD wget --no-verbose --tries=1 --spider http://localhost:8080/actuator/health || exit 1

ENTRYPOINT ["./order-service"]
