---
title: Configuration
description: Every setting Tracelet reads from its environment, with its default.
---

Tracelet reads its settings from environment variables when it starts, so set them with
`docker run -e`, in your Compose file or in the shell. Every setting has a default, so you only set
what you want to change. If a value is invalid, Tracelet lists every bad setting and does not
start.

## Most servers set

| Variable | Set it to |
| --- | --- |
| `TRACELET_PUBLIC_URL` | The address people open Tracelet at, such as `https://tracelet.sh`. |
| `TRACELET_SMTP_HOST`, `TRACELET_SMTP_FROM` | Your mail server and sender, for email alerts and weekly summaries. See [Email](#email). |
| `TRACELET_DATABASE_URL` | A Postgres URL, if you use Postgres instead of the built-in SQLite. |
| `TRACELET_ERRORS_RETENTION_DAYS` | How many days of errors to keep, if 90 is not right for you. |

The rest of this page lists every setting. The defaults suit most servers; change one when you
have a reason to.

## Formats

- **Durations:** a number and a unit, such as `500ms`, `30s`, `15m`, `2h` or `7d`.
- **Sizes:** bytes, or with a unit such as `512KiB`, `20MiB`, `1GB`.
- **Rate limits:** a count and a window of 1s to 24h, such as `10000/1m`. Unset means no limit.
- **Booleans:** `true` or `false`.

Settings an organization can change for itself in the app, such as retention, use these values
as their defaults.

## Server

| Variable | Default | What it does |
| --- | --- | --- |
| `TRACELET_HTTP_HOST` | all interfaces | Address the web app, API and SDK endpoints listen on. |
| `TRACELET_HTTP_PORT` | `8080` | Port they listen on. |
| `TRACELET_PUBLIC_URL` | `http://localhost:8080` | Address people open Tracelet at. Links in emails and alerts use it. |
| `TRACELET_INGEST_URL` | the public URL | Address SDKs send to, and so the host in every DSN. Set it when ingestion has its own hostname. |
| `TRACELET_INGEST_GRPC_URL` | `http://<ingest host>:4317` | Address SDKs send OpenTelemetry over gRPC to. Set it when a proxy sits in front of the gRPC port. |
| `TRACELET_DATA_DIR` | `./data` (`/data` in the image) | Where the SQLite database lives by default. |
| `TRACELET_WEB_ENABLED` | `true` | Serve the web app. Turn it off to run a server for the API and ingestion only. |
| `TRACELET_SERVER_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error`. |
| `TRACELET_SERVER_LOG_FORMAT` | `text` (`json` in the image) | `text` or `json`. |
| `TRACELET_HTTP_READ_HEADER_TIMEOUT` | `10s` | Time a client has to send request headers. |
| `TRACELET_HTTP_READ_TIMEOUT` | `2m` | Time a client has to send a whole request. |
| `TRACELET_HTTP_IDLE_TIMEOUT` | `120s` | How long an idle keep-alive connection stays open. |
| `TRACELET_SHUTDOWN_TIMEOUT` | `15s` | How long a stopping server waits for requests and queued work to finish. |
| `TRACELET_HEALTHCHECK_TIMEOUT` | `5s` | How long `tracelet healthcheck` waits for the server to answer. |

## Database

| Variable | Default | What it does |
| --- | --- | --- |
| `TRACELET_DATABASE_URL` | `sqlite://<data dir>/tracelet.db` | `sqlite://path/to/file.db`, or a Postgres URL such as `postgres://user:password@host:5432/tracelet`. |
| `TRACELET_DATABASE_AUTO_MIGRATE` | `true` | Apply database migrations when the server starts. When off, the server refuses to start with migrations pending; run `tracelet migrate` first. |
| `TRACELET_DATABASE_MAX_OPEN_CONNS` | `10` | Most connections open to Postgres at once. |
| `TRACELET_DATABASE_CONN_MAX_LIFETIME` | `30m` | How long a Postgres connection is reused. |
| `TRACELET_DATABASE_CONNECT_TIMEOUT` | `10s` | How long to wait for the database when connecting. |
| `TRACELET_DATABASE_BUSY_TIMEOUT` | `5s` | How long SQLite waits for a lock before failing a query. |

## Accounts

| Variable | Default | What it does |
| --- | --- | --- |
| `TRACELET_SIGNUP_ENABLED` | `false` | Let anyone create an account. When off, people join through invite links. |
| `TRACELET_LOGIN_SESSION_TTL` | `30d` | How long a login lasts. |
| `TRACELET_PASSWORD_MIN_LENGTH` | `8` | Shortest password accepted. |
| `TRACELET_LOGIN_MAX_ATTEMPTS` | `10` | Failed logins allowed per account within the window, before that account's logins are refused for a while. |
| `TRACELET_LOGIN_WINDOW` | `15m` | The window failed logins are counted in. |
| `TRACELET_INVITE_TTL` | `7d` | How long an invite link stays valid. |
| `TRACELET_LOGIN_MAX_CONCURRENT_HASHES` | `4` | Passwords checked at once. Each takes memory, so this bounds what a burst of logins can use. |

## Ingestion

| Variable | Default | What it does |
| --- | --- | --- |
| `TRACELET_INGEST_MAX_COMPRESSED_SIZE` | `20MiB` | Largest request body an SDK may send. |
| `TRACELET_INGEST_MAX_DECOMPRESSED_SIZE` | `100MiB` | Largest body after decompression. |
| `TRACELET_INGEST_MAX_EVENT_SIZE` | `1MiB` | Largest single event. |
| `TRACELET_INGEST_MAX_CONCURRENT_REQUESTS` | `32` | SDK requests handled at once; others are told to retry. |
| `TRACELET_INGEST_RESERVED_ERROR_REQUESTS` | `8` | Of those, how many are kept for requests that carry errors, so traces and logs cannot crowd errors out. |
| `TRACELET_INGEST_BATCH_WINDOW` | `10ms` | How long accepted events wait to be written together. |
| `TRACELET_INGEST_BATCH_SIZE` | `500` | Most events written together. |
| `TRACELET_INGEST_BUFFER` | `10000` | Requests that may wait to be written; beyond it SDKs are told to retry later. |
| `TRACELET_INGEST_COMMIT_TIMEOUT` | `10s` | How long a write may take before the request fails. |
| `TRACELET_INGEST_KEY_CACHE_TTL` | `30s` | How long client keys are cached, and so how long turning one off takes to apply. |

## Processing

| Variable | Default | What it does |
| --- | --- | --- |
| `TRACELET_PROCESSING_WORKERS` | `1` | Workers that turn incoming events into issues. More workers help when errors come from many projects at once. |
| `TRACELET_PROCESSING_BATCH_SIZE` | `1000` | Events a worker takes at once. |
| `TRACELET_PROCESSING_POLL_INTERVAL` | `1s` | How often idle workers look for events. New events also wake them at once. |
| `TRACELET_PROCESSING_LEASE` | `5m` | How long before work a stopped worker left unfinished is picked up again. |
| `TRACELET_PROCESSING_MAX_ATTEMPTS` | `5` | Tries before an event that fails to process is set aside. |
| `TRACELET_PROCESSING_RETRY_DELAY` | `10s` | Wait before the first retry; it doubles with each try. |
| `TRACELET_PROCESSING_FAILED_RETENTION` | `7d` | How long events that were set aside are kept. |
| `TRACELET_PROCESSING_MAX_CLOCK_SKEW` | `1m` | Events stamped further in the future than this get the time they arrived instead. |
| `TRACELET_PROCESSING_MAX_EVENT_AGE` | `30d` | Events stamped further in the past than this get the time they arrived instead. |
| `TRACELET_PROCESSING_MAX_TAG_VALUES` | `1000` | Distinct values each issue keeps per tag; `-1` for no limit. |
| `TRACELET_ISSUES_SNOOZE_INTERVAL` | `1m` | How often issues ignored until a time are checked. |

## Retention

| Variable | Default | What it does |
| --- | --- | --- |
| `TRACELET_ERRORS_RETENTION_DAYS` | `90` | Days error events are kept. |
| `TRACELET_ERRORS_MAX_EVENTS_PER_ISSUE` | `10000` | Most events kept per issue; older ones go first. |
| `TRACELET_RETENTION_INTERVAL` | `1h` | How often old data is deleted. |
| `TRACELET_TRACES_RETENTION_DAYS` | `30` | Days spans are kept. |
| `TRACELET_LOGS_RETENTION_DAYS` | `14` | Days log records are kept. |

## Traces and logs

| Variable | Default | What it does |
| --- | --- | --- |
| `TRACELET_TRACES_MAX_SPANS` | `1000` | Spans kept of one transaction or batch from a Sentry SDK. |
| `TRACELET_TRACES_MAX_EXPORT_SPANS` | `10000` | Spans kept of one OpenTelemetry export. |
| `TRACELET_TRACES_RATE_LIMIT` | none | Spans a client key may send, for keys without their own limit. |
| `TRACELET_LOGS_MAX_BODY_SIZE` | `8KiB` | Longest log message; longer ones are cut. |
| `TRACELET_LOGS_MAX_ATTRIBUTES` | `128` | Attributes kept per log record. |
| `TRACELET_LOGS_MAX_EXPORT_RECORDS` | `10000` | Records kept of one OpenTelemetry export. |
| `TRACELET_LOGS_RATE_LIMIT` | none | Log records a client key may send, for keys without their own limit. |

## OpenTelemetry

OTLP over HTTP uses the main port. OTLP over gRPC has a port of its own.

| Variable | Default | What it does |
| --- | --- | --- |
| `TRACELET_OTLP_GRPC_ENABLED` | `true` | Accept OTLP over gRPC. |
| `TRACELET_OTLP_GRPC_HOST` | the HTTP host | Address the gRPC port listens on. |
| `TRACELET_OTLP_GRPC_PORT` | `4317` | Port for OTLP over gRPC. It serves plain gRPC; put a proxy in front for TLS. |

## Release health and crons

| Variable | Default | What it does |
| --- | --- | --- |
| `TRACELET_RELEASE_HEALTH_SESSION_TTL` | `24h` | How long a session is remembered after its last update, so its updates count once. |
| `TRACELET_CRONS_CHECK_INTERVAL` | `30s` | How often missed and timed-out cron runs are looked for. |
| `TRACELET_CRONS_MAX_PER_PROJECT` | `100` | Cron monitors that check-ins may create in one project. |

## Uptime checks

| Variable | Default | What it does |
| --- | --- | --- |
| `TRACELET_UPTIME_WORKERS` | `10` | Checks that may be waiting for a response at once. Raise it when you have many checks with slow URLs. |
| `TRACELET_UPTIME_POLL_INTERVAL` | `1s` | How often checks that are due are looked for. |
| `TRACELET_UPTIME_MAX_PER_PROJECT` | `50` | Uptime checks one project may have. |
| `TRACELET_UPTIME_RETENTION_DAYS` | `30` | Days of check results kept. Uptime and response times are shown for up to this long. |
| `TRACELET_UPTIME_CERT_WARNING_DAYS` | `14` | Days before an https URL's certificate expires that its check raises a warning. |
| `TRACELET_UPTIME_ALLOW_PRIVATE_NETWORKS` | `false` | Let checks request private and loopback addresses, such as a service on your network. Off by default, so whoever can add a check cannot reach internal services. |

## Alerts

| Variable | Default | What it does |
| --- | --- | --- |
| `TRACELET_ALERTS_ALLOW_PRIVATE_NETWORKS` | `false` | Let webhook, Slack and Discord channels point at private and loopback addresses, such as a chat server on your network. Off by default, so whoever can add a channel cannot reach internal services. |
| `TRACELET_ALERTS_TIMEOUT` | `10s` | Time allowed for one request to a channel. |
| `TRACELET_ALERTS_MAX_ATTEMPTS` | `8` | Tries before an alert is given up on. |
| `TRACELET_ALERTS_RETRY_DELAY` | `30s` | Wait before the first retry; it doubles with each try. |
| `TRACELET_ALERTS_RETENTION` | `30d` | How long sent and failed alerts are kept to show how a channel is doing. |
| `TRACELET_ALERTS_SPIKE_COOLDOWN` | `1h` | How long a spike rule stays quiet about an issue after alerting on it. |
| `TRACELET_ALERTS_BATCH_SIZE` | `20` | Alerts sent per batch. |
| `TRACELET_ALERTS_POLL_INTERVAL` | `10s` | How often the sender looks for alerts. New alerts also wake it at once. |
| `TRACELET_ALERTS_LEASE` | `5m` | How long before alerts a stopped server left unsent are picked up again. |

## Email

Email alerts and the weekly summary need a mail server. Email is off while
`TRACELET_SMTP_HOST` or `TRACELET_SMTP_FROM` is empty.

| Variable | Default | What it does |
| --- | --- | --- |
| `TRACELET_SMTP_HOST` | none | Mail server host. |
| `TRACELET_SMTP_PORT` | `587` | Mail server port. |
| `TRACELET_SMTP_USERNAME` | none | Login, if the server needs one. |
| `TRACELET_SMTP_PASSWORD` | none | Password, if the server needs one. |
| `TRACELET_SMTP_FROM` | none | Sender, such as `alerts@example.com` or `Tracelet <alerts@example.com>`. |
| `TRACELET_SMTP_SECURITY` | `starttls` | `starttls`, `tls` or `none`. |
| `TRACELET_WEEKLY_SUMMARY_ENABLED` | `true` | Send each member a summary of their projects' week. |
| `TRACELET_WEEKLY_SUMMARY_DAY` | `monday` | Day it goes out. |
| `TRACELET_WEEKLY_SUMMARY_HOUR` | `9` | Hour it goes out, in UTC. |
| `TRACELET_WEEKLY_SUMMARY_POLL_INTERVAL` | `5m` | How often the server checks whether a summary is due. |

## File storage

Uploaded files, such as source maps, are kept in the database by default, so a database backup
holds everything. S3, or any store that speaks its API, suits large uploads.
In a bucket, Tracelet uses only the `sourcemaps/` and `uploads/` folders.

| Variable | Default | What it does |
| --- | --- | --- |
| `TRACELET_STORAGE_BACKEND` | `database` | `database` or `s3`. |
| `TRACELET_STORAGE_S3_BUCKET` | none | Bucket name. Required with `s3`. |
| `TRACELET_STORAGE_S3_REGION` | none | Bucket region. |
| `TRACELET_STORAGE_S3_ENDPOINT` | AWS | Address of an S3-compatible store, such as MinIO or Cloudflare R2. |
| `TRACELET_STORAGE_S3_ACCESS_KEY_ID` | AWS defaults | Access key. When empty, the usual `AWS_*` variables, credentials file or instance role are used. |
| `TRACELET_STORAGE_S3_SECRET_ACCESS_KEY` | AWS defaults | Secret key. |
| `TRACELET_STORAGE_S3_PATH_STYLE` | `false` | Address the bucket in the path, as MinIO and most self-hosted stores need. |
| `TRACELET_STORAGE_CHECK_TIMEOUT` | `30s` | How long the check at startup that the store can be reached may take. |

## Source maps

| Variable | Default | What it does |
| --- | --- | --- |
| `TRACELET_SOURCEMAPS_MAX_BUNDLE_SIZE` | `256MiB` | Largest upload, before it is unpacked. |
| `TRACELET_SOURCEMAPS_MAX_FILES` | `10000` | Most files in one upload. |
| `TRACELET_SOURCEMAPS_MAX_FILE_SIZE` | `128MiB` | Largest file in an upload, unpacked. |
| `TRACELET_SOURCEMAPS_RETENTION` | `90d` | How long an upload is kept after it was last used, or after it was uploaded if it never was. |
| `TRACELET_SOURCEMAPS_UPLOAD_EXPIRY` | `1d` | How long parts of unfinished uploads are kept. |
| `TRACELET_SOURCEMAPS_CACHE_SIZE` | `256MiB` | Memory for parsed source maps. |
| `TRACELET_SOURCEMAPS_LOOKUP_TTL` | `1m` | How long it can take a new upload to apply to events. |
