# Changelog

## v0.4.17 - 2026-12-26

### Security
- Dependencies: maxminddb-golang v2.10.0 to v2.10.1. Its database `Verify` check now rejects search trees with extreme node sharing, where a small crafted mmdb file could pass the check and make network iteration run almost forever. oxiwatch itself only looks up single addresses and never iterates networks, so it was not exposed; the update keeps the library current and makes the test suite's full `Verify` of the generated GeoIP database stricter. The current DB-IP City Lite database passes `Verify` under v2.10.1. go-strftime v1.2.1 to v1.2.2 (indirect).

### Changed
- CI: GitHub Actions updates (CodeQL, Scorecard, release action). README and website link the sister projects HeartGlitch, OxiTalk (Matrix alerts) and MnemoSSH. No behaviour change.

## v0.4.16 - 2026-12-17

### Fixed
- `oxiwatch geoip lookup` run by a user who cannot read the GeoIP database (the production file is root-owned, mode 0600) now says permission denied and to run the command with sudo. It used to call the database "likely corrupt or truncated" and advise a useless re-download. Real parse errors keep the corrupt/truncated text. Exit code stays 1.

## v0.4.15 - 2026-12-16

### Changed
- Dependencies: maxminddb-golang v2.9.1 to v2.10.0 (stricter database metadata checks on open), golang.org/x/sys v0.50.0 to v0.51.0. The generated test GeoIP database now has to pass the library's full `Verify` check.
- Tests: the CLI commands `version`, `upgrade` (check error, already latest, failed upgrade that writes nothing), `journal test` (fake `journalctl`), `send-test` (local fake Matrix server, success and rejection), `geoip lookup` with a generated database, the daemon start-up error and the systemd reload of the quiet list are covered without network access; the daily report's update notice, HTML escaping and database errors are covered too. Coverage: cmd/oxiwatch 76.0% to 89.6%, internal/report 81.0% to 96.0%. CI now fails when total coverage drops below 85% (CONTRIBUTING.md). No behaviour change.

## v0.4.14 - 2026-12-11

### Fixed
- `oxiwatch upgrade` no longer overwrites the dpkg-owned `/usr/bin/oxiwatch` on a .deb install. It detects the package (binary at `/usr/bin/oxiwatch` and listed in `/var/lib/dpkg/info/oxiwatch.list`), writes nothing, exits non-zero and prints the `curl` + `sudo apt install ./oxiwatch_<version>_<arch>.deb` commands for the latest release. `oxiwatch version` prints the apt commands instead of "run 'sudo oxiwatch upgrade'" on such installs.
- On installer installs, `oxiwatch upgrade` also refreshes the manual page `/usr/local/share/man/man1/oxiwatch.1.gz` from the release's `oxiwatch.1.gz`, checked against `checksums.txt`, when that page exists. A missing asset, download error or checksum mismatch keeps the old page and prints a warning; the binary upgrade still succeeds.
- The .deb depends on `ca-certificates`. On a minimal Debian without the CA bundle every HTTPS call of the daemon failed with `x509: certificate signed by unknown authority`: Telegram and Matrix alerts, the update check and the GeoIP download. apt now installs the bundle with the package; the CI .deb test checks the Depends line and the installed `/etc/ssl/certs/ca-certificates.crt`.

## v0.4.13 - 2026-12-10

### Added
- Manual page `oxiwatch(1)` (`man oxiwatch`): every command and flag, configuration keys, environment, files and exit status. The .deb installs it as `/usr/share/man/man1/oxiwatch.1.gz` (lintian no longer reports `no-manual-page`); releases ship it as `oxiwatch.1.gz`, listed in `checksums.txt` and the signed provenance, and `install.sh` installs it to `/usr/local/share/man/man1` after checking its checksum (skipped for older releases without it). A test fails when a command or flag of `oxiwatch help` is missing from the page; CI lints the page with mandoc and groff and checks the installed page in the .deb test.

