#!/bin/sh
# Builds every release file into dist/: sh packaging/build.sh v1.0.0
set -eu
cd "$(dirname "$0")/.."
TAG=${1:-dev}
rm -rf dist
mkdir dist
for os in linux darwin windows; do
  for arch in amd64 arm64; do
    name=cmdb-agent
    [ $os = windows ] && name=cmdb-agent.exe
    CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "-s -w -X main.version=$TAG" -o "dist/$name" .
    if [ $os = windows ]; then
      (cd dist && zip -q "cmdb-agent-$os-$arch.zip" $name)
    else
      tar -czf "dist/cmdb-agent-$os-$arch.tar.gz" -C dist $name
    fi
    rm "dist/$name"
  done
done
cd dist && sha256sum cmdb-agent-* >SHA256SUMS
