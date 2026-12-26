package health

import (
	"context"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1/authv1connect"
)

type Service struct {
	authv1connect.UnimplementedHealthServiceHandler
	version string
}

func NewService(version string) *Service {
	return &Service{version: version}
}

func (s *Service) Check(_ context.Context, _ *authv1.CheckRequest) (*authv1.CheckResponse, error) {
	return &authv1.CheckResponse{Version: s.version}, nil
}