### Changed
- Tests: the alert delivery paths are covered without network access. Email `Send` runs against a local fake SMTP server (success with and without AUTH, default subject, rejected credentials, rejected recipient, dial error); the public-IP lookup and server info run against local HTTP servers; the daemon's GeoIP first download and monthly update (not due, check error, download error keeps the old database, new database swapped in, broken download reported) run with a fake updater and a generated test database (`internal/geoip/geoiptest`). The public-IP endpoints are now a package variable, so no test asks ipify any more. Coverage: notifier 72.5% to 95.2%, daemon 74.9% to 87.7%. No behaviour change.

## v0.4.12 - 2026-12-09

### Added
- Debian packages: every release ships `oxiwatch_X.Y.Z_amd64.deb` and `oxiwatch_X.Y.Z_arm64.deb` (built with nfpm from `packaging/`), listed in `checksums.txt` and covered by the signed build provenance like the binaries. The package installs the unchanged release binary as `/usr/bin/oxiwatch`, the hardened unit and an example config, creates the `oxiwatch` user and directories like the installer, enables the unit and starts it once `/etc/oxiwatch/config.json` exists. `remove` keeps config and history, `purge` deletes them and the user. CI builds the package on every push, runs lintian (no errors allowed) and an install, remove, reinstall and purge test in a clean `debian:stable` container. README and website: "Install from .deb".
- The systemd unit has a `Documentation=` line (shipped unit and the one the installer writes).

### Security
- Reproducible builds: `scripts/verify-reproducible.sh vX.Y.Z` rebuilds a release from its tag with the release workflow's flags and Go version and compares the SHA-256 with the published `checksums.txt`. The release workflow runs it in a fresh runner after every release and fails if a hash differs. v0.4.11 reproduces byte for byte on both architectures. README and the website have a new "Verify a release" section (checksum, provenance, SBOM, rebuild).
- Release binaries are now git-ignored in the checkout. Before, the arm64 build saw the freshly built amd64 binary as an untracked file and stamped `vcs.modified=true` into its build info although the source was the clean tag.

## v0.4.11 - 2026-12-07

### Changed
- Docs: `CONTRIBUTING.md` (build and test commands, pull request process, test policy for new behaviour, code style) and GitHub issue forms for bug reports and feature requests; security reports link to private reporting.
- CI: a new `lint-scripts` job runs ShellCheck (style level) and `bash -n` on the installer, actionlint on every workflow, and `systemd-analyze verify` on the shipped unit and the copy the installer writes. The one finding in each was fixed at the source (installer tag lookup no longer pipes into `grep -m1` under pipefail; `$GITHUB_OUTPUT` quoted in the release workflow). Installer behaviour is unchanged.

### Security
- Releases ship an SPDX SBOM per binary as `oxiwatch-vX.Y.Z-linux-<arch>.sbom.json` (Go version and every module version built in, generated from the binary itself) plus a signed SBOM attestation, verifiable with `gh attestation verify <binary> --repo oxisoft/oxiwatch --predicate-type https://spdx.dev/Document/v2.3`.
- Releases attach the signed sigstore provenance bundle as `oxiwatch-vX.Y.Z.intoto.jsonl` next to the binaries and `checksums.txt`, so a download can be verified with `gh attestation verify <file> --bundle <bundle> --repo oxisoft/oxiwatch` (see README, "Verify a download"), and OpenSSF Scorecard's Signed-Releases check can see the provenance.

## v0.4.10 - 2026-12-04

