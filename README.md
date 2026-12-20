<div align="center">

<img src="docs/assets/banner.png" alt="OxiWatch SSH login monitor with Telegram, Matrix and email alerts for Linux" width="100%">

# OxiWatch

### SSH login monitor with instant Telegram, Matrix and email alerts for Linux servers

Know the moment someone logs into your server over SSH, and get a daily report of every brute-force attempt that didn't get in.

[![CI](https://github.com/oxisoft/oxiwatch/actions/workflows/ci.yml/badge.svg)](https://github.com/oxisoft/oxiwatch/actions/workflows/ci.yml)
[![Coverage](https://img.shields.io/badge/coverage-91.6%25-brightgreen)](https://github.com/oxisoft/oxiwatch/actions/workflows/ci.yml)
[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/oxisoft/oxiwatch/badge)](https://scorecard.dev/viewer/?uri=github.com/oxisoft/oxiwatch)
[![Latest release](https://img.shields.io/github/v/release/oxisoft/oxiwatch?sort=semver&color=2ea44f)](https://github.com/oxisoft/oxiwatch/releases)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.26%2B-00ADD8?logo=go&logoColor=white)](go.mod)
[![Platform](https://img.shields.io/badge/platform-Linux%20%2F%20systemd-333)](#requirements)

**[Website](https://oxiwatch.oxisoft.io) · [Install](#quick-install) · [Configuration](#configuration) · [FAQ](#faq)**

</div>

---

OxiWatch is a lightweight, self-hosted SSH login monitor for Debian and Ubuntu servers. It watches the systemd journal in real time and sends an instant notification (via Telegram, Matrix, or email) every time someone logs in over SSH. Each morning it sends a report of the failed login attempts from the day before: who tried, how often, and where they came from (GeoIP). It's an easy way to keep an eye on brute-force activity.

It's a single Go binary, runs as a systemd service, stores history in SQLite, and needs nothing more than a Telegram bot, a Matrix room, or an SMTP account to start alerting. Enable as many channels as you like.

<div align="center">
<!-- Screenshot: re-enable once docs/assets/telegram-alert.png exists (see docs/assets/README.md).
<img src="docs/assets/telegram-alert.png" alt="OxiWatch SSH login alert and daily failed-attempt report in Telegram" width="420">
-->
</div>

## Table of contents

- [Why OxiWatch](#why-oxiwatch)
- [Features](#features)
- [OxiWatch and fail2ban](#oxiwatch-and-fail2ban)
- [Requirements](#requirements)
- [Quick install](#quick-install)
- [Install from .deb](#install-from-deb)
- [Upgrading](#upgrading)
- [Install from source](#install-from-source)
- [Configuration](#configuration)
- [Usage](#usage)
- [GeoIP setup](#geoip-setup)
- [Telegram bot setup](#telegram-bot-setup)
- [Matrix setup](#matrix-setup)
- [Email setup](#email-setup)
- [Prometheus metrics](#prometheus-metrics)
- [FAQ](#faq)
- [Contributing](#contributing)
- [Related](#related)
- [About](#about)

## Why OxiWatch

If you run a Linux server exposed to the internet, SSH is constantly probed. Most of the time you only find out something happened when you go digging through `journalctl` or `/var/log/auth.log` after the fact. OxiWatch flips that around: it tells you *as it happens*.

Use OxiWatch to:

- **Get an alert the instant someone logs in over SSH**, via Telegram, Matrix, or email, with the username, source IP, and country.
- **Choose your notification channel:** Telegram, a Matrix room, email, or several at once.
- **Monitor SSH logins across one or many Linux servers** from a single chat, room, or inbox.
- **Catch SSH brute-force attacks** with a daily summary of failed login attempts and your top attackers.
- **See where login attempts come from** with built-in GeoIP geolocation (no API key required).
- **Keep an audit trail** of successful logins in a local SQLite database with configurable retention.
- **Replace fragile log-tailing scripts** with one maintained binary that survives reboots and updates itself.

If you've ever searched for "*how to get a Telegram notification on SSH login*", "*monitor SSH logins on a Linux server*", or "*alert me when someone SSHes into my server*", that's exactly what OxiWatch does.

## Features

- **Real-time SSH login monitoring** via the systemd journal (`journalctl -u ssh`)
- **Instant alerts via Telegram, Matrix, or email** for every successful SSH login (enable one or several channels)
- **Quiet list** for known addresses: no alert when you log in from home or the office, but every login still counts in reports
- **Daily reports of failed login attempts** with top attacker IPs and counts
- **GeoIP geolocation** of source IPs (optional, DB-IP Lite, no registration or license key)
- **SQLite storage** with configurable retention
- **systemd integration:** runs as a service, starts on boot
- **Self-upgrade** from GitHub releases (`oxiwatch upgrade`)
- **Single static binary**, no runtime dependencies
- Works on **Debian, Ubuntu, and other Debian-based** distributions

## OxiWatch and fail2ban

**OxiWatch is not a replacement for [fail2ban](https://github.com/fail2ban/fail2ban). It complements it, and the two run fine on the same machine.**

| | fail2ban | OxiWatch |
|---|---|---|
| Role | **Prevention:** bans IPs after repeated failures | **Visibility:** alerts you to logins and summarizes attacks |
| Acts on | Failed attempts (firewall bans) | Successful logins (instant alert) + failed attempts (daily report) |
| Notifies you | Not out of the box | Telegram, Matrix or email, in real time |
| Tells you *who got in* | No | Yes |

fail2ban blocks the brute-forcers; OxiWatch tells you the moment an authorized (or unauthorized) user actually gets a shell, and gives you the morning rundown of what was thrown at the box. Run both: fail2ban keeps attackers out, OxiWatch keeps you informed.

## Requirements

- Linux with **systemd** (tested on Debian 12/13; works on Ubuntu and other Debian-based systems)
- At least one notification channel: a **Telegram bot token and chat ID** ([setup below](#telegram-bot-setup)), a **Matrix homeserver/room/access token**, and/or an **SMTP account** for email
- Go 1.26+ *(only if building from source)*

## Quick install

Run the following command to install OxiWatch:

```bash
curl -fsSL https://raw.githubusercontent.com/oxisoft/oxiwatch/main/scripts/install.sh | sudo bash
```

**If you get a "Cannot read from terminal" error**, download and run separately:

```bash
curl -fsSL https://raw.githubusercontent.com/oxisoft/oxiwatch/main/scripts/install.sh -o install.sh
sudo bash install.sh
```

The installer will:

- Download the latest release for your architecture and verify it against the release's SHA-256 `checksums.txt` (it refuses to install on a mismatch)
- Walk you through each notification channel (Telegram, Matrix, email) and prompt for the ones you choose to enable
- Ask if you want GeoIP geolocation enabled
- Ask whether to expose Prometheus metrics and on which address
- Create the configuration file (`/etc/oxiwatch/config.json`, mode 600, owned by the `oxiwatch` service user; tokens and passwords are not shown while you type them)
- Install and enable the systemd service

After installation, check the service status:

```bash
sudo systemctl status oxiwatch
```

## Install from .deb

Releases after v0.4.11 also ship a Debian package per architecture (`oxiwatch_X.Y.Z_amd64.deb`, `oxiwatch_X.Y.Z_arm64.deb`), for admins who want `apt`/`dpkg` to own the install. The package contains the same attested binary as the release (`/usr/bin/oxiwatch`), the hardened systemd unit, `/etc/oxiwatch/config.json.example` and the `oxiwatch(1)` manual page (`man oxiwatch`). It creates the `oxiwatch` system user and the directories exactly like the installer, and enables the unit; it starts the service only once `/etc/oxiwatch/config.json` exists, since that file holds your tokens.

```bash
V=X.Y.Z; A=amd64   # or arm64
curl -fsSLO "https://github.com/oxisoft/oxiwatch/releases/download/v$V/oxiwatch_${V}_$A.deb"
curl -fsSLO "https://github.com/oxisoft/oxiwatch/releases/download/v$V/checksums.txt"
sha256sum -c --ignore-missing checksums.txt
gh attestation verify "oxiwatch_${V}_$A.deb" --repo oxisoft/oxiwatch   # optional, needs the GitHub CLI
sudo apt install "./oxiwatch_${V}_$A.deb"

# Configure, then start
sudo install -m 600 -o oxiwatch -g oxiwatch /etc/oxiwatch/config.json.example /etc/oxiwatch/config.json
sudo editor /etc/oxiwatch/config.json
sudo oxiwatch config validate
sudo systemctl start oxiwatch
```

Upgrade by installing the newer `.deb` the same way. `oxiwatch upgrade` refuses on a .deb install (it would overwrite a file dpkg owns) and prints the exact `curl` + `apt install` commands for the latest release; `oxiwatch version` shows the same hint when an update is out. `apt remove oxiwatch` keeps your config and login history; `apt purge oxiwatch` deletes `/etc/oxiwatch`, `/var/lib/oxiwatch` and the `oxiwatch` user. A server set up with the installer has its unit in `/etc/systemd/system`, which overrides the packaged one: remove `/usr/local/bin/oxiwatch` and that unit file before switching to the package. Every change to the packaging is built, checked with lintian and install/remove/purge-tested in a Debian container in CI.

## Upgrading

Installed with `install.sh` (binary in `/usr/local/bin`), OxiWatch upgrades itself to the latest release:

```bash
sudo oxiwatch upgrade
sudo systemctl restart oxiwatch
```

The new binary is checked against the release's `checksums.txt` before it replaces the old one. When the installer put the manual page in `/usr/local/share/man/man1/oxiwatch.1.gz`, `upgrade` refreshes it too, also checksum-verified; a problem with the page is only a warning, the binary upgrade stands.

Installed from the `.deb`, upgrade with apt instead (see [Install from .deb](#install-from-deb)): `oxiwatch upgrade` detects the package (the binary is `/usr/bin/oxiwatch` and dpkg lists it), writes nothing and prints the commands to run.

Daily reports will notify you when a new version is available.

### Verify a release

Every release from v0.4.9 on ships `checksums.txt` plus a signed GitHub build provenance attestation for both binaries and the checksum file. It proves the files were built by this repository's release workflow from the tagged commit, so a tampered release asset fails the check even if its checksum file was swapped too.

```bash
# Checksum (both files from the same release)
sha256sum -c --ignore-missing checksums.txt

# Provenance (needs the GitHub CLI)
gh attestation verify oxiwatch-linux-amd64 --repo oxisoft/oxiwatch
```

Releases after v0.4.10 also attach the signed sigstore bundle itself as `oxiwatch-vX.Y.Z.intoto.jsonl`, so the provenance can be checked against the downloaded bundle instead of GitHub's attestation store:

```bash
gh attestation verify oxiwatch-linux-amd64 --bundle oxiwatch-vX.Y.Z.intoto.jsonl --repo oxisoft/oxiwatch
```

Releases after v0.4.10 also ship an SPDX SBOM per binary (`oxiwatch-vX.Y.Z-linux-<arch>.sbom.json`), listing the Go version and every module version compiled into it, with a signed SBOM attestation for the binary. Check that the SBOM belongs to the binary you downloaded:

```bash
gh attestation verify oxiwatch-linux-amd64 --repo oxisoft/oxiwatch --predicate-type https://spdx.dev/Document/v2.3
```

Builds are reproducible: anyone can rebuild a release from its tag and get byte-identical binaries. `scripts/verify-reproducible.sh` clones the tag, builds linux/amd64 and linux/arm64 with the release workflow's exact flags (`CGO_ENABLED=0`, `-trimpath`, `-buildvcs=true`, same `-ldflags`) and the Go version recorded in the published binary (fetched via `GOTOOLCHAIN`), then compares the SHA-256 with the release's `checksums.txt`. It needs git, curl and any Go 1.21 or newer. The release workflow runs the same check in a fresh runner after publishing, so a release that cannot be reproduced turns CI red.

```bash
git clone https://github.com/oxisoft/oxiwatch && cd oxiwatch
scripts/verify-reproducible.sh v0.4.11
# MATCH    linux/amd64 b55d7dd1...
# MATCH    linux/arm64 f13a9ea1...
# RESULT: v0.4.11 rebuilt byte-identical with go1.27.4
```

## Install from source

```bash
# Build
make build

# Install binary and create directories
sudo make install

# Create config file
sudo cp /etc/oxiwatch/config.json.example /etc/oxiwatch/config.json
sudo nano /etc/oxiwatch/config.json

# Install and enable systemd service
sudo make install-service
sudo systemctl enable oxiwatch
sudo systemctl start oxiwatch
```

## Configuration

A full example with every option is in [`docs/config.json.example`](docs/config.json.example)
(also installed to `/etc/oxiwatch/config.json.example`).

Create `/etc/oxiwatch/config.json`:

```json
{
  "telegram_bot_token": "123456:ABC...",
  "telegram_chat_id": "-100123...",
  "server_name": "",
  "timezone": "Europe/Zurich",
  "geoip_enabled": true,
  "geoip_database_path": "/var/lib/oxiwatch/dbip-city-lite.mmdb",
  "database_path": "/var/lib/oxiwatch/oxiwatch.db",
  "daily_report_enabled": true,
  "daily_report_time": "08:00",
  "daily_report_timezone": "UTC",
  "retention_days": 90,
  "log_level": "info"
}
```

### Notification channels

OxiWatch delivers the same information (login alerts, daily reports, startup/shutdown
notices) to one or more channels. **At least one channel must be active**, or the
daemon refuses to start. A channel becomes active once all of its fields are set; configure
as many as you like.

Each channel can be toggled with a `*_enabled` flag (`telegram_enabled`, `matrix_enabled`,
`email_enabled`) **without clearing its credentials**. Set it to `false` to pause a channel
and `true` (or remove the flag) to resume it. When the flag is omitted, a fully configured
channel is enabled by default.

```json
{
  "telegram_bot_token": "123456:ABC...",
  "telegram_chat_id": "-100123...",

  "matrix_homeserver": "https://chat.example.ch",
  "matrix_room_id": "!roomid:chat.example.ch",
  "matrix_access_token": "syt_...",

  "email_smtp_url": "smtp://mail.example.ch:587",
  "email_from": "report@example.ch",
  "email_to": ["alerts@example.ch"],
  "email_username": "report@example.ch",
  "email_password": "secret"
}
```

- **Telegram:** bot API, HTML-formatted messages.
- **Matrix:** posts to the room via the client-server API (spec v3 `PUT .../send/m.room.message/{txnId}`,
  a fresh transaction id per message, so a retried request is never posted twice), with both a
  plain-text `body` and an HTML `formatted_body`. Messages are sent unencrypted: use a room
  without end-to-end encryption.
- **Email:** HTML mail over SMTP with STARTTLS on the submission port (587 by default).
  `email_to` is a list and may contain several recipients.

### Configuration options

| Option | Description | Default |
|--------|-------------|---------|
| `telegram_enabled` | Toggle Telegram without clearing credentials | true (when configured) |
| `telegram_bot_token` | Telegram bot token | - |
| `telegram_chat_id` | Telegram chat ID | - |
| `matrix_enabled` | Toggle Matrix without clearing credentials | true (when configured) |
| `matrix_homeserver` | Matrix homeserver URL (e.g. `https://chat.example.ch`) | - |
| `matrix_room_id` | Matrix room ID (e.g. `!abc:chat.example.ch`) | - |
| `matrix_access_token` | Matrix access token | - |
| `email_enabled` | Toggle Email without clearing credentials | true (when configured) |
| `email_smtp_url` | SMTP URL (e.g. `smtp://mail.example.ch:587`) | - |
| `email_from` | Sender address | - |
| `email_to` | List of recipient addresses | - |
| `email_username` | SMTP auth username | - |
| `email_password` | SMTP auth password | - |
| `server_name` | Server name for notifications | hostname |
| `timezone` | IANA timezone for notification timestamps (e.g. `Europe/Zurich`). UTC is shown in brackets alongside it | UTC |
| `geoip_enabled` | Enable GeoIP lookup | true |
| `geoip_database_path` | Path to DB-IP database | /var/lib/oxiwatch/dbip-city-lite.mmdb |
| `database_path` | Path to SQLite database | /var/lib/oxiwatch/oxiwatch.db |
| `daily_report_enabled` | Enable daily reports | true |
| `daily_report_time` | Time to send daily report | 08:00 |
| `daily_report_timezone` | Timezone for daily report | UTC |
| `retention_days` | Days to keep records | 90 |
| `log_level` | Log level (debug, info, warn, error) | info |
| `metrics_enabled` | Expose a Prometheus `/metrics` endpoint | false |
| `metrics_listen` | Address the metrics endpoint binds to | 127.0.0.1:9184 |
| `quiet_ips` | Known addresses whose logins send no alert, see [Quiet list](#quiet-list) | - |

All options except `quiet_ips` can be overridden via environment variables with the `OXIWATCH_` prefix (e.g., `OXIWATCH_TELEGRAM_BOT_TOKEN`).

### Quiet list

If you log in from the same places every day, an alert for each login is noise. Put those
addresses on the quiet list: logins from them send no instant alert, but they are still
stored, counted in the daily report (`Successful logins: 12 (9 quiet)`), listed by
`oxiwatch stats logins` with their label, and counted in the `oxiwatch_alerts_suppressed_total`
metric.

```bash
# Only alex is quiet from this address; root from the same address still alerts
sudo oxiwatch quiet add 203.0.113.7 --user alex --label "Alex home"

# A whole range, any user, for 30 days (or --expires 2026-12-31)
sudo oxiwatch quiet add 198.51.100.0/24 --label "Office" --expires 30d

oxiwatch quiet list                          # entries, expiry, last match
oxiwatch quiet check 203.0.113.7 --user root # would this login alert?
sudo oxiwatch quiet remove "Office"          # by number, address or label
sudo oxiwatch quiet prune                    # drop expired entries
```

The list lives in `config.json`, so you can also edit it by hand or manage it with Ansible:

```json
"quiet_ips": [
  {"ip": "203.0.113.7", "user": "alex", "label": "Alex home"},
  {"ip": "198.51.100.0/24", "label": "Office", "expires": "2026-12-31"}
]
```

- `ip`: a single IPv4/IPv6 address or a CIDR range. Required.
- `user`: only this username is quiet. Without it, **any** user from the address is quiet,
  root included, so set it whenever you can.
- `label`: name shown in reports and logs. Defaults to the address. Labels must be unique.
- `expires`: last day the entry applies (in the configured `timezone`). Expired entries stay
  in the file but no longer match until `oxiwatch quiet prune` removes them.

The `quiet` commands change only the `quiet_ips` key and keep the rest of the file, its
permissions and owner as they were. The running daemon reloads the list within 5 seconds of
any change to the file (or at once on `systemctl reload oxiwatch`), with no restart. If the
edited list is invalid, the daemon logs an error and keeps using the previous list. Other
settings still need `systemctl restart oxiwatch`.

## Usage

`oxiwatch help` lists the commands; `man oxiwatch` has the full reference (installed by the .deb and, for releases after v0.4.12, by the installer).

```bash
# Run daemon in foreground
oxiwatch daemon -f

# Show today's statistics
oxiwatch stats today

# Generate report for last 7 days
oxiwatch stats report -d 7

# Show successful logins
oxiwatch stats logins -d 30

# Update GeoIP database
oxiwatch geoip update

# Show GeoIP database status
oxiwatch geoip status

# Troubleshoot location detection for a specific IP (verbose)
oxiwatch geoip lookup 8.8.8.8

# Manage the quiet list (logins that send no alert)
oxiwatch quiet list
sudo oxiwatch quiet add 203.0.113.7 --user alex --label "Alex home"

# Run retention cleanup manually
oxiwatch cleanup

# Validate configuration
oxiwatch config validate

# Show active configuration (secrets masked)
oxiwatch config show

# Send test Telegram message
oxiwatch send-test

# Self-upgrade to latest release
sudo oxiwatch upgrade

# Show version
oxiwatch version
```

## GeoIP setup

OxiWatch uses the **DB-IP Lite** database for IP geolocation. No registration or license key is required.

The database is downloaded automatically on first run and updated monthly (on the last day of each month).

To manually update the database:

```bash
oxiwatch geoip update
```

To check the database status:

```bash
oxiwatch geoip status
```

To troubleshoot why a specific IP has no location, run a verbose lookup. It
prints the database path/size/build date, whether the database opens, and the
full decoded record:

```bash
oxiwatch geoip lookup 83.6.42.41
```

If this reports that the database failed to open (corrupt/truncated), re-download
it with `sudo oxiwatch geoip update` and restart the service.

## Telegram bot setup

1. Create a bot with [@BotFather](https://t.me/BotFather)
2. Get your chat ID (send a message to [@userinfobot](https://t.me/userinfobot))
3. Add the bot token and chat ID to your config (`telegram_bot_token`, `telegram_chat_id`)
4. Test with `oxiwatch send-test`

## Matrix setup

OxiWatch posts to a Matrix room using the client-server API, so it works with any
homeserver (Synapse, Dendrite, a hosted server, etc.).

1. Create (or pick) a room and invite the account OxiWatch will post as. The room must be
   **unencrypted**: OxiWatch sends plain events, which clients do not show in an encrypted room.
2. Get the **room ID**. In Element: *Room settings → Advanced → Internal room ID* (looks like `!abcd1234:your.server`).
3. Get an **access token** for the posting account. In Element: *Settings → Help & About → Advanced → Access Token*, or log in via the API:
   ```bash
   curl -XPOST 'https://your.server/_matrix/client/v3/login' \
     --data '{"type":"m.login.password","identifier":{"type":"m.id.user","user":"oxiwatch"},"password":"..."}'
   ```
4. Add `matrix_homeserver` (e.g. `https://your.server`), `matrix_room_id`, and `matrix_access_token` to your config.
5. Test with `oxiwatch send-test`.

> Access tokens don't expire until you log the session out, so keep the token secret and avoid logging out that session from another client.

## Email setup

OxiWatch sends HTML email over SMTP with STARTTLS on the submission port (587 by default).

1. Use an account that can send mail (a mailbox or relay account on your provider).
2. Add the email fields to your config:
   - `email_smtp_url`: e.g. `smtp://mail.example.ch:587`
   - `email_from`: sender address
   - `email_to`: list of recipients, e.g. `["alerts@example.ch"]`
   - `email_username` / `email_password`: SMTP authentication
3. Test with `oxiwatch send-test`.

> Tip: keep `/etc/oxiwatch/config.json` readable only where needed, since it holds the SMTP password. Set permissions with `chmod 600` if you store credentials there.

## Prometheus metrics

OxiWatch can expose its SSH activity as Prometheus metrics. Enable it in the config:

```json
{
  "metrics_enabled": true,
  "metrics_listen": "127.0.0.1:9184"
}
```

This serves an HTTP `/metrics` endpoint. Every `oxiwatch_*` series carries a constant
`server` label (taken from `server_name`), so a single Prometheus can scrape many hosts
and tell them apart.

| Metric | Type | Labels | Meaning |
|--------|------|--------|---------|
| `oxiwatch_ssh_login_attempts_total` | counter | `server`, `result`, `method` | SSH auth attempts (`result` = success/failure) |
| `oxiwatch_ssh_invalid_user_attempts_total` | counter | `server` | Attempts for non-existent users |
| `oxiwatch_ssh_attempts_by_country_total` | counter | `server`, `country` | Attempts by source country (GeoIP) |
| `oxiwatch_build_info` | gauge | `server`, `version` | Running version (value is always 1) |
| `oxiwatch_start_time_seconds` | gauge | `server` | Daemon start time (Unix seconds) |
| `oxiwatch_alerts_suppressed_total` | counter | `server` | Successful logins whose alert the [quiet list](#quiet-list) suppressed |

> **Security:** the endpoint is unauthenticated. Keep it bound to `127.0.0.1` (or a private
> interface) and scrape it over a trusted network or behind a reverse proxy. Don't expose it
> to the internet. By convention, **usernames and source IPs are deliberately *not* metric
> labels** to avoid Prometheus cardinality blow-up; that detail lives in the SQLite history.

Example Prometheus scrape config:

```yaml
scrape_configs:
  - job_name: oxiwatch
    static_configs:
      - targets: ["server-1.example.ch:9184", "server-2.example.ch:9184"]
```

A ready-to-import **Grafana dashboard** is provided at
[`docs/grafana-dashboard.json`](docs/grafana-dashboard.json). Import it in Grafana and pick
your Prometheus data source.

## FAQ

### How do I get a Telegram notification when someone logs into my server over SSH?

Install OxiWatch, point it at a Telegram bot, and it sends an instant message on every successful SSH login, including the username, source IP, and country. See [Quick install](#quick-install).

### Can I get SSH alerts on Matrix or by email instead of Telegram?

Yes. OxiWatch supports Telegram, Matrix, and email as notification channels, and you can enable any combination of them. Every active channel receives the same alerts and daily reports. See [Matrix setup](#matrix-setup) and [Email setup](#email-setup).

### Can I send notifications to more than one channel at once?

Yes. Configure as many channels as you like; each one gets the full set of notifications. A channel can be paused at any time with its `*_enabled` flag without deleting its credentials. At least one channel must be active or the daemon won't start.

### Does OxiWatch replace fail2ban?

No. fail2ban *blocks* repeated failed attempts; OxiWatch *tells you* who actually logged in and gives you a daily summary of attacks. They solve different problems and run together on the same machine. See [OxiWatch and fail2ban](#oxiwatch-and-fail2ban).

### Which Linux distributions are supported?

Any Debian-based distribution with systemd. It's tested on Debian 12 and 13 and works on Ubuntu and derivatives. SSH events are read from the systemd journal, so a `journald`-based system is required.

### Does it work with OpenSSH 10.0+?

Yes. OxiWatch tracks the `sshd`, `sshd-session`, and `sshd-auth` syslog identifiers, so successful logins and failed attempts are captured on newer OpenSSH releases as well.

### How does OxiWatch detect SSH logins?

It reads the systemd journal in real time (`journalctl -u ssh`) and parses sshd authentication messages. No log files to tail, no PAM hooks to install.

### Is a GeoIP API key required?

No. OxiWatch uses the free DB-IP Lite database and downloads/updates it automatically. No account, key, or license is needed.

### Does it monitor failed SSH login attempts too?

Yes. Failed attempts (including invalid users and pre-auth disconnects) are recorded and summarized in a daily Telegram report with the top attacker IPs.

### Can I stop alerts for my own logins from home or the office?

Yes. Add the address or range to the [quiet list](#quiet-list), ideally restricted to your username: `sudo oxiwatch quiet add 203.0.113.7 --user alex --label "Home"`. Those logins send no alert but still appear in the daily report and login history, and a login by any other user from the same address still alerts.

### Can I monitor multiple servers in one Telegram chat?

Yes. Install OxiWatch on each server and point them at the same chat. Set `server_name` so each alert is clearly labeled.

### Where is login history stored?

In a local SQLite database (`/var/lib/oxiwatch/oxiwatch.db` by default) with configurable retention via `retention_days`.

### Is OxiWatch free and open source?

Yes, it's MIT licensed. See the [LICENSE](LICENSE).

## Contributing

Bug reports, feature ideas and pull requests are welcome:

- **Bugs and ideas:** [open an issue](https://github.com/oxisoft/oxiwatch/issues/new/choose) (bug report and feature request forms).
- **Code:** read [CONTRIBUTING.md](CONTRIBUTING.md) for the build and test commands, the pull request process and what a change needs (tests for new behaviour, `go vet`, staticcheck and CI green).
- **Security problems:** report them privately, see [SECURITY.md](SECURITY.md).

## Related

- **[HeartGlitch](https://heartglitch.com/)**: cron job and uptime monitoring. OxiWatch tells you
  who logged in; HeartGlitch tells you when a job did not run or a site went down.
- **[OxiTalk](https://oxitalk.com/)**: open-source Matrix chat app, a place to read OxiWatch's
  Matrix alerts.
- **[MnemoSSH](https://oxisoft.io/open-source/mnemossh/)**: back up your SSH key as 24 words.

## About

Developed by [OxiSoft](https://oxisoft.io). We build backend systems with Go and Rust, and cross-platform apps with Flutter.

## License

[MIT](LICENSE)
