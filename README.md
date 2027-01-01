# Tracelet

[![CI](https://github.com/traceletsh/tracelet/actions/workflows/ci.yml/badge.svg)](https://github.com/traceletsh/tracelet/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/traceletsh/tracelet)](https://github.com/traceletsh/tracelet/releases)
[![License: AGPL-3.0](https://img.shields.io/github/license/traceletsh/tracelet)](LICENSE)

**Open-source error tracking without headaches.**

Errors, traces, logs and cron monitoring for small teams, solo developers and indie builders. A
self-hosted alternative to Sentry that works with the Sentry SDKs you already use.

[Website](https://tracelet.sh) · [Docs](https://docs.tracelet.sh) ·
[Coming from Sentry](https://docs.tracelet.sh/coming-from-sentry/)

> [!WARNING]
> Tracelet is in early development.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/issue-dark.png">
  <img alt="An issue in Tracelet, showing the failing code, its frequency and what its events share" src="docs/screenshots/issue-light.png">
</picture>

## Features

- **Sentry SDK compatible.** Point an existing Sentry SDK at Tracelet by changing the DSN.
- **OpenTelemetry native.** Send OTLP traces and logs over HTTP or gRPC.
- **Issues and triage.** The failing code and its impact on one page, ready to assign or resolve.
- **Traces and logs.** Follow a request across services, with the logs it wrote and the errors it
  hit.
- **Crons.** Know when a scheduled job fails or does not run on time.
- **Uptime.** Know when a website or API goes down, with its response time and downtime.
- **Release health.** Crash-free sessions and users for each release.
- **Source maps.** Stack traces from minified JavaScript show your original code.
- **Alerts.** Email, Slack, Discord and webhook notifications for new issues, regressions and
  spikes, plus a weekly summary.
- **Scrubbing.** Passwords, tokens and card numbers are removed before storage, by default.
- **Simple to run.** A single container, backed by SQLite, Postgres or ClickHouse.
- **Open source.** Licensed under AGPL-3.0 and free to self-host.

## Quick start

With Docker:

```sh
docker run -d --name tracelet -p 8080:8080 -p 4317:4317 -v tracelet-data:/data ghcr.io/traceletsh/tracelet
```

Or with Docker Compose, from a clone of this repository:

```sh
docker compose up -d
```

Open <http://localhost:8080>, create a project and follow its setup guide for a Sentry SDK or
OpenTelemetry.
Binaries for Linux and macOS are on the [releases page](https://github.com/traceletsh/tracelet/releases).
The [docs](https://docs.tracelet.sh) cover setup, configuration and upgrades.

## Development

You need Go 1.27+ and Node.js 22+. Then:

```sh
corepack enable pnpm
make web-install   # install frontend dependencies
make dev           # run the backend and the frontend dev server: http://localhost:5173
make check         # lint and test everything
make build         # build ./bin/tracelet with the web UI embedded
```

## License

Tracelet is licensed under the [GNU Affero General Public License v3.0](LICENSE). You can use,
modify and self-host it freely; if you offer a modified version to others as a network service,
you must share your changes under the same license.
