# black-gif-bot

**An open-source inline Telegram bot for GIFs, stickers and clips, like @gif, powered by [KLIPY](https://klipy.com).**

Type `@yourbot cat` in any chat for GIFs, `@yourbot .s cat` for stickers, `@yourbot .c cat` for clips, `@yourbot .t` for what's trending, or just `@yourbot` for your recents. `.j cat` gives still previews for Telegram Web.

Source, issues and docs: **https://github.com/dllz/black_gif_bot**

---

## Features

- 🎞️ **GIFs, stickers and clips** from KLIPY, with infinite scroll.
- 🕘 **Recents** per user, kept by KLIPY, so the only volume is `/config`, for the optional stats file.
- ⚙️ **Sets itself up.** Inline mode, placeholder, inline feedback, About text, description, commands and profile photo are all set by the bot on start. You only need @BotFather for the token.
- 🔒 **Private.** User ids are hashed before they reach KLIPY, and the API key is never logged.
- 🛡️ **Survives KLIPY outages** with a friendly "try again soon" instead of errors.
- 🪶 **Small.** One static Go binary on distroless, running as non-root.

## Quick start

```sh
docker run -d --name black-gif-bot --restart unless-stopped \
  -e BOT_TOKEN=123456:ABC... \
  -e KLIPY_API_KEY=... \
  -e CUSTOMER_ID_SALT=<a long random string, keep it> \
  -v black-gif-bot:/config \
  stubbornrobot/black-gif-bot:latest
```

All settings: [.env.example](https://github.com/dllz/black_gif_bot/blob/main/.env.example).

Before you run it in public, read KLIPY's [integration requirements](https://docs.klipy.com/integration-requirements) and get a production key.

Images: `linux/amd64`. Tags: `latest` (main), `sha-xxxxxxx`, and semver for releases. License: AGPL-3.0.
