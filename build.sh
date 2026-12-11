#!/bin/sh
set -e

CGO_ENABLED=0 go build -mod=vendor -trimpath \
    -tags 'netgo osusergo static_build kvformat' \
    -ldflags '-s -w' \
    -o tcpee ./cmd/tcpee
