FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine AS build

WORKDIR /src
ARG TARGETOS=linux
ARG TARGETARCH

COPY go.mod go.sum ./
RUN go mod download

COPY main.go ./
COPY internal ./internal

RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/recgram .

FROM alpine:3.22

RUN apk add --no-cache ca-certificates tzdata ffmpeg \
    && addgroup -S recgram \
    && adduser -S -G recgram recgram \
    && mkdir -p /data \
    && chown recgram:recgram /data

COPY --from=build /out/recgram /usr/local/bin/recgram

USER recgram
ENV PORT=8080 \
    DATA_DIR=/data
VOLUME ["/data"]
EXPOSE 8080

ENTRYPOINT ["/usr/local/bin/recgram"]
