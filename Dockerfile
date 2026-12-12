FROM golang:1.24-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /out/unburn-market ./cmd/unburn-relay

FROM alpine:3.21
RUN apk add --no-cache ca-certificates
WORKDIR /app
COPY --from=builder /out/unburn-market /usr/local/bin/unburn-market
ENV PORT=4243
ENV UNBURN_MARKET_DATA=/data/market.json
EXPOSE 4243
ENTRYPOINT ["/usr/local/bin/unburn-market"]
