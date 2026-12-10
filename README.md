# Mattermost Bot Reminder

This `README` is also available on other languages: [Русский](./README.ru.md)

## Table of contents

- [Mattermost Bot Reminder](#mattermost-bot-reminder)
  - [Table of contents](#table-of-contents)
  - [Description](#description)
  - [Prerequisites](#prerequisites)
  - [Installation](#installation)
    - [Test](#test)
    - [Production](#production)
      - [Dockerhub](#dockerhub)
      - [Build from source](#build-from-source)
  - [Usage](#usage)
    - [Cron rule](#cron-rule)
    - [Location](#location)
    - [Webhook](#webhook)
    - [Examples](#examples)
    - [Delivery](#delivery)
  - [Configuration](#configuration)
    - [.env file](#env-file)
    - [Container description](#container-description)
  - [Migrations](#migrations)

## Description

The Reminder Bot is a Mattermost bot that allows you to create and manage both periodic and one-time reminders sent to Mattermost channels. It offers flexible reminder scheduling, the ability to send reminders to private channels, and tools for managing channel time zones. The messages can be used to remind channel members about calls and events and provide all the necessary links for participation.

## Prerequisites

- go
- golang-migrate (see [Migrations](#migrations))
- docker
- docker-compose

## Installation

### Test

1. (Optional) If you want to test reminder bot on a local mattermost server, you should run `docker-compose up test_mm -d`
   1. If you decide to test the bot like this, you could access mattermost either from browser on <http://localhost:8065> or from desktop client adding a server with the same url
2. Follow [this](https://developers.mattermost.com/integrate/slash-commands/custom/) tutorial to add slash commands to a mattermost server. As a url use POST `http://<host>:8080/mattermost/reminders` (for local server `<host>` is `reminder`)
   1. Probably you will have to add `<host>` to an 'Untrusted internal connections' in mattermost server. To do so, go to `System Console/Environment/Developer` and add your `<host>` to the `Allow untrusted internal connections to:` field.
3. Copy `.env.example` to `.env` and fill in all the required information (see [this section](#env-file) if you got confused about some variables)
4. Run `docker-compose up -d`

### Production

#### Dockerhub

You could use pre-built reminder image from [dockerhub](https://hub.docker.com/repository/docker/andreydrumel/mm-remind-bot/general) as such:

```yaml
# docker-compose.yaml
services:
   reminder:
      image: andreydrumel/mm-remind-bot:1.1.3
      ...
```

```Dockerfile
# Dockerfile
FROM andreydrumel/mm-remind-bot:1.1.3
...
```

Do not forget to provide all the necessary ENV's! They are listed in [Container desription](#container-description) section.

Poller service is not provided in dockerhub. You can either write this service on your own (it's not so hard), use low-code solution (such as n8n) or [build your own image from source](#build-from-source).

#### Build from source

There are Dockerfiles in both `poller` and `reminder` root subdirectories, so you could go in there and run `docker build .`.

Otherwise you could use `docker-compose.prod.yaml` from root directory either as a template or the actual compose-file.

## Usage

`/reminder COMMAND OPTIONS`

Commands:

- `help,h [cron,location,webhook]` - show more descriptive help message about specified command
- `add,create NAME CRON_RULE MESSAGE` - creates new reminder
- `list,ls` - lists all reminders relevant to a current channel
- `delete,del,remove,rm ID...` - deletes a reminders with ID... identifiers
- `timezone,tz LOCATION` - updates channel timezone
- `timezone,tz` - shows current location
- `wh,webhook WEBHOOK` - binds a `WEBHOOK` to the user. After this, the reminder could send messages to any chat the user can
- `chown,own,steal,snatch ID` - steals ownership of the reminder with id `ID`. This changes which webhook the reminder uses to send messages.

### Cron rule

Cron rule is a special string which shows when a remind should be sent. It can be written in three ways:

- `Second Minute Hour DayOfMonth Month DayOfWeek Year`
- `Minute Hour DayOfMonth Month DayOfWeek Year` (Second defaults to 0)
- `Minute Hour DayOfMonth Month DayOfWeek` (Year defaults to *)

There are some notes you want to understand to write appropriate strings:

- Month could be set in two ways: `1-12` or `JAN-DEC`
- Similar for the DayOfWeek: `0-7` or `SUN-SAT` (both `0` and `7` stand for `SUN`)
- `*` - any value (`0 12 * * *` - 12:00 every day every month every year)
- `/` - time period (`*/5 * * * *` - every 5 minute of every day every month every year)
- `,` - list separator (`0 12 10,25 * *` - 12:00 every 10th and 25th day of every month)
- `-` - range (`0 12 * MON-FRI *` - 12:00 every workday)
- `L` - last (`0 12 * 5L *` - 12:00 last friday every month)
- `#` - numbered (`0 12 * TUE#2 *` - 12:00 second tuesday of every month)`

### Location

`LOCATION`: `TZ` identifier (for example `Asia/Novosibirsk`)

You can find all the possible locations [here](https://en.wikipedia.org/wiki/List_of_tz_database_time_zones).

### Webhook

A webhook is the access point to Mattermost, which allows the reminder bot to send reminds. The webhook shares access rights with the user who created it. Since users can create private chats, they should use their own webhooks to send messages to these chats.

To use the reminder bot a user should create a webhook and provide it to the bot. Here is the tutorial:

1. Click on the nine squares in the top left corner of your Mattermost client, then click `Integrations`
2. Select `Incoming Webhooks`
3. Click the `Add incoming Webhook` button
4. Choose a title and a channel (you must choose the default one; besides, if everything works fine, it will not be used). Do not check `Lock to this channel` box!
5. Save the webhook and copy the URL you receive on the next screen. The webhook should look like this `http://<mm_host>/hooks/XXXXXX`
6. Go to any chat you have access to and write down `/reminder webhook WEBHOOK` (paste your webhook instead of the caps-locked word). It should be something like `/reminder webhook http://<mm_host>/hooks/XXXXXX`
7. Done! After completing these actions, the reminder bot will send messages wherever you want.

If someone who created a reminder loses access to a chat that the reminder is bound to, you could steal ownership of this reminder using command `/reminder steal ID`. After that, this reminder will send reminds using your webhook (you should specify it first using the tutorial above).

### Examples

Command will create weekly reminder that will be triggered at 12:00 on fridays repeatedly

```text
/reminder add "Weekly Reminder" "0 0 12 * * FRI *" "Another week is coming to an end!"
```

---

Command will create a reminder that triggers at 9:00, 12:00, 15:00 and 18:00 every monday and thursday

```text
/reminder add "Repeatedly reminder" "0 9-18/3 * * MON,THU"
```

### Delivery

Due reminders are delivered by a ticker inside the `reminder` container itself — no external poller or scheduler is required. The ticker interval is configured with `DELIVERY_INTERVAL` (Go duration format, default `1m`; `0` disables the ticker). The first run happens one interval after startup.

Delivery requires `MM_HOOK_BASE`, the Mattermost incoming-webhook base URL reachable from the bot container (for example `http://mattermost:8065/hooks`, where the host is the Mattermost container/service name). Without it, ticker runs log an error and the manual trigger returns `503`.

Each run processes due reminders sequentially:

- a reminder without a webhook (ownerless) is skipped, logged once per id per process, and is **not** acknowledged, so it stays pending and can be delivered once the owner sets a webhook;
- a successful webhook POST (HTTP 200) acknowledges the reminder immediately;
- failures are not acknowledged and are retried on the next tick.

You can also trigger a delivery run manually (intended for localhost/ops use; the endpoint is unauthenticated, like the existing triggered-reminders endpoints):

```bash
curl -fsS -X POST http://localhost:8080/internal/deliver-triggered
```

It returns `200` with `{checked, sent[], skipped_no_webhook[], failed[]}` (individual failures are reported in `failed` and retried later), `409` if a delivery run is already in progress, and `503` if `MM_HOOK_BASE` is not configured.

The existing external poller protocol (`GET`/`POST /reminders/triggered`) is retained for compatibility with deployments using the separate `poller` service or another external poller. Do not run an external poller alongside the in-bot ticker, or reminders will be delivered twice.

Health endpoints:

- `GET /healthcheck` — shallow liveness check (process is serving); used by the Docker `HEALTHCHECK`.
- `GET /readyz` — readiness check for operators and deploy smoke tests: database ping plus delivery-ticker freshness (last run within `2 × DELIVERY_INTERVAL`). Body: `{"db":"ok|down","delivery":"ok|stale|disabled"}`. Docker does not probe this endpoint, and a Mattermost outage does not fail readiness (failed deliveries are retried on later ticks).

## Configuration

Database: MySQL or PostgreSQL, selected by a single `DATABASE_URL` connection string (see below). The legacy discrete MySQL variables remain as a deprecated fallback.

### .env file

- `DATABASE_URL` - database connection string; the scheme selects the dialect: `postgres://`/`postgresql://` for PostgreSQL (query params such as `?sslmode=require` are passed through, giving TLS-capable connections) or `mysql://` for MySQL. Percent-encode special characters in the password. When set, it takes precedence over the legacy variables below
- `MYSQL_USER` - deprecated legacy fallback, used only when `DATABASE_URL` is unset
- `MYSQL_PASSWORD` - deprecated legacy fallback, used only when `DATABASE_URL` is unset
- `DB_HOST` - deprecated legacy fallback - DataBase Host - host to access database, defaults to `db` service
- `DB_PORT` - deprecated legacy fallback - DataBase Port - mysql default is `3306`, but you can change it here
- `DB_NAME` - deprecated legacy fallback - DataBase Name - default is `reminders`, but if you want to use another name, you should rename it here
- `MM_SC_TOKEN` - MatterMost Slash Command Token - token that you receive after [creating slash command](https://developers.mattermost.com/integrate/slash-commands/custom/)
- `MM_HOOK_BASE` - Mattermost incoming-webhook base URL for in-bot delivery (for example `http://mattermost:8065/hooks`); the host is the Mattermost container/service name reachable from the bot
- `DELIVERY_INTERVAL` - in-bot delivery ticker interval (Go duration format, default `1m`; `0` disables the ticker, see [Delivery](#delivery))

#### PostgreSQL

Set `DATABASE_URL=postgres://user:password@db:5432/reminders?sslmode=require` on the `reminder` service and provide a Postgres service instead of (or in addition to) MySQL, for example:

```yaml
services:
   db:
      image: postgres:16
      environment:
         POSTGRES_USER: reminders
         POSTGRES_PASSWORD: XXXXXX
         POSTGRES_DB: reminders
   reminder:
      environment:
         DATABASE_URL: postgres://reminders:XXXXXX@db:5432/reminders?sslmode=require
```

The shipped `docker-compose.yaml` keeps MySQL `db` as the default. Switching dialects always means a fresh schema (the bot creates it on first boot) plus a separate data export/import — there is no in-place conversion.

### Container description

1. `db` - mysql database
   1. `MYSQL_USER`
   2. `MYSQL_PASSWORD`
   3. `MYSQL_DATABASE` == `DB_NAME`
2. `reminder` - server with the main logic which handles a mattermost slash commands and provides useful API endpoints, also runs migrations
   1. `DATABASE_URL` - database connection string selecting the dialect (preferred)
   2. `MYSQL_USER` - deprecated legacy fallback (only when `DATABASE_URL` is unset)
   3. `MYSQL_PASSWORD` - deprecated legacy fallback (only when `DATABASE_URL` is unset)
   4. `DB_HOST` - deprecated legacy fallback (only when `DATABASE_URL` is unset)
   5. `DB_PORT` - deprecated legacy fallback (only when `DATABASE_URL` is unset)
   6. `DB_NAME` - deprecated legacy fallback (only when `DATABASE_URL` is unset)
   7. `MM_SC_TOKEN` - to verify the server attempting to use this command
   8. `DEFAULT_TZ` - Default Time Zone
   9. `MM_HOOK_BASE` - Mattermost webhook base URL for in-bot delivery (see [Delivery](#delivery))
   10. `DELIVERY_INTERVAL` - in-bot delivery ticker interval (`0` disables the ticker)
3. `poller` - optional simple service that periodically polls the `reminder` container for reminds and sends them to a corresponding mattermost channel using webhook. The `reminder` container can also deliver reminders itself via its in-bot ticker (see [Delivery](#delivery)); do not run both at the same time.
   1. `POLL_PERIOD` - a time period for `poller` service to poll `reminder` service. Unit suffix are used: `2h45m` stands for 2 hours 45 minutes
4. `test_mm` test profile - container that holds a test local mattermost server

## Migrations

Migrations could be done using [this](https://github.com/golang-migrate/migrate) tool.

To install it, run (add the `postgres` tag instead of — or in addition to — `mysql` for PostgreSQL):

```bash
go install -tags 'mysql' github.com/golang-migrate/migrate/v4/cmd/migrate@latest
```

(This command will install `migrate` cli program into `$HOME/go/bin` directory, maybe you will have to add this directory to the `$PATH`)

---

To create migration:

```bash
migrate create -ext sql -dir migrations -seq MIGRATION_NAME
```

---

Notice that migrations run automatically when the reminder container starts, so you don't need to do it manually.

To run migrations manually:

```bash
migrate -database 'mysql://MYSQL_USER:MYSQL_PASSWORD@tcp(HOST:PORT)/NAME' -source file://migrations/mysql up
```

All the uppercased from the command above you specify in your `.env` file. Using `.env.example` you get:

```bash
migrate -database 'mysql://reminders:XXXXXX@tcp(db:3306)/reminders' -source file://migrations/mysql up
```

For PostgreSQL (install with `-tags 'postgres'` as noted above):

```bash
migrate -database 'postgres://USER:PASSWORD@HOST:5432/NAME?sslmode=require' -source file://migrations/postgres up
```

Switching dialects means a fresh schema plus data export/import, not an in-place conversion.
