package rpc

import (
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1/authv1connect"
)

type loginService struct {
	authv1connect.UnimplementedAuthServiceHandler
	called bool
	timed  bool
}

func (s *loginService) Login(ctx context.Context, _ *authv1.LoginRequest) (*authv1.LoginResponse, error) {
	s.called = true
	_, s.timed = ctx.Deadline()
	return &authv1.LoginResponse{}, nil
}

func TestHugeMessagesAreRefused(t *testing.T) {
	for _, tt := range []struct {
		name       string
		login      int
		compressed bool
		want       bool
	}{
		{"small", 10, false, true},
		{"small and compressed", 10, true, true},
		{"huge", 50 << 20, false, false},
		{"huge but compressed", 50 << 20, true, false},
	} {
		s := &loginService{}
		path, h := authv1connect.NewAuthServiceHandler(s, LimitMessages())
		var body bytes.Buffer
		msg := `{"login":"` + strings.Repeat("x", tt.login) + `"}`
		if tt.compressed {
			z := gzip.NewWriter(&body)
			_, _ = z.Write([]byte(msg))
			_ = z.Close()
		} else {
			body.WriteString(msg)
		}
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path+"Login", &body)
		r.Header.Set("Content-Type", "application/json")
		if tt.compressed {
			r.Header.Set("Content-Encoding", "gzip")
		}
		w := httptest.NewRecorder()
		LimitRequests(h).ServeHTTP(w, r)
		if s.called != tt.want || s.timed != tt.want {
			t.Errorf("%s: let in = %v, with a deadline = %v, status %d", tt.name, s.called, s.timed, w.Code)
		}
	}
}
