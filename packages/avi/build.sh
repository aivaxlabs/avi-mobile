#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"

case "${1:-}" in
  android)
    mkdir -p ../../android/app/libs
    flags=(-target=android -androidapi=26 -o ../../android/app/libs/avi.aar)
    ;;
  ios)
    flags=(-target=ios,iossimulator -iosversion=26.0 -o ../../ios/Avi.xcframework)
    ;;
  *) echo 'Usage: bash build.sh android|ios' >&2; exit 2 ;;
esac

# 2026-12-17: Use the tools pinned in go.mod, not the latest gobind fetched by gomobile init.
export PATH="$(go env GOPATH)/bin:$PATH"
go install golang.org/x/mobile/cmd/gobind
go tool gomobile bind "${flags[@]}" -trimpath -ldflags='-s -w' .
