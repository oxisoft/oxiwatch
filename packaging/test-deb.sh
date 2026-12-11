#!/bin/bash
# Lint and install-test an OxiWatch .deb inside a throwaway Debian container
# (CI runs it in debian:stable; locally: docker run --rm -v "$PWD:/src" -w /src
# debian:stable packaging/test-deb.sh dist/oxiwatch_<ver>_amd64.deb).
# Checks: Depends carries ca-certificates (HTTPS alerts need the CA bundle);
# lintian has no errors and no no-manual-page tag; install creates the
# account, the directory permissions, the oxiwatch(1) man page and an enabled
# unit that systemd-analyze accepts; remove keeps config + data; purge removes
# config, data and the account.
set -euo pipefail

DEB="${1:?usage: $0 <file.deb>}"
DEB="$(readlink -f "$DEB")"

step() { echo "==> $*"; }
fail() { echo "FAIL: $*" >&2; exit 1; }

export DEBIAN_FRONTEND=noninteractive
step "Depends: ca-certificates"
dpkg-deb -f "$DEB" Depends | tee /dev/stderr | grep -qw ca-certificates || fail "Depends lacks ca-certificates"
CA_BEFORE=no
dpkg -s ca-certificates >/dev/null 2>&1 && CA_BEFORE=yes
echo "ca-certificates preinstalled: $CA_BEFORE"

step "tools"
apt-get update -qq
apt-get install -y -qq --no-install-recommends lintian systemd >/dev/null

step "lintian"
lintian --version
LINTIAN_OUT="$(mktemp)"
lintian --fail-on error --display-info --info "$DEB" | tee "$LINTIAN_OUT"
! grep -q 'no-manual-page' "$LINTIAN_OUT" || fail "lintian: no-manual-page"

step "install"
apt-get install -y -qq "$DEB"
dpkg -L oxiwatch
dpkg -s ca-certificates | grep -qx 'Status: install ok installed' || fail "ca-certificates not installed with the .deb"
[ -s /etc/ssl/certs/ca-certificates.crt ] || fail "CA bundle /etc/ssl/certs/ca-certificates.crt missing"
oxiwatch version
[[ "$(getent passwd oxiwatch)" == *:/nonexistent:* ]] || fail "oxiwatch user missing"
[ "$(stat -c '%a %U:%G' /etc/oxiwatch)" = "750 root:oxiwatch" ] || fail "/etc/oxiwatch perms: $(stat -c '%a %U:%G' /etc/oxiwatch)"
[ "$(stat -c '%a %U:%G' /var/lib/oxiwatch)" = "750 oxiwatch:oxiwatch" ] || fail "/var/lib/oxiwatch perms"
[ -L /etc/systemd/system/multi-user.target.wants/oxiwatch.service ] || fail "unit not enabled"
[ -f /etc/oxiwatch/config.json.example ] || fail "example config missing"
grep -qx /usr/share/man/man1/oxiwatch.1.gz /var/lib/dpkg/info/oxiwatch.list || fail "man page not in the package"
[ -f /usr/share/man/man1/oxiwatch.1.gz ] || fail "man page not installed"
zgrep -q '^\.TH OXIWATCH 1 ' /usr/share/man/man1/oxiwatch.1.gz || fail "man page is not oxiwatch(1)"
grep -qx /etc/oxiwatch/config.json.example /var/lib/dpkg/info/oxiwatch.conffiles || fail "example is not a conffile"
systemd-analyze verify /usr/lib/systemd/system/oxiwatch.service

step "remove keeps config and data"
cp /etc/oxiwatch/config.json.example /etc/oxiwatch/config.json
touch /var/lib/oxiwatch/oxiwatch.db
apt-get remove -y -qq oxiwatch
[ ! -e /usr/bin/oxiwatch ] || fail "binary left after remove"
[ ! -e /usr/share/man/man1/oxiwatch.1.gz ] || fail "man page left after remove"
[ -f /etc/oxiwatch/config.json ] || fail "config.json removed on remove"
[ -f /var/lib/oxiwatch/oxiwatch.db ] || fail "data removed on remove"
getent passwd oxiwatch >/dev/null || fail "user removed on remove"

step "reinstall over kept state"
apt-get install -y -qq "$DEB"
[ "$(stat -c '%a %U' /etc/oxiwatch/config.json)" = "600 oxiwatch" ] || fail "config.json perms after reinstall"
[ -L /etc/systemd/system/multi-user.target.wants/oxiwatch.service ] || fail "unit not enabled after reinstall"

step "purge"
apt-get purge -y -qq oxiwatch
[ ! -e /etc/oxiwatch ] || fail "/etc/oxiwatch left after purge"
[ ! -e /var/lib/oxiwatch ] || fail "/var/lib/oxiwatch left after purge"
! getent passwd oxiwatch >/dev/null || fail "user left after purge"
[ ! -e /etc/systemd/system/multi-user.target.wants/oxiwatch.service ] || fail "enable link left after purge"
[ ! -e /etc/systemd/system/oxiwatch.service ] || fail "mask link left after purge"

echo "OK: $(basename "$DEB")"
