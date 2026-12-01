#!/usr/bin/env bash

# Builds the dev image from the goreleaser snapshot binaries with the same
# Dockerfile.goreleaser that the release uses. The dockers_v2 context layout is
# <os>/<arch>/<binary>, which TARGETPLATFORM selects.

set -euo pipefail

if [[ "$#" -lt 2 ]]; then
  echo "usage: $0 <image> <tag>... (BUILD_ARGS=--push|--load, PLATFORMS=linux/amd64,linux/arm64)" >&2
  exit 2
fi

image="$1"
shift
platforms="${PLATFORMS:-linux/amd64,linux/arm64}"
action="${BUILD_ARGS:---push}"
context="$(mktemp -d)"
trap 'rm -rf "${context}"' EXIT

IFS=',' read -r -a platform_list <<< "${platforms}"
for platform in "${platform_list[@]}"; do
  arch="${platform#linux/}"
  binary="$(find dist -type f -path "*pvc-resizer_linux_${arch}*" -name pvc-resizer | head -n 1)"
  if [[ -z "${binary}" ]]; then
    echo "No snapshot binary for ${platform} under dist/" >&2
    exit 1
  fi
  mkdir -p "${context}/${platform}"
  install -m 0755 "${binary}" "${context}/${platform}/pvc-resizer"
done
cp Dockerfile.goreleaser "${context}/Dockerfile"

tag_args=()
for tag in "$@"; do
  tag_args+=(--tag "${image}:${tag}")
done

docker buildx build "${action}" --provenance=false --platform "${platforms}" "${tag_args[@]}" "${context}"
