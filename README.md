# Tracelet

**Open-source error tracking and observability for small teams, solo developers and indie builders.**

Tracelet tells you what broke, who it affects and what changed. It works with the Sentry SDKs you
already use, speaks OpenTelemetry natively, and runs anywhere from a $5 VPS to the cloud.

> [!WARNING]
> Tracelet is in early development.

## Why Tracelet

- **Works with Sentry SDKs.** Point the Sentry SDK you already use at Tracelet by changing the DSN.
- **OpenTelemetry native.** Send OTLP traces, logs and metrics.
- **Made for humans.** "Checkout is failing for 3% of users since v1.4.2" beats a wall of stack traces. Everyone on the team gets it.
- **Up and running in a minute.** One container, nothing else to install. SQLite, Postgres or ClickHouse: pick what fits.
- **Open source.** AGPL-3.0. Self-host it for free, forever. A hosted version is at [tracelet.sh](https://tracelet.sh).

## Quick start

With Docker Compose:

```sh
git clone https://github.com/tracelet-sh/tracelet.git
cd tracelet
docker compose up -d
```

Then open <http://localhost:8080>.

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
