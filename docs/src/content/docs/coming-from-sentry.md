---
title: Coming from Sentry
description: Move an app from Sentry to Tracelet by changing its DSN. Your SDKs, source map uploads and cron check-ins keep working.
---

Tracelet is an open-source alternative to Sentry that you run yourself. It works with the official
Sentry SDKs, so moving an app over is a configuration change, not a code change.

## Move an app

1. **Create a project** in Tracelet for each Sentry project you move, and copy its DSN from the
   project's settings.

2. **Change the DSN.** Replace the Sentry DSN with the Tracelet one, in the SDK's init call or the
   `SENTRY_DSN` environment variable. Errors, traces, logs, release health and cron check-ins
   now arrive in Tracelet. See [Sentry SDKs](/sentry-sdks/) for each language.

3. **Point source map uploads at Tracelet.** Keep Sentry's Vite plugin or `sentry-cli`, and
   change its URL to your Tracelet server and its token to a Tracelet
   [organization token](/api-tokens/):

   ```shell
   export SENTRY_URL=https://tracelet.sh
   export SENTRY_ORG=<organization>
   export SENTRY_AUTH_TOKEN=<your token>
   ```

   See [Source maps](/source-maps/).

4. **Keep your cron check-ins.** Jobs that check in through a Sentry SDK keep doing so. A job
   creates its monitor the first time it reports, or you can add it on the **Crons** page first.
   See [Crons](/crons/).

5. **Set up alerts.** Choose where Tracelet tells you about new issues, regressions and spikes:
   email, Slack, Discord or a webhook. See [Alerts](/alerts/).

## What to expect

- **Your history stays in Sentry.** Tracelet starts with the first event your app sends it, so
  keep Sentry around for as long as you want to look back.
- **You own the data.** Everything stays on your server, in SQLite or Postgres. Passwords, tokens
  and card numbers are removed from events before they are saved.

To run your own server, see [Install](/self-hosting/install/).
