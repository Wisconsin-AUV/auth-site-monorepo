// Package admin backs the admin panel's settings and email pages.
package admin

import (
	"context"
	"errors"
	"fmt"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1/authv1connect"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/auth"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/config"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/email"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/rpc"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/settings"
)

type Service struct {
	authv1connect.UnimplementedAdminServiceHandler
	settings *settings.Store
	// mailer is the one the auth service uses, so a test email proves codes
	// will arrive.
	mailer func() email.Sender
}

func NewService(store *settings.Store, mailer func() email.Sender) *Service {
	return &Service{settings: store, mailer: mailer}
}

func ts(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}

func (s *Service) ListSettings(context.Context, *authv1.ListSettingsRequest) (*authv1.ListSettingsResponse, error) {
	return &authv1.ListSettingsResponse{Settings: s.listSettings()}, nil
}

func (s *Service) listSettings() []*authv1.Setting {
	entries := s.settings.List()
	out := make([]*authv1.Setting, len(entries))
	for i, e := range entries {
		choices := make([]*authv1.SettingChoice, len(e.Choices))
		for j, c := range e.Choices {
			choices[j] = &authv1.SettingChoice{Value: c.Value, Label: c.Label}
		}
		out[i] = &authv1.Setting{
			Key:          e.Key,
			Group:        e.Group,
			Label:        e.Label,
			Description:  e.Description,
			Kind:         kinds[e.Kind],
			Choices:      choices,
			DefaultValue: e.Default,
			EnvOnly:      e.EnvOnly,
			Source:       sources[e.Source],
			Value:        e.Value,
			IsSet:        e.IsSet,
			UpdatedAt:    ts(e.UpdatedAt),
			UpdatedBy:    e.UpdatedBy,
		}
	}
	return out
}

var kinds = map[config.Kind]authv1.SettingKind{
	config.KindString: authv1.SettingKind_SETTING_KIND_STRING,
	config.KindSecret: authv1.SettingKind_SETTING_KIND_SECRET,
	config.KindBool:   authv1.SettingKind_SETTING_KIND_BOOL,
	config.KindInt:    authv1.SettingKind_SETTING_KIND_INT,
	config.KindChoice: authv1.SettingKind_SETTING_KIND_CHOICE,
}

var sources = map[settings.Source]authv1.SettingSource{
	settings.SourceDefault: authv1.SettingSource_SETTING_SOURCE_DEFAULT,
	settings.SourceEnv:     authv1.SettingSource_SETTING_SOURCE_ENVIRONMENT,
	settings.SourceSaved:   authv1.SettingSource_SETTING_SOURCE_SAVED,
}

func (s *Service) UpdateSettings(ctx context.Context, req *authv1.UpdateSettingsRequest) (*authv1.UpdateSettingsResponse, error) {
	if len(req.GetChanges()) == 0 {
		return nil, rpc.Invalid("no changes")
	}
	changes := make([]settings.Change, len(req.GetChanges()))
	for i, c := range req.GetChanges() {
		changes[i] = settings.Change{Key: c.GetKey(), Value: c.GetValue(), Reset: c.GetUseDefault()}
	}
	if err := s.settings.Update(ctx, auth.CallerID(ctx), changes); err != nil {
		var fe *config.FieldError
		if !errors.As(err, &fe) {
			return nil, rpc.Internal(err, "save settings")
		}
		cerr := connect.NewError(connect.CodeInvalidArgument, err)
		if d, derr := connect.NewErrorDetail(&authv1.SettingError{Key: fe.Key, Message: fe.Message}); derr == nil {
			cerr.AddDetail(d)
		}
		return nil, cerr
	}
	return &authv1.UpdateSettingsResponse{Settings: s.listSettings()}, nil
}

func (s *Service) SendTestEmail(ctx context.Context, _ *authv1.SendTestEmailRequest) (*authv1.SendTestEmailResponse, error) {
	sess, _ := auth.SessionFrom(ctx)
	mailer := s.mailer()
	if mailer == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("set a Resend API key first"))
	}
	msg, err := email.TestEmail(sess.User.Email, email.Test{
		Username: sess.User.Username,
		Team:     s.settings.Config().TeamName,
		Year:     time.Now().Year(),
	})
	if err != nil {
		return nil, rpc.Internal(err, "render email")
	}
	if err := mailer.Send(ctx, msg); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("email was not sent: %w", err))
	}
	_, logged := mailer.(email.Log)
	return &authv1.SendTestEmailResponse{To: sess.User.Email, Logged: logged}, nil
}
