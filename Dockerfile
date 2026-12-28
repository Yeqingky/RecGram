FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine AS build

WORKDIR /src
ARG TARGETOS=linux
ARG TARGETARCH

COPY go.mod go.sum ./
RUN go mod download

COPY main.go web_embed.go ./
COPY internal ./internal
COPY web/dist ./web/dist
RUN test -f web/dist/index.html || (echo "web/dist/index.html 不存在, 请先在 web 目录执行 pnpm build" >&2; exit 1)

RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/recgram .

FROM alpine:3.22

RUN apk add --no-cache ca-certificates tzdata ffmpeg su-exec \
    && addgroup -S recgram \
    && adduser -S -G recgram recgram \
    && mkdir -p /data \
    && chown recgram:recgram /data

COPY --from=build /out/recgram /usr/local/bin/recgram
COPY docker-entrypoint.sh /usr/local/bin/docker-entrypoint.sh
RUN chmod +x /usr/local/bin/docker-entrypoint.sh

ENV PORT=8080 \
    DATA_DIR=/data
VOLUME ["/data"]
EXPOSE 8080

ENTRYPOINT ["/usr/local/bin/docker-entrypoint.sh"]
