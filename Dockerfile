FROM golang:1.26 AS builder

WORKDIR /src
COPY go.mod go.sum ./
ARG GOPROXY=https://goproxy.cn,direct
RUN GOPROXY="${GOPROXY}" go mod download
COPY . .

# Enable pgvector by default so production images always include vector recall.
ARG GO_BUILD_TAGS="pgvector"
RUN CGO_ENABLED=0 go build -tags "${GO_BUILD_TAGS}" -ldflags="-s -w" -o /out/admin ./cmd/admin

FROM debian:stable-slim

RUN apt-get update && apt-get install -y --no-install-recommends \
		ca-certificates \
		netbase \
	&& rm -rf /var/lib/apt/lists/ \
	&& apt-get autoremove -y && apt-get autoclean -y \
	&& groupadd --system --gid 10001 aranea \
	&& useradd --system --uid 10001 --gid 10001 --home-dir /app --shell /usr/sbin/nologin aranea \
	&& mkdir -p /app /data/conf \
	&& chown -R aranea:aranea /app /data

COPY --from=builder --chown=aranea:aranea /out/admin /app/admin
COPY --from=builder --chown=aranea:aranea /src/internal/scenario /app/internal/scenario

WORKDIR /app
USER aranea

EXPOSE 8800
EXPOSE 9900
VOLUME /data/conf

CMD ["./admin", "-conf", "/data/conf"]