### Security
- OpenSSF Scorecard runs on every push to main and weekly, with results published at [scorecard.dev](https://scorecard.dev/viewer/?uri=github.com/oxisoft/oxiwatch) and a README badge. All GitHub Actions are pinned to full commit SHAs and every workflow starts from a read-only token, with write access granted per job only where needed.
- CodeQL static analysis (Go, `security-and-quality` queries) runs on every push and pull request to main and weekly; findings appear under Security > Code scanning.
- Dependabot opens weekly update PRs for Go modules and the pinned GitHub Actions (minor and patch bumps grouped), so dependency and action updates no longer depend on manual checks.
- Log parser: a client-chosen user name that embeds `from <ip> port <n>` (sshd logs invalid user names verbatim, spaces included) can no longer move a failed-login event to a forged address; the parser now binds the last `from ... port ...` on the line. Invalid user names with spaces are recorded in full instead of being dropped.
- Log parser: events whose address is not an IP are dropped and an out-of-range port is recorded as 0. Found by the new fuzz tests.

### Changed
- Tests: native Go fuzz targets for the sshd log parser (`FuzzParseLine`, `FuzzParseMessage`) and the quiet list (`FuzzParsePrefix`, `FuzzCanonical`), seeded from the unit test cases, with the crashers found kept as regression inputs in `testdata/fuzz`. A weekly Fuzz workflow runs each target for 60 s.

## v0.4.9 - 2026-12-03

### Security
- Release binaries are built with `CGO_ENABLED=0`, `-trimpath` and `-buildvcs=true` (static, no local build paths, commit recorded in `go version -m`), and every release carries a signed GitHub build provenance attestation for both binaries and `checksums.txt`. Verify with `gh attestation verify oxiwatch-linux-amd64 --repo oxisoft/oxiwatch` (see README, "Verify a download").

### Changed
- Tests: the CLI command handlers write to an `io.Writer` and return an error instead of printing to stdout and calling `os.Exit`, so every command and its error paths are unit tested; the scheduler's due check takes the time as a parameter and is tested across days, time zones and month ends. CLI output and exit codes are byte-identical (checked before/after on 49 command lines). Coverage: `cmd/oxiwatch` 46% -> 76%, `internal/scheduler` 65% -> 98%. No behaviour change.

## v0.4.8 - 2026-12-01

### Changed
- Dependency upgraded: `modernc.org/sqlite` v1.64.0 (pure Go SQLite driver used for the login store). No schema or behaviour change.

### Security
- CI runs `staticcheck` and `govulncheck` on every push and pull request, plus a weekly scheduled run, so a newly published advisory for a dependency or the Go standard library turns CI red without waiting for a push.

## v0.4.7 - 2026-11-28

### Changed
- Matrix notifier uses the spec v3 send endpoint (`PUT /_matrix/client/v3/rooms/{roomId}/send/m.room.message/{txnId}`) instead of the legacy `POST /r0/...` form, which spec-strict homeservers may reject. Each message carries a unique transaction id, so a network retry can no longer post an alert twice. Works with Synapse, Conduit/conduwuit, Dendrite and other spec-compliant homeservers.
- README: the Matrix room must be unencrypted (OxiWatch sends plain events); the login example uses `/v3/login`.

## v0.4.6 - 2026-11-23

### Added
- Tests for the alert path: the journal reader (fixture `journalctl` output: accepted/failed/invalid user, IPv6, non-sshd and malformed lines) and the daemon end to end (journal -> store -> quiet list -> alert, root not covered by another user's quiet entry, clean shutdown). Journal coverage 29% -> 97%, daemon 37% -> 75%, total 69.1% -> 75.9%. No behaviour change.

### Changed
- Dependencies upgraded: `maxminddb-golang` v2.9.1, `prometheus/common` 0.74.0, `modernc.org/sqlite` v1.63.0. GeoIP lookups checked against a real GeoLite2-City database (IPv4 and IPv6).

### Security
- `scripts/install.sh` hardened after a report in #4: the downloaded binary is verified against the release's `checksums.txt` before anything is installed (a mismatch aborts); downloads go to a private `mktemp -d` directory instead of a fixed `/tmp` path; `curl -fsSL` over HTTPS only, so an HTTP error page can no longer be installed as the binary, and the release tag is validated; `set -euo pipefail`; `config.json` is written with umask 077 and installed mode 600 in one step (no moment where it is world-readable), config dir 750 root:oxiwatch; Telegram bot token and Matrix access token are no longer echoed while typed; JSON escaping covers control characters and the hostname; the Matrix homeserver must be an `https://` URL; the service account is created with no home and `/usr/sbin/nologin`. The script passes shellcheck and was tested on Debian stable (fresh install, piped install, tampered checksum, invalid tag).
- `SECURITY.md`: report vulnerabilities privately through GitHub private vulnerability reporting.

## v0.4.5 - 2026-11-17

### Added
- Command documentation for `cmd/oxiwatch` (package doc + README), shown on pkg.go.dev.
- Test coverage raised from 48.9% to 69.1%.

### Changed
- Telegram alerts go through a small built-in Bot API client (`sendMessage` over `net/http`) instead of the unmaintained `go-telegram-bot-api` library, which is removed. Tested against a fake Bot API server (success, API error, rate limit, non-JSON reply, connection error).
- The daemon no longer calls Telegram's `getMe` at startup, so it starts even when Telegram is unreachable at boot; a wrong token shows up as a send error (check with `oxiwatch send-test`).

### Security
- Telegram connection errors no longer include the bot token (Go's HTTP errors quote the request URL, which holds the token); it is shown as `<redacted>`.

## v0.4.4 - 2026-11-11

### Changed
- Dependencies upgraded to their latest releases: `maxminddb-golang` v2.9.0, `modernc.org/sqlite` 1.62.0 (`modernc.org/libc` 1.81.0), `prometheus/common` 0.73.1, `golang.org/x/sys` 0.50.0.
- Website footer credits OxiSoft.

## v0.4.3 - 2026-10-26

### Added
- `timezone` config option (IANA name, e.g. `Europe/Zurich`). Notification timestamps now show the configured local time, with the UTC time in brackets for reference. Defaults to UTC, and the bracket is omitted when the configured zone is already UTC. Also settable via `OXIWATCH_TIMEZONE`.
- **Quiet list** (`quiet_ips` in `config.json`): known addresses or CIDR ranges, optionally limited to one user and with an expiry date, whose successful logins send no instant alert. They are still stored and counted: the daily report and `stats today/report` show `Successful logins: N (M quiet)`, `stats logins` marks them `[quiet: <label>]`, and the new metric `oxiwatch_alerts_suppressed_total` counts them. Failed attempts are never affected.
- `oxiwatch quiet list|add|remove|prune|check` manages the list. It edits only the `quiet_ips` key of `config.json` (rest of the file, permissions and owner untouched; atomic write, validated first).
- The daemon reloads the quiet list without a restart: it watches `config.json` (5 s poll) and reloads on SIGHUP. The systemd unit gains `ExecReload`, so `systemctl reload oxiwatch` works. An invalid edit is logged and the previous list stays in force.
- Login history gains a `quiet_label` column; existing databases are migrated in place on start.

### Fixed
- The daily report counted from the start of the reported day with no end, so "yesterday" also included today's events up to the moment the report was sent. Every daily-report query is now bounded to that one day.

### Changed
- Go 1.26 is now the minimum for building from source.
- All dependencies upgraded to their latest releases: `maxminddb-golang` v1 to v2.8.0 (`net/netip` based lookups), `modernc.org/sqlite` 1.61.0, `prometheus/client_golang` 1.25.0, `golang.org/x/sys` 0.49.0, `google.golang.org/protobuf` 1.36.12.

## v0.4.2 - 2026-05-31

### Fixed
- GeoIP auto-update could leave a **corrupt/truncated database** (locations stopped resolving): the gzip was extracted directly over the live database file, so a partial or short download destroyed the working copy. Updates now extract to a temporary file, verify it opens as a valid mmdb, and only then atomically replace the live database, so a bad download can no longer corrupt it.
- Detect truncated downloads by comparing the received size against `Content-Length`.
- GeoIP downloads no longer use a single whole-request timeout (which aborted the ~60 MB download on slow links); connection/response-header timeouts are used instead so slow-but-progressing downloads complete.

### Changed
- Matrix messages now start with a horizontal rule so consecutive bot messages are clearly separated in clients that group messages from the same sender.

### Added
- `oxiwatch geoip lookup <ip>`: verbose, post-install troubleshooting for location detection. Shows the database path/size/build date, whether it opens, the resolved country/city, and the full decoded record.

## v0.4.0 - 2026-05-31

### Added
- Prometheus metrics exporter: opt-in `/metrics` HTTP endpoint configured via `metrics_enabled` and `metrics_listen` (default `127.0.0.1:9184`), with matching `OXIWATCH_METRICS_ENABLED` / `OXIWATCH_METRICS_LISTEN` environment overrides
- Every `oxiwatch_*` metric carries a constant `server` label (from `server_name`) so a single Prometheus can scrape many hosts and distinguish them
- Metrics exposed: `oxiwatch_ssh_login_attempts_total{result,method}`, `oxiwatch_ssh_invalid_user_attempts_total`, `oxiwatch_ssh_attempts_by_country_total{country}`, `oxiwatch_build_info{version}`, and `oxiwatch_start_time_seconds`
- Example Grafana dashboard at `docs/grafana-dashboard.json`
- Unit test suite across all packages (parser, config, storage, notifier, metrics, report, scheduler, journal, geoip, daemon, version); core logic packages now 80-100% covered
- GitHub Actions CI (`go vet` + `go test -race` with coverage) that auto-updates the README coverage badge; new `make test-race` / `make cover` / `make cover-html` targets

### Security
- Installer now writes `/etc/oxiwatch/config.json` as `0600` (was `0644`) so bot tokens, the Matrix access token, and the SMTP password are no longer world-readable
- Matrix access token is now sent in an `Authorization: Bearer` header instead of the URL query string, preventing it from leaking into error logs, homeserver access logs, or proxies
- Hardened the systemd unit (`NoNewPrivileges`, `ProtectSystem=strict`, empty capability set, `SystemCallFilter=@system-service`, namespace/address-family restrictions, etc.)
- Metrics HTTP server now sets read/write/idle timeouts to resist slow-client resource exhaustion
- GeoIP downloads use a bounded HTTP timeout so a hung server can't block daemon startup
- Journal reader tolerates long lines (1 MB) instead of aborting and stopping monitoring

### Fixed
- Matrix messages rendered on a single line because HTML ignores newlines. The formatted body now converts newlines to `<br>` (the plain-text body is unchanged)

## v0.3.0 - 2026-05-29

### Added
- Universal notification architecture: a channel-agnostic `Notifier` interface with a manager that formats each message once and fans it out to every configured channel (adding a new channel is now a single file)
- Matrix notification channel via the client-server API (`m.room.message`), sending both a plain-text body and an HTML formatted body
- Email (SMTP) notification channel: HTML mail over STARTTLS on the submission port, with support for multiple recipients
- Per-channel `telegram_enabled` / `matrix_enabled` / `email_enabled` toggles to disable or re-enable a channel without clearing its credentials (and matching `OXIWATCH_*_ENABLED` environment overrides)
- Full example configuration at `docs/config.json.example`, installed to `/etc/oxiwatch/config.json.example`

### Changed
- `send-test` now delivers to every configured channel and reports which ones were used
- Interactive installer now loops over Telegram, Matrix and Email, prompting only for the channels you choose to set up
- Daemon now requires at least one notification channel to be configured and enabled, and fails on start otherwise

## v0.2.8 - 2026-03-25

### Fixed
- Failed SSH login attempts not being captured on systems running OpenSSH 10.0+ (added `sshd-auth` to journal syslog identifier filter)
- Daily report showing raw MarkdownV2 escape characters in Telegram (switched report formatting from MarkdownV2 to HTML to match the notifier's parse mode)
- Failed attempts not counted when attackers disconnect without password attempt (added parsing for `Invalid user` and pre-auth disconnect messages)
