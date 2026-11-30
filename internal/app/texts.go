package app

import (
	"fmt"
	"strings"
)

// Telegram's limits for the profile texts.
const (
	maxName             = 64
	maxShortDescription = 120
	maxDescription      = 512
	maxPlaceholder      = 64
)

// Placeholder is shown in the input field after the bot's username.
const Placeholder = "Search GIFs… (s: stickers, c: clips)"

// ShortDescription is the "About" text on the bot's profile.
func ShortDescription(username string) string {
	return fmt.Sprintf("GIFs, stickers and clips for any chat. Type @%s and a search. Powered by KLIPY.", username)
}

// Description is the "What can this bot do?" text in an empty chat with the bot.
func Description(username string) string {
	return strings.ReplaceAll(`Send GIFs, stickers and clips in any chat, without adding me anywhere.

Type @BOT in the message field:
• @BOT cat: GIFs
• @BOT s cat: stickers
• @BOT c cat: clips
• @BOT on its own: your recent picks and what's trending
• @BOT :j cat: still previews, if previews don't load (Telegram Web)

Powered by KLIPY.`, "BOT", username)
}

// HelpText answers /start and /help (HTML).
func HelpText(username string) string {
	return strings.ReplaceAll(`<b>GIFs, stickers and clips in any chat</b>

Type <code>@BOT</code> in any chat, then what you're looking for:
• <code>@BOT cat</code>: GIFs
• <code>@BOT s cat</code>: stickers
• <code>@BOT c cat</code>: clips (with sound)
• <code>@BOT</code> on its own: your recent picks, then what's trending
• <code>@BOT :j cat</code>: still previews, if previews don't load (Telegram Web)

Tap a result to send it. I don't need to be in the chat.

<i>Powered by KLIPY</i>`, "BOT", username)
}
