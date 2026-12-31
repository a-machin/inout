#!/usr/bin/env bash
# Runs the Go tests on Linux in a container, from the Mac.
# Usage: scripts/test-linux.sh [go test args...]   (defaults to ./...)
# The default is the host's own architecture (arm64 on Apple silicon, amd64 on
# Intel). ARCH=amd64 on Apple silicon works but is emulated: it is slow and can
# fail on the tests' 10 s waits.
set -euo pipefail

if [ -z "${ARCH:-}" ]; then
  case "$(uname -m)" in
    arm64|aarch64) ARCH=arm64 ;;
    x86_64) ARCH=amd64 ;;
    *) echo "Unknown architecture $(uname -m); set ARCH=arm64 or ARCH=amd64"; exit 2 ;;
  esac
fi
root="$(git rev-parse --show-toplevel)"

if ! docker info >/dev/null 2>&1; then
  echo "Docker isn't running (start Docker Desktop, Rancher Desktop or whatever runs it here), so the Linux tests can't run"
  exit 2
fi

if [ "$#" -eq 0 ]; then
  set -- ./...
fi

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/src"

# Copy tracked and untracked-but-not-ignored files, skipping any deleted ones.
(cd "$root" && git ls-files -co --exclude-standard -z | while IFS= read -r -d '' f; do
  [ -e "$f" ] && printf '%s\0' "$f"
done | tar --null -T - -cf -) | tar -xf - -C "$tmp/src"

# The container user (1000) must be able to read the copy.
chmod -R a+rX "$tmp/src"

docker run --rm --platform "linux/$ARCH" --user 1000:1000 \
  -v "$tmp/src:/src" \
  -v "$(go env GOMODCACHE):/go/pkg/mod:ro" \
  -e HOME=/tmp/home \
  -e GOCACHE=/tmp/gocache \
  -e GOFLAGS=-mod=mod \
  -e GOPROXY=off \
  -e INOUT_SOCKET= \
  -e INOUT_TAB_ID= \
  -w /src \
  golang:1.26 \
  sh -c 'mkdir -p /tmp/home && export INOUT_CONFIG_DIR=$(mktemp -d) INOUT_STATE_DIR=$(mktemp -d); go test -race "$@"' sh "$@"
