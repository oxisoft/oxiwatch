#!/usr/bin/env bash
# Rebuild an OxiWatch release from its git tag and compare the binaries
# byte for byte with the published checksums.txt.
#
# Usage: scripts/verify-reproducible.sh vX.Y.Z
#
# Exit 0 = both linux/amd64 and linux/arm64 rebuilt to the published SHA-256.
# Exit 1 = a hash differs. Exit 2 = usage or setup error.
#
# Needs: git, curl, sha256sum and any Go >= 1.21 (it fetches the exact Go
# toolchain the release was built with via GOTOOLCHAIN). The build flags below
# must stay identical to .github/workflows/release.yml.
#
# Environment:
#   OXIWATCH_REPO   git URL to clone (default https://github.com/oxisoft/oxiwatch.git)
#   OXIWATCH_DL     release download base (default https://github.com/oxisoft/oxiwatch/releases/download)
#   GO_VERSION      Go toolchain to build with, e.g. go1.27.4 (default: read from the
#                   published linux/amd64 binary's build info)
#   KEEP_WORKDIR=1  keep the temporary clone and binaries for inspection

set -euo pipefail

TAG="${1:-}"
if [[ ! "$TAG" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
	echo "usage: $0 vX.Y.Z" >&2
	exit 2
fi
VERSION="${TAG#v}"
REPO="${OXIWATCH_REPO:-https://github.com/oxisoft/oxiwatch.git}"
DL="${OXIWATCH_DL:-https://github.com/oxisoft/oxiwatch/releases/download}/${TAG}"
ARCHES=(amd64 arm64)

for tool in git curl sha256sum go; do
	if ! command -v "$tool" >/dev/null 2>&1; then
		echo "error: $tool is required" >&2
		exit 2
	fi
done

WORK="$(mktemp -d)"
cleanup() {
	if [[ "${KEEP_WORKDIR:-0}" == "1" ]]; then
		echo "kept: $WORK"
	else
		chmod -R u+w "$WORK" 2>/dev/null || true
		rm -rf "$WORK"
	fi
}
trap cleanup EXIT

echo "==> Published checksums for $TAG"
curl -fsSL -o "$WORK/checksums.txt" "$DL/checksums.txt"
cat "$WORK/checksums.txt"

if [[ -z "${GO_VERSION:-}" ]]; then
	echo "==> Reading the Go version from the published linux/amd64 binary"
	curl -fsSL -o "$WORK/published-amd64" "$DL/oxiwatch-linux-amd64"
	# "go version <file>" prints "<file>: go1.X.Y"
	GO_VERSION="$(go version "$WORK/published-amd64" | awk '{print $NF}')"
fi
if [[ ! "$GO_VERSION" =~ ^go[0-9]+\.[0-9]+(\.[0-9]+)?$ ]]; then
	echo "error: unexpected Go version '$GO_VERSION'" >&2
	exit 2
fi
echo "Go toolchain: $GO_VERSION"

echo "==> Cloning $TAG"
git -c advice.detachedHead=false clone --quiet --depth 1 --branch "$TAG" "$REPO" "$WORK/src"

# A clean, predictable build environment: only what release.yml sets.
export GOTOOLCHAIN="$GO_VERSION"
export CGO_ENABLED=0
export GOFLAGS=""
export GOEXPERIMENT=""
export GOAMD64=v1
export GOARM64=v8.0
export GOPATH="$WORK/gopath"
export GOMODCACHE="$WORK/gopath/pkg/mod"
export GOCACHE="$WORK/gocache"

fail=0
# Same order and output path as release.yml: amd64 first, binaries written
# into the checkout. That matters for releases up to v0.4.11: there the
# amd64 binary was not git-ignored, so the arm64 build saw a dirty tree and
# stamped vcs.modified=true into its build info. From v0.4.12 on .gitignore
# covers /oxiwatch-linux-*, so both builds stamp vcs.modified=false.
for arch in "${ARCHES[@]}"; do
	out="$WORK/src/oxiwatch-linux-$arch"
	echo "==> Building linux/$arch"
	(
		cd "$WORK/src"
		GOOS=linux GOARCH="$arch" go build -trimpath -buildvcs=true \
			-ldflags "-X main.Version=${VERSION}" \
			-o "oxiwatch-linux-$arch" ./cmd/oxiwatch
	)
	want="$(awk -v f="oxiwatch-linux-$arch" '$2 == f {print $1}' "$WORK/checksums.txt")"
	got="$(sha256sum "$out" | awk '{print $1}')"
	if [[ -z "$want" ]]; then
		echo "MISSING  linux/$arch: not in checksums.txt"
		fail=1
	elif [[ "$want" == "$got" ]]; then
		echo "MATCH    linux/$arch $got"
	else
		echo "DIFFER   linux/$arch published $want, rebuilt $got"
		fail=1
	fi
done

if [[ "$fail" -ne 0 ]]; then
	echo "RESULT: $TAG is NOT reproducible with $GO_VERSION" >&2
	exit 1
fi
echo "RESULT: $TAG rebuilt byte-identical with $GO_VERSION"
