#!/bin/bash
# Build the OxiWatch .deb for one architecture from an already built binary.
#
#   packaging/build-deb.sh <version> <amd64|arm64> <binary> [outdir]
#
# The binary goes into the package unchanged, so the .deb carries exactly the
# attested release binary. Output: <outdir>/oxiwatch_<version>_<arch>.deb
# (outdir defaults to dist). nfpm: set NFPM to a command, else the pinned
# version below runs through "go run".
set -euo pipefail

NFPM_VERSION="v2.49.0"

if [ "$#" -lt 3 ]; then
	echo "usage: $0 <version> <amd64|arm64> <binary> [outdir]" >&2
	exit 2
fi
VERSION="${1#v}"
ARCH="$2"
BINARY="$3"
OUT="${4:-dist}"

case "$ARCH" in
	amd64 | arm64) ;;
	*)
		echo "unsupported arch: $ARCH" >&2
		exit 2
		;;
esac
[ -f "$BINARY" ] || { echo "binary not found: $BINARY" >&2; exit 2; }
BINARY="$(readlink -f "$BINARY")"
mkdir -p "$OUT"
OUT="$(readlink -f "$OUT")"

cd "$(dirname "$0")/.."
STAGE=dist/deb-stage
rm -rf "$STAGE"
mkdir -p "$STAGE" "$OUT"

install -m 0755 "$BINARY" "$STAGE/oxiwatch"
# Debian packages own /usr/bin; /usr/local/bin stays the installer's path.
sed 's#^ExecStart=/usr/local/bin/oxiwatch #ExecStart=/usr/bin/oxiwatch #' \
	scripts/oxiwatch.service > "$STAGE/oxiwatch.service"
grep -q '^ExecStart=/usr/bin/oxiwatch ' "$STAGE/oxiwatch.service" \
	|| { echo "ExecStart rewrite failed" >&2; exit 1; }

# Fixed mtime so the compressed changelog does not change between builds.
gzip -9 -n -c CHANGELOG.md > "$STAGE/changelog.gz"
gzip -9 -n -c packaging/oxiwatch.1 > "$STAGE/oxiwatch.1.gz"

{
	echo "Format: https://www.debian.org/doc/packaging-manuals/copyright-format/1.0/"
	echo "Upstream-Name: oxiwatch"
	echo "Source: https://github.com/oxisoft/oxiwatch"
	echo ""
	echo "Files: *"
	echo "Copyright: 2026 OxiSoft"
	echo "License: Expat"
	sed -e '/^MIT License$/d' -e 's/^$/./' -e 's/^/ /' LICENSE
} > "$STAGE/copyright"

if [ -n "${NFPM:-}" ]; then
	read -r -a NFPM_CMD <<< "$NFPM"
else
	NFPM_CMD=(go run "github.com/goreleaser/nfpm/v2/cmd/nfpm@${NFPM_VERSION}")
fi

DEB="$OUT/oxiwatch_${VERSION}_${ARCH}.deb"
VERSION="$VERSION" ARCH="$ARCH" "${NFPM_CMD[@]}" package \
	--config packaging/nfpm.yaml --packager deb --target "$DEB"
rm -rf "$STAGE"
echo "built $DEB"
