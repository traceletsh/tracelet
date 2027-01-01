---
title: Managing accounts
description: Who can sign up, how long logins last, and fixing accounts from a shell.
---

## Sign-up

People join your server through [invites](/accounts/), so only those you invite get in. To let
anyone who can reach the server create an account, for example on a private network, set
`TRACELET_SIGNUP_ENABLED=true`.

## Logins

A login lasts 30 days. After 10 failed attempts within 15 minutes, logins to that account are
refused for a while, to slow down password guessing. You can change these and the shortest
password allowed in [configuration](/self-hosting/configuration/#accounts).

## Command line

When no one can log in, fix it from a shell on the server. With Docker, run a command as
`docker exec -it tracelet /tracelet <command>`.

**Create a superuser**, for example to set up a new server before it is reachable:

```sh
tracelet createadmin --email you@example.com --name "Your Name"
```

It asks for the password, or reads it from standard input. On a new server it also creates the
organization.

**Reset a password** when someone is locked out:

```sh
tracelet resetpassword you@example.com
```

It sets a new password and logs that person out everywhere.
