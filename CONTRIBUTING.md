# Contributing to OxiWatch

Thanks for helping. OxiWatch is a small project maintained by [OxiSoft](https://oxisoft.io);
bug reports, ideas and pull requests are all welcome.

## Ways to help

- **Report a bug:** open an issue with the [bug report form](https://github.com/oxisoft/oxiwatch/issues/new?template=bug_report.yml).
  Include the OxiWatch version (`oxiwatch version`), your distribution and OpenSSH version,
  and the relevant lines from `journalctl -u oxiwatch` (remove tokens, passwords and IP
  addresses you do not want to publish).
- **Suggest a feature:** open an issue with the [feature request form](https://github.com/oxisoft/oxiwatch/issues/new?template=feature_request.yml).
  Say what problem it solves for you; a short use case helps more than a design.
- **Security problems:** never in a public issue. Follow [SECURITY.md](SECURITY.md)
  (GitHub private vulnerability reporting, or security@oxisoft.io).
- **Questions:** open an issue; all discussion happens in the public issue tracker so it can
  be searched and linked later.

We read every issue and aim to answer within a week, security reports within 3 working days.

## How contributions work

1. For anything bigger than a small fix, open an issue first so we can agree on the approach
   before you spend time on it.
2. Fork the repository and create a branch from `main`.
3. Make your change, with tests (see below), and update `README.md` and the
   `Unreleased` section of `CHANGELOG.md` when users will notice the change.
4. Open a pull request against `main`. CI must be green. A maintainer reviews every pull
   request; we may ask for changes before merging.
5. Maintainers merge and cut releases. Every release has human-written notes in the
   [CHANGELOG](CHANGELOG.md) and on the [releases page](https://github.com/oxisoft/oxiwatch/releases).

By contributing you agree that your contribution is licensed under the project's
[MIT License](LICENSE).

## Development setup

You need Go (the version in `go.mod` or newer), `make` and git, on Linux. Everything else is
fetched by Go.

```bash
git clone https://github.com/oxisoft/oxiwatch.git
cd oxiwatch
make build        # builds ./oxiwatch
make test         # go test ./...
make test-race    # tests with the race detector
make cover        # coverage summary
make lint         # go vet
```

The tests do not need systemd, root or network access: the journal, notifiers and GeoIP
downloads are faked in the tests.

## Requirements for acceptable contributions

- **Tests are required for new behaviour.** Every new feature or bug fix comes with tests in
  the same pull request: a unit test next to the code (`*_test.go`), and a fuzz seed in
  `testdata/fuzz` when you touch the log parser or the quiet list. A bug fix should include a
  test that fails without the fix. Pull requests that lower coverage of the changed package
  without a reason will be asked for tests. CI fails when the total statement coverage
  (`go test -coverprofile` over `./...`) drops below **85%**; the floor sits a little under the
  current value and is only ever raised.
- **Code style:** standard Go. Code must be `gofmt`-formatted and pass `go vet`,
  [staticcheck](https://staticcheck.dev) and [govulncheck](https://go.dev/blog/govulncheck);
  CI runs all of them, plus CodeQL, on every pull request. Fix warnings rather than silencing
  them.
- **Shell and workflows:** `scripts/install.sh` must pass `shellcheck -S style` and the
  workflows must pass `actionlint` (both run in CI). Pin new GitHub Actions to a full commit SHA.
- **Dependencies:** prefer the Go standard library. A new dependency needs a reason in the pull
  request.
- **Security:** treat everything read from the journal as untrusted input (user names are chosen
  by the remote client). Never log or print secrets from the config. Use the Go standard
  library's `crypto/*` and `net/http` TLS; do not add custom cryptography or disable certificate
  checks.
- **Commits:** small, focused commits with a message that says what changed and why.

## Code of conduct

Be respectful and constructive. Harassment or personal attacks are not tolerated; maintainers
may remove comments or block accounts that do this.
