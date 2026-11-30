package app

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

type fakeProfile struct {
	name, desc, short string
	cmds              []models.BotCommand
	photos            int
	settings          []*bot.SetMySettingsParams
	sets              []string
}

func (f *fakeProfile) SetMySettings(_ context.Context, p *bot.SetMySettingsParams) (bool, error) {
	f.settings = append(f.settings, p)
	return true, nil
}
func (f *fakeProfile) GetMyName(context.Context, *bot.GetMyNameParams) (models.BotName, error) {
	return models.BotName{Name: f.name}, nil
}
func (f *fakeProfile) SetMyName(_ context.Context, p *bot.SetMyNameParams) (bool, error) {
	f.name = p.Name
	f.sets = append(f.sets, "name")
	return true, nil
}
func (f *fakeProfile) GetMyDescription(context.Context, *bot.GetMyDescriptionParams) (models.BotDescription, error) {
	return models.BotDescription{Description: f.desc}, nil
}
func (f *fakeProfile) SetMyDescription(_ context.Context, p *bot.SetMyDescriptionParams) (bool, error) {
	f.desc = p.Description
	f.sets = append(f.sets, "description")
	return true, nil
}
func (f *fakeProfile) GetMyShortDescription(context.Context, *bot.GetMyShortDescriptionParams) (models.BotShortDescription, error) {
	return models.BotShortDescription{ShortDescription: f.short}, nil
}
func (f *fakeProfile) SetMyShortDescription(_ context.Context, p *bot.SetMyShortDescriptionParams) (bool, error) {
	f.short = p.ShortDescription
	f.sets = append(f.sets, "short")
	return true, nil
}
func (f *fakeProfile) GetMyCommands(context.Context, *bot.GetMyCommandsParams) ([]models.BotCommand, error) {
	return f.cmds, nil
}
func (f *fakeProfile) SetMyCommands(_ context.Context, p *bot.SetMyCommandsParams) (bool, error) {
	f.cmds = p.Commands
	f.sets = append(f.sets, "commands")
	return true, nil
}
func (f *fakeProfile) GetUserProfilePhotos(context.Context, *bot.GetUserProfilePhotosParams) (*models.UserProfilePhotos, error) {
	return &models.UserProfilePhotos{TotalCount: f.photos}, nil
}
func (f *fakeProfile) SetMyProfilePhoto(_ context.Context, p *bot.SetMyProfilePhotoParams) (bool, error) {
	if _, ok := p.Photo.(*models.InputProfilePhotoStatic); !ok {
		panic("want a static photo")
	}
	f.photos++
	f.sets = append(f.sets, "photo")
	return true, nil
}

func TestSyncProfileOnlyChangesWhatDiffers(t *testing.T) {
	photo := filepath.Join(t.TempDir(), "avatar.jpg")
	os.WriteFile(photo, []byte("jpg"), 0o600)
	f := &fakeProfile{}
	me := &models.BotFullInfo{ID: 1, Username: "testbot"}
	opt := ProfileOptions{Name: "Black GIF", PhotoPath: photo}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	SyncProfile(context.Background(), f, me, opt, log)
	if got := strings.Join(f.sets, ","); got != "name,short,description,commands,photo" {
		t.Fatalf("first sync set %s", got)
	}
	s := f.settings[0]
	if !*s.SupportsInlineQueries || *s.InlineQueryPlaceholder != Placeholder || *s.InlineFeedbackShareDenominator != 1 ||
		*s.CanJoinGroups || *s.CanReadAllGroupMessages || *s.NeedsInlineQueryLocation {
		t.Fatalf("settings %+v", s)
	}

	f.sets = nil
	SyncProfile(context.Background(), f, me, opt, log)
	if len(f.sets) != 0 {
		t.Fatalf("second sync set %v", f.sets)
	}
	if len(f.settings) != 2 {
		t.Fatal("settings are sent every start (inline feedback can't be read back)")
	}

	SyncProfile(context.Background(), f, me, ProfileOptions{PhotoPath: photo, ReplacePhoto: true}, log)
	if strings.Join(f.sets, ",") != "photo" {
		t.Fatalf("replace set %v", f.sets)
	}
}

func TestTextsFitTelegramLimits(t *testing.T) {
	long := strings.Repeat("b", 32) // the longest possible username
	for what, c := range map[string]struct {
		text  string
		limit int
	}{
		"placeholder":       {Placeholder, maxPlaceholder},
		"short description": {ShortDescription(long), maxShortDescription},
		"description":       {Description(long), maxDescription},
	} {
		if n := len([]rune(c.text)); n > c.limit {
			t.Errorf("%s is %d characters, limit %d", what, n, c.limit)
		}
	}
	if _, err := profilePhoto("x.gif", nil); err == nil {
		t.Error("gif should be rejected")
	}
}
