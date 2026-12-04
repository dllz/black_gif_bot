# black_gif_bot

An open-source inline Telegram bot for GIFs, stickers and clips, like @gif, powered by
[KLIPY](https://klipy.com).

Type the bot's username in any chat, then a search. Tap a result to send it. The bot doesn't
need to be in the chat.

| You type | You get |
|---|---|
| `@yourbot cat` | GIFs |
| `@yourbot .s cat` | stickers |
| `@yourbot .c cat` | clips, with sound |
| `@yourbot` | your recent picks, then what's trending (`.s` or `.c` on their own do the same for stickers and clips) |
| `@yourbot .t` | only what's trending (`.s .t`, `.c .t` for stickers and clips) |
| `@yourbot .j cat` | still previews instead of animated ones, for Telegram Web, which often can't show animated previews of new searches |
| `@yourbot .g cat` / `.m cat` | animated GIF / MP4 previews, whatever `THUMBNAIL` is set to |

Commands start with a dot, go before the search and can be combined: `.s .j cat`. A search
without one is always GIFs, so "s club 7" finds GIFs. (`:j` works for `.j` in the apps, but
Telegram Web shows no results for queries with a colon.)

## Features

- **GIFs, stickers and clips** from KLIPY, 50 per page, loading more as you scroll.
- **Recents.** An empty query shows what you sent before. KLIPY keeps the history, so the bot has no database.
- **Sets itself up.** On start, the bot uses Bot API 10.5 `setMySettings` to turn on inline mode, set the
  placeholder and turn on inline feedback. It also sets its About text, description, commands and,
  if you give it one, its profile photo. Only values that differ are changed. You only need @BotFather
  to create the bot.
- **Private.** Telegram user ids are HMAC-hashed with `CUSTOMER_ID_SALT` before they reach KLIPY.
  The KLIPY key is never logged.
- **Survives KLIPY outages.** If KLIPY is down, the inline query gets an empty answer with a
  "try again soon" button instead of failing.
- **Usage stats for you.** Users (as salted hashes), searches, sent GIFs and errors per day in a SQLite
  file (`STATS_DB`, default `/config/stats.db`). Send `/stats` in a private chat with the bot from an
  id in `ADMIN_IDS`. No search text is stored.
- **Small.** One static Go binary on distroless, running as non-root, with one optional volume (`/config`) for the stats file.

## Quick start

1. Create a bot with [@BotFather](https://t.me/BotFather) (`/newbot`) and copy the token.
2. Get a KLIPY API key from the [Partner Panel](https://partner.klipy.com) (API Keys).
3. Run it:

```sh
docker run -d --name black-gif-bot --restart unless-stopped \
  -e BOT_TOKEN=123456:ABC... \
  -e KLIPY_API_KEY=... \
  -e CUSTOMER_ID_SALT="$(openssl rand -hex 32)" \
  -v black-gif-bot:/config \
  stubbornrobot/black-gif-bot:latest
```

The `-v` volume holds the stats file; drop it (or set `STATS_DB=off`) if you don't want stats.
Keep the salt you generated. If it changes, everyone's recents start over. All settings are
in [.env.example](.env.example).

## How results are sent

| KLIPY | Telegram result | Notes |
|---|---|---|
| GIF | `mpeg4_gif` (md MP4) with an animated GIF thumbnail (`THUMBNAIL=jpg` for a still, `mp4` for an MP4 one) | Falls back to a GIF file when there's no MP4 |
| Sticker | `gif` (md GIF) | Telegram only accepts inline stickers it already has a `file_id` for. Getting one means re-uploading KLIPY's file, which KLIPY doesn't allow, so stickers arrive as GIFs. |
| Clip | `video` (MP4 with sound) | KLIPY has no JPEG still for clips, so the GIF preview is the thumbnail |

When someone sends a result, the bot reports it to KLIPY's share trigger, which feeds that
person's recents. Ads that KLIPY mixes into results are skipped because Telegram can't show them.
Turn ads off for your key in the Partner Panel.

## KLIPY terms

KLIPY's [integration requirements](https://docs.klipy.com/integration-requirements) expect API calls
to come from the end user's device and ask partners with server-side setups (which every Telegram bot
has) to get approval first. Before you run this bot in public, email developers@klipy.com and get a
production key. Your own key's terms apply to your deployment.

## Development

```sh
cp .env.example .env   # fill it in
set -a; . ./.env; set +a
go run ./cmd/black-gif-bot
go test -race ./...
```

CI runs gofmt, vet and tests. It builds the image on pull requests. Pushes to `main` and `v*` tags
publish `linux/amd64` images to Docker Hub. This needs a GitHub environment called `build` with the
variable `DOCKER_USERNAME` and the secret `DOCKER_PAT`.

## License

[AGPL-3.0](LICENSE). Not affiliated with KLIPY or Telegram.
