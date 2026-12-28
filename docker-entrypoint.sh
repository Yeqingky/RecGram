#!/bin/sh
set -e

DATA_DIR="${DATA_DIR:-/data}"
mkdir -p "$DATA_DIR"
chown -R recgram:recgram "$DATA_DIR"

exec su-exec recgram:recgram /usr/local/bin/recgram
