---
title: Upgrading and backups
description: Move to a new version, and keep a copy of your data.
---

## Upgrading

Read the [release notes](https://github.com/traceletsh/tracelet/releases) first, then back up
your data as below.

**Docker:**

```sh
docker pull ghcr.io/traceletsh/tracelet
docker stop tracelet && docker rm tracelet
docker run -d --name tracelet -p 8080:8080 -p 4317:4317 -v tracelet-data:/data ghcr.io/traceletsh/tracelet
```

**Docker Compose:**

```sh
docker compose pull && docker compose up -d
```

**Binary:** replace the `tracelet` file with the new one and restart it.

The new version updates your database when it starts, so there is nothing else to run. To run
that update as its own step instead, for example in a deploy pipeline, set
`TRACELET_DATABASE_AUTO_MIGRATE=false` and run `tracelet migrate` before starting the new version.

`tracelet version` prints the version you run.

To go back to an older version, restore the backup you took before upgrading. An older version
cannot read a database a newer one has updated.

## Backups

Everything Tracelet keeps is in its database, including uploaded source maps, unless files are
kept in [S3](/self-hosting/configuration/#file-storage); then back up the bucket too.

**SQLite:** stop Tracelet, copy the data directory, then start it again. With Docker:

```sh
docker stop tracelet
docker run --rm -v tracelet-data:/data -v "$PWD":/backup alpine \
  tar czf /backup/tracelet-backup.tar.gz -C /data .
docker start tracelet
```

To restore, stop Tracelet, unpack the archive into the empty volume, and start it.

**Postgres:** use `pg_dump` while Tracelet runs, and `pg_restore` into an empty database to
restore.

```sh
pg_dump --format=custom --file=tracelet.dump "$TRACELET_DATABASE_URL"
```
