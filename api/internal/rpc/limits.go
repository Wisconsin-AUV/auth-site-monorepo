package rpc

import (
	"context"
	"net/http"
	"time"

	"connectrpc.com/connect"
)

const (
	// maxMessage has room for the biggest request, an app with its icon.
	maxMessage = 256 << 10
	// maxRequestTime is longer than anything here waits for an email to send.
	maxRequestTime = 30 * time.Second
)

// LimitMessages counts a message's size after unpacking it, unlike
// LimitRequests. A few compressed kilobytes could otherwise fill the memory.
func LimitMessages() connect.HandlerOption {
	return connect.WithReadMaxBytes(maxMessage)
}

// LimitRequests stops anyone from holding on to the server with a huge or
// endless request.
func LimitRequests(next http.Handler) http.Handler {
	return http.MaxBytesHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), maxRequestTime)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	}), maxMessage)
}
