package health

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1/authv1connect"
)

func TestCheck(t *testing.T) {
	mux := http.NewServeMux()
	mux.Handle(authv1connect.NewHealthServiceHandler(NewService("v1.2.3")))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	client := authv1connect.NewHealthServiceClient(srv.Client(), srv.URL)
	res, err := client.Check(context.Background(), &authv1.CheckRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if res.GetVersion() != "v1.2.3" {
		t.Errorf("Version = %q, want v1.2.3", res.GetVersion())
	}
}
