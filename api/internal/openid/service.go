package openid

import (
	"context"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1/authv1connect"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/rpc"
)

// KeyService shows admins the signing keys, and replaces them.
type KeyService struct {
	authv1connect.UnimplementedSigningKeyServiceHandler
	keys *keyring
}

func NewKeyService(p *Provider) *KeyService { return &KeyService{keys: p.keys} }

func (s *KeyService) ListSigningKeys(context.Context, *authv1.ListSigningKeysRequest) (*authv1.ListSigningKeysResponse, error) {
	out := &authv1.ListSigningKeysResponse{}
	keys, current, now := s.keys.all(), s.keys.current(), time.Now()
	for i, k := range keys {
		key := &authv1.SigningKey{Id: k.ID(), ActiveAt: timestamppb.New(k.activeAt)}
		if i > 0 {
			key.ExpiresAt = timestamppb.New(keys[i-1].activeAt.Add(keyKept))
		}
		switch {
		case k.id == current.id:
			key.State = authv1.SigningKeyState_SIGNING_KEY_STATE_CURRENT
		case k.activeAt.After(now):
			key.State = authv1.SigningKeyState_SIGNING_KEY_STATE_NEXT
		default:
			key.State = authv1.SigningKeyState_SIGNING_KEY_STATE_OLD
		}
		out.Keys = append(out.Keys, key)
	}
	next := keys[0].activeAt
	if !next.After(now) {
		next = next.Add(keyLife)
	}
	out.NextAt = timestamppb.New(next)
	return out, nil
}

func (s *KeyService) ReplaceSigningKeys(ctx context.Context, _ *authv1.ReplaceSigningKeysRequest) (*authv1.ReplaceSigningKeysResponse, error) {
	if err := s.keys.replace(ctx); err != nil {
		return nil, rpc.Internal(err, "replace signing keys")
	}
	return &authv1.ReplaceSigningKeysResponse{}, nil
}
