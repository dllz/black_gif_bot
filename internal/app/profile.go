package app

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

// ProfileAPI is the part of the Bot API that manages the bot's own profile and settings.
type ProfileAPI interface {
	SetMySettings(ctx context.Context, params *bot.SetMySettingsParams) (bool, error)
	GetMyName(ctx context.Context, params *bot.GetMyNameParams) (models.BotName, error)
	SetMyName(ctx context.Context, params *bot.SetMyNameParams) (bool, error)
	GetMyDescription(ctx context.Context, params *bot.GetMyDescriptionParams) (models.BotDescription, error)
	SetMyDescription(ctx context.Context, params *bot.SetMyDescriptionParams) (bool, error)
	GetMyShortDescription(ctx context.Context, params *bot.GetMyShortDescriptionParams) (models.BotShortDescription, error)
	SetMyShortDescription(ctx context.Context, params *bot.SetMyShortDescriptionParams) (bool, error)
	GetMyCommands(ctx context.Context, params *bot.GetMyCommandsParams) ([]models.BotCommand, error)
	SetMyCommands(ctx context.Context, params *bot.SetMyCommandsParams) (bool, error)
	GetUserProfilePhotos(ctx context.Context, params *bot.GetUserProfilePhotosParams) (*models.UserProfilePhotos, error)
	SetMyProfilePhoto(ctx context.Context, params *bot.SetMyProfilePhotoParams) (bool, error)
}

// ProfileOptions says what the profile should look like.
type ProfileOptions struct {
	Name         string // empty leaves the name alone
	PhotoPath    string // .jpg/.jpeg/.png for a still, .mp4 for an animated photo; empty skips
	ReplacePhoto bool   // upload even when the bot already has a photo
}

// Commands are the bot's commands.
var Commands = []models.BotCommand{
	{Command: "start", Description: "How to use this bot"},
	{Command: "help", Description: "How to use this bot"},
}

// SyncProfile sets the bot's settings, texts, commands and photo, changing only what differs.
// It never fails the bot: every problem is logged and the next step still runs.
func SyncProfile(ctx context.Context, api ProfileAPI, me *models.BotFullInfo, opt ProfileOptions, log *slog.Logger) {
	var changed []string
	note := func(what string, ok bool, err error) {
		switch {
		case err != nil:
			log.Warn("profile: "+what, "err", err)
		case ok:
			changed = append(changed, what)
		}
	}

	note(syncSettings(ctx, api, me))
	if opt.Name != "" {
		note(syncText(ctx, "name", opt.Name, maxName,
			func() (string, error) { n, err := api.GetMyName(ctx, &bot.GetMyNameParams{}); return n.Name, err },
			func(v string) error { _, err := api.SetMyName(ctx, &bot.SetMyNameParams{Name: v}); return err }))
	}
	note(syncText(ctx, "short description", ShortDescription(me.Username), maxShortDescription,
		func() (string, error) {
			d, err := api.GetMyShortDescription(ctx, &bot.GetMyShortDescriptionParams{})
			return d.ShortDescription, err
		},
		func(v string) error {
			_, err := api.SetMyShortDescription(ctx, &bot.SetMyShortDescriptionParams{ShortDescription: v})
			return err
		}))
	note(syncText(ctx, "description", Description(me.Username), maxDescription,
		func() (string, error) {
			d, err := api.GetMyDescription(ctx, &bot.GetMyDescriptionParams{})
			return d.Description, err
		},
		func(v string) error {
			_, err := api.SetMyDescription(ctx, &bot.SetMyDescriptionParams{Description: v})
			return err
		}))
	note(syncCommands(ctx, api))
	if opt.PhotoPath != "" {
		note(syncPhoto(ctx, api, me.ID, opt))
	}

	if len(changed) == 0 {
		log.Info("profile unchanged")
	} else {
		log.Info("profile updated", "changed", changed)
	}
}

// syncSettings turns on inline mode with the placeholder and inline feedback (so every sent
// result reaches KLIPY's share trigger). The bot only works inline, so it can't be added to groups.
func syncSettings(ctx context.Context, api ProfileAPI, me *models.BotFullInfo) (string, bool, error) {
	changed := !me.SupportsInlineQueries || me.InlineQueryPlaceholder != Placeholder ||
		me.NeedsInlineQueryLocation || me.CanJoinGroups || me.CanReadAllGroupMessages
	placeholder := Placeholder
	one := 1
	// Sent on every start: inline feedback can't be read back, so there's no way to tell if it's on.
	_, err := api.SetMySettings(ctx, &bot.SetMySettingsParams{
		SupportsInlineQueries:          bot.True(),
		InlineQueryPlaceholder:         &placeholder,
		NeedsInlineQueryLocation:       bot.False(),
		InlineFeedbackShareDenominator: &one,
		CanJoinGroups:                  bot.False(),
		CanReadAllGroupMessages:        bot.False(),
	})
	return "settings", changed, err
}

func syncText(_ context.Context, what, want string, limit int, get func() (string, error), set func(string) error) (string, bool, error) {
	if n := len([]rune(want)); n > limit {
		return what, false, fmt.Errorf("%d characters, Telegram allows %d", n, limit)
	}
	have, err := get()
	if err != nil {
		return what, false, err
	}
	if have == want {
		return what, false, nil
	}
	return what, true, set(want)
}

func syncCommands(ctx context.Context, api ProfileAPI) (string, bool, error) {
	have, err := api.GetMyCommands(ctx, &bot.GetMyCommandsParams{})
	if err != nil {
		return "commands", false, err
	}
	if slices.Equal(have, Commands) {
		return "commands", false, nil
	}
	_, err = api.SetMyCommands(ctx, &bot.SetMyCommandsParams{Commands: Commands})
	return "commands", true, err
}

// syncPhoto uploads the photo when the bot has none yet, or when asked to replace it.
// The Bot API can't show which file the current photo came from, so it isn't re-uploaded on every start.
func syncPhoto(ctx context.Context, api ProfileAPI, botID int64, opt ProfileOptions) (string, bool, error) {
	if !opt.ReplacePhoto {
		photos, err := api.GetUserProfilePhotos(ctx, &bot.GetUserProfilePhotosParams{UserID: botID, Limit: 1})
		if err != nil {
			return "photo", false, err
		}
		if photos.TotalCount > 0 {
			return "photo", false, nil
		}
	}
	f, err := os.Open(opt.PhotoPath)
	if err != nil {
		return "photo", false, err
	}
	defer f.Close()
	photo, err := profilePhoto(opt.PhotoPath, f)
	if err != nil {
		return "photo", false, err
	}
	_, err = api.SetMyProfilePhoto(ctx, &bot.SetMyProfilePhotoParams{Photo: photo})
	return "photo", true, err
}

func profilePhoto(path string, r io.Reader) (models.InputProfilePhoto, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp4":
		return &models.InputProfilePhotoAnimated{Animation: "attach://avatar", MediaAttachment: r}, nil
	case ".jpg", ".jpeg", ".png":
		return &models.InputProfilePhotoStatic{Photo: "attach://avatar", MediaAttachment: r}, nil
	}
	return nil, fmt.Errorf("PROFILE_PHOTO %s: use a .jpg, .png or .mp4 file", path)
}
