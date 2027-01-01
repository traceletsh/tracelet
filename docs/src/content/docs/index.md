---
title: Introduction
description: What Tracelet is, and where to start.
---

Open-source error tracking without headaches. Tracelet gives small teams errors, traces, logs,
cron and uptime monitoring in one place.

Your apps send it data with the tools you may already use:

- **Sentry SDKs.** Point an existing Sentry SDK at Tracelet by changing its DSN. Errors, traces,
  logs, release health and cron check-ins all arrive.
- **OpenTelemetry.** Send traces and logs over OTLP, by HTTP or gRPC.

## Where to start

1. [Self-host Tracelet](/self-hosting/install/) with Docker, Docker Compose or a single binary.
2. Create a project, then send data with the [Sentry SDKs](/sentry-sdks/) or
   [OpenTelemetry](/opentelemetry/).
3. Set up [alerts](/alerts/) so new and returning issues reach you.

## What you get

- **Every error, once.** Errors with the same cause become one issue, showing the code that
  failed, how often it happens and who it affects. Assign it, resolve it or ignore it.
- **Why a request failed or was slow.** Follow it across your services, with its logs and errors
  in one place.
- **Logs you can search.** Repeated messages collapse into one line, and new logs show as they
  arrive.
- **Scheduled jobs you can trust.** Know when a job fails, runs too long or does not run at all.
- **Sites that answer.** Know when a website or API goes down or gets slow, before your users
  tell you.
- **Safer releases.** See how many sessions and users each release crashes for.
- **Readable JavaScript errors.** Stack traces from minified code show your original source.
- **Alerts where you work.** Email, Slack, Discord or your own webhook, plus a weekly summary.
- **Private data stays out.** Passwords, tokens and card numbers are removed before anything is
  stored.
