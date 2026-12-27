# Remna Traffic Drifter Bot

<img width="660" alt="Telegram alert before and after pressing Fix → DAY to correct the reset strategy" src="https://raw.githubusercontent.com/sedyh/remna-traffic-drifter-bot/main/docs/drifter-preview.png?v=2" />

[![DockerHub](https://img.shields.io/badge/DockerHub-remna--traffic--drifter--bot-blue?style=for-the-badge)](https://hub.docker.com/r/sedyh/remna-traffic-drifter-bot)

Requires **Remnawave Panel 3.x** (users addressed by numeric `id`, not `uuid`).

Background monitor for Remnawave: polls the panel API and sends Telegram alerts when paid users have the wrong traffic reset strategy or have not had a scheduled reset for too long.

Configure reset rules by tariff tag with `TAG_RULES` or provide a [subscription snapshot](#multiple-stores-and-partner-bots) for per-plan rules.

## What it checks

Polls `GET /api/users` (paginated).

| Type | Condition |
|------|-----------|
| `wrong_strategy` | `trafficLimitStrategy` does not match the expected strategy for the subscription or tag |
| `stale_reset` | expected strategy is `MONTH`, `MONTH_ROLLING` or `DAY`, traffic was used, but `lastTrafficResetAt` is empty or older than the stale threshold |

Tag mode filters

- only tags listed in `TAG_RULES` are checked
- `WATCH_UNTAGGED_LIMITED=true` - also checks limited users without a tag (`UNTAGGED_LIMITED_RULE`)
- unlimited users (`trafficLimitBytes=0`) are skipped
- `EXPIRED` users are skipped
- tags not listed in `TAG_RULES` (for example `TRIAL`) are skipped
- `stale_reset` with empty `lastTrafficResetAt` is not alerted if the account is younger than the stale threshold

Alerts link the subscription name to the user page in the panel. You must be logged into the panel (session cookie after sign-in).

## Multiple stores and partner bots

When stores share a panel, the same tag can have different reset policies. Set
`SUBSCRIPTIONS_PATH=/catalog/current.json` instead of `TAG_RULES` and mount the
containing directory read-only. A trusted adapter in your billing system writes a
fresh JSON file and atomically renames it into place. The bot needs no billing
credentials. The adapter chooses the eligible paid subscriptions, verifies plan
ownership and excludes ambiguous bindings.

Example snapshot with two independent policies for the same tag. Replace the
example Unix timestamps with current UTC seconds and actual expiration times.

```json
{
  "version": 1,
  "generated_at": 1800000000,
  "rejected": 0,
  "subscriptions": [
    {
      "user_id": 101, "subscription_id": 7, "plan_id": 13,
      "bot_id": 1, "bot_type": "partner", "bot_name": "example_partner_bot",
      "tag": "STANDARD", "rule": "DAY:26h", "expires_at": 1802000000
    },
    {
      "user_id": 102, "subscription_id": 7, "plan_id": 14,
      "bot_id": 2, "bot_type": "separate_shop", "bot_name": "example_store_bot",
      "tag": "STANDARD", "rule": "MONTH:33d", "expires_at": 1802000000
    }
  ]
}
```

- Use the panel's numeric ID for `user_id`. Each ID may occur once. Subscription IDs must be unique within a bot.
- The primary bot uses `bot_type=primary` and ID 0. Other bots use distinct positive IDs. Provide usernames without the @ prefix.
- Supply a rule with a scheduled strategy and explicit positive threshold. Include the number of skipped ambiguous records in `rejected`.
- Only active or limited, unexpired panel users with a matching tag, a positive traffic limit and an unexpired binding are checked. Unlisted users are ignored.
- Each poll and button click rereads the snapshot. Invalid, stale or duplicate data prevents processing. Tag rules and untagged fallback are disabled in this mode.
- Alerts identify the bot and plan. Buttons recheck the binding and drift before acting. A strategy correction only changes the strategy. A stale reset button only resets traffic. Old tag-mode buttons are rejected.

Run `/traffic-drifter -check` inside the configured container to see coverage and
issue counts without running Telegram or saving state. A nonzero exit indicates
a read error, invalid snapshot, missing panel users, tag mismatches or rejected
bindings. The normal polling loop logs coverage gaps and monitors valid rows.

## Docker (minimal setup)

Edit `environment` in [drifter.compose.yaml](drifter.compose.yaml) and run:

```bash
docker compose -f drifter.compose.yaml up -d
```

Image on [Docker Hub](https://hub.docker.com/r/sedyh/remna-traffic-drifter-bot): `sedyh/remna-traffic-drifter-bot`.

Persistent data is stored in the `/data` volume (`STATE_PATH`, `TELEGRAM_OFFSET_PATH` by default).

### Connection and rule settings

| Variable | Description |
|----------|-------------|
| `PANEL_URL` | Remnawave panel base URL |
| `PANEL_TOKEN` | API bearer token |
| `TELEGRAM_BOT_TOKEN` | Telegram bot token |
| `TELEGRAM_CHAT_IDS` | Comma-separated chat IDs; use `chat_id:topic_id` for forum topics |
| `SUBSCRIPTIONS_PATH` | Path to an alternative JSON snapshot for multiple bots |
| `TAG_RULES` | Required without a snapshot. Per-tag rules: `TAG:STRATEGY` or `TAG:STRATEGY:STALE` (comma-separated) |

`TAG_RULES` examples:

- `TAG_TARIFF_MIN:MONTH:35d` - expect `MONTH`, stale reset after `35d`
- `TAG_TARRIF_PRO:MONTH` - expect `MONTH`, stale threshold from `STALE_RESET_AFTER`
- `MAX:NO_RESET` - expect `NO_RESET`, no stale-reset checks
- `TAG_TARIFF_MID:MONTH_ROLLING:35d` - expect a reset on the user's creation day every month

Strategies: `MONTH`, `MONTH_ROLLING`, `DAY`, `NO_RESET`. Stale accepts Go durations (`35d`, `720h`).

### Optional variables

| Variable | Default | Description |
|----------|---------|-------------|
| `SUBSCRIPTIONS_MAX_AGE` | `5m` | Maximum age of a subscription snapshot |
| `TELEGRAM_SEND_INTERVAL` | `3s` | Delay between outbound messages |
| `TELEGRAM_PROXY_URL` | - | HTTP(S) proxy for Telegram API |
| `POLL_INTERVAL` | `15m` | Panel poll interval |
| `STALE_RESET_AFTER` | `35d` | Default stale threshold when not set per tag |
| `UNTAGGED_LIMITED_RULE` | `MONTH` | Rule for limited users without a tag (`STRATEGY` or `STRATEGY:STALE`) |
| `WATCH_UNTAGGED_LIMITED` | `true` | Watch limited users without a tag |
| `PAGE_SIZE` | `500` | `/api/users` page size |
| `STATE_PATH` | `/data/state.json` | Alert deduplication state file |
| `TELEGRAM_OFFSET_PATH` | `/data/telegram_offset` | Long polling offset file |

### `docker run` ([Docker Hub](https://hub.docker.com/r/sedyh/remna-traffic-drifter-bot))

```bash
docker run -d --name traffic-drifter --restart unless-stopped \
  -e PANEL_URL=https://panel.example.com \
  -e PANEL_TOKEN=secret \
  -e TELEGRAM_BOT_TOKEN=secret \
  -e TELEGRAM_CHAT_IDS=-1001234567890:289 \
  -e TAG_RULES=TAG_TARIFF_MIN:MONTH:35d,TAG_TARRIF_PRO:MONTH:35d \
  -v traffic-drifter-data:/data \
  sedyh/remna-traffic-drifter-bot:latest
```

## Local run

```bash
cp .env.example .env
go run ./cmd/traffic_drifter
```

## Development

```bash
task test
task build
task image
```

Docker Hub publish: push a `v*` git tag (`secrets.DOCKERHUB_USERNAME`, `secrets.DOCKERHUB_TOKEN`).
