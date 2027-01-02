#!/bin/sh
# Boot a pinned ARM64 live Linux ISO inside the supplied native builder image.
# No privileged container, KVM, host networking, cloud credentials or deployment.
set -eu
image=${1:?usage: hack/test-arm64-builder.sh LOCAL_BUILDER_IMAGE}
test_arch=${BUILDER_TEST_ARCH:-$(go env GOARCH)}
case "$test_arch" in amd64|arm64) ;; *) echo "unsupported container architecture" >&2; exit 1 ;; esac
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT HUP INT TERM
curl --fail --silent --show-error --location --retry 3 \
  https://dl-cdn.alpinelinux.org/alpine/v3.23/releases/aarch64/alpine-virt-3.23.8-aarch64.iso \
  -o "$work/alpine-arm64.iso"
printf '%s  %s\n' a7a629b626a7bb9e72590b5ff37261aea99cf3fa5ddd395ca4681f15465a6f94 "$work/alpine-arm64.iso" | shasum -a 256 -c -
CGO_ENABLED=0 GOOS=linux GOARCH="$test_arch" go test -c ./pkg/builder -o "$work/builder.test"
chmod 755 "$work" "$work/builder.test"
chmod 644 "$work/alpine-arm64.iso"
test_names=$(docker run --rm --platform "linux/$test_arch" --network none --read-only \
  --cap-drop ALL --security-opt no-new-privileges -v "$work:/fixtures:ro" \
  --entrypoint /fixtures/builder.test "$image" \
  -test.list '^TestQEMUARM64ISORealGuest$')
printf '%s\n' "$test_names" | grep -Fx TestQEMUARM64ISORealGuest
docker run --rm --platform "linux/$test_arch" --network none --read-only \
  --cap-drop ALL --security-opt no-new-privileges \
  --tmpfs /tmp:rw,mode=1777 \
  -v "$work:/fixtures:ro" \
  -e ARM64_SMOKE_ISO=/fixtures/alpine-arm64.iso \
  --entrypoint /fixtures/builder.test "$image" \
  -test.run '^TestQEMUARM64ISORealGuest$' -test.v -test.timeout=4m
