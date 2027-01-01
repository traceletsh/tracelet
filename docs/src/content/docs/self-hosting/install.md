---
title: Install
description: Run Tracelet on your own server with Docker, Docker Compose or a single binary.
---

Tracelet is one program with its database built in, so a small server is enough to run it.

## Quick start

```sh
docker run -d --name tracelet \
  -p 8080:8080 -p 4317:4317 \
  -v tracelet-data:/data \
  ghcr.io/traceletsh/tracelet
```

Open http://localhost:8080 and create your account. The first account owns the organization and
can invite everyone else.

Port 8080 serves the app and everything SDKs send. Port 4317 is for OpenTelemetry over gRPC;
leave it out if you don't use it. Your data lives in the `tracelet-data` volume.

## Docker Compose

Save this as `compose.yaml`, set `TRACELET_PUBLIC_URL` to the address you will open Tracelet at,
and run `docker compose up -d`:

```yaml
services:
  tracelet:
    image: ghcr.io/traceletsh/tracelet
    restart: unless-stopped
    ports:
      - "8080:8080"
      - "4317:4317"
    environment:
      TRACELET_PUBLIC_URL: https://tracelet.sh
    volumes:
      - tracelet-data:/data

volumes:
  tracelet-data:
```

Images run on Linux for amd64 and arm64. Besides `latest`, each release has its own tags, such as
`0.3.0` and `0.3`, so you can pin a version and upgrade when you choose.

## Binary

Download the archive for Linux or macOS from the
[releases page](https://github.com/traceletsh/tracelet/releases), unpack it and run:

```sh
./tracelet serve
```

Your data is kept in `./data`; set `TRACELET_DATA_DIR` to keep it elsewhere.

## Before your team uses it

### Serve it over HTTPS

Put a reverse proxy such as Caddy, nginx or your cloud's load balancer in front of Tracelet, and
tell Tracelet the address people and SDKs use:

```sh
TRACELET_PUBLIC_URL=https://tracelet.sh
```

Links in DSNs, setup guides, emails and alerts use this address. If SDKs send to another hostname
than people open, set `TRACELET_INGEST_URL` to it.

For OpenTelemetry over gRPC, the proxy must pass HTTP/2 to port 4317. Set
`TRACELET_INGEST_GRPC_URL` to the address it serves gRPC at, so the setup guides show it.

### Turn on email

Email alerts and weekly summaries need a mail server. Set at least `TRACELET_SMTP_HOST` and
`TRACELET_SMTP_FROM`; see [Email](/self-hosting/configuration/#email).

### Plan backups

Everything is in one database, so backing it up keeps all of it. See
[Backups](/self-hosting/upgrading/#backups).

## Use Postgres

SQLite is a good fit for one server. If you already run and back up Postgres, point Tracelet at
an empty database and it creates its tables on start:

```sh
TRACELET_DATABASE_URL=postgres://tracelet:password@db.example.com:5432/tracelet
```

## Check it is running

`GET /healthz` answers `200` while the server is up. The Docker image checks it on its own, so
`docker ps` shows whether Tracelet is healthy.

Every setting is on the [configuration](/self-hosting/configuration/) page.
