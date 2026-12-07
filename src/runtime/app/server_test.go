package app

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
)

func TestRuntimeRequestBoundary(t *testing.T) {
	const address = "127.0.0.1:8080"
	const devOrigin = "http://127.0.0.1:5173"
	for _, tc := range []struct {
		name, environment, host, origin, site, token, authorization, method string
		wantStatus                                                          int
		wantOrigin                                                          string
	}{
		{name: "development preflight", environment: "development", origin: devOrigin, site: "same-site", method: http.MethodOptions, wantStatus: http.StatusNoContent, wantOrigin: devOrigin},
		{name: "development origin from localhost", environment: "development", origin: "http://localhost:5173", site: "cross-site", token: "secret", authorization: "Bearer secret", wantStatus: http.StatusNoContent, wantOrigin: "http://localhost:5173"},
		{name: "development origin disabled in production", environment: "production", origin: devOrigin, wantStatus: http.StatusForbidden},
		{name: "unrelated port", environment: "development", origin: "http://127.0.0.1:5174", wantStatus: http.StatusForbidden},
		{name: "no trusted hostname", host: "example.invalid:8080", wantStatus: http.StatusForbidden},
		{name: "cross-site without origin", site: "cross-site", wantStatus: http.StatusForbidden},
		{name: "write disabled until configured", wantStatus: http.StatusUnauthorized},
		{name: "no token supplied", token: "secret", wantStatus: http.StatusUnauthorized},
		{name: "wrong token", token: "secret", authorization: "Bearer secret2", wantStatus: http.StatusUnauthorized},
		{name: "local CLI", token: "secret", authorization: "Bearer secret", wantStatus: http.StatusNoContent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := fiber.New()
			trusted := runtimeOrigin(tc.environment, "http://"+address, "http://localhost:8080")
			app.Use(requireLocalRequest(address, "localhost:8080", trusted))
			app.Use(cors.New(cors.Config{AllowOriginsFunc: trusted, AllowMethods: "POST", AllowHeaders: "Authorization"}))
			app.Post("/rescan", requireWriteToken(tc.token), func(c *fiber.Ctx) error { return c.SendStatus(fiber.StatusNoContent) })
			method := tc.method
			if method == "" {
				method = http.MethodPost
			}
			req := httptest.NewRequest(method, "/rescan", nil)
			req.Host = address
			if tc.host != "" {
				req.Host = tc.host
			}
			req.Header.Set("Origin", tc.origin)
			req.Header.Set("Sec-Fetch-Site", tc.site)
			req.Header.Set("Authorization", tc.authorization)
			if method == http.MethodOptions {
				req.Header.Set("Access-Control-Request-Method", http.MethodPost)
				req.Header.Set("Access-Control-Request-Headers", "Authorization")
			}
			res, err := app.Test(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			if res.StatusCode != tc.wantStatus || res.Header.Get("Access-Control-Allow-Origin") != tc.wantOrigin {
				t.Fatalf("status %d, CORS origin %q, want %d, %q", res.StatusCode, res.Header.Get("Access-Control-Allow-Origin"), tc.wantStatus, tc.wantOrigin)
			}
		})
	}
}

type failedListener struct {
	net.Listener
	err error
}

func (listener failedListener) Accept() (net.Conn, error) {
	return nil, listener.err
}

func TestServeRuntimeReturnsOnListenerFailure(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	failure := errors.New("listener failed")
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if err := serveRuntime(ctx, fiber.New(fiber.Config{DisableStartupMessage: true}), failedListener{listener, failure}); !errors.Is(err, failure) {
		t.Fatalf("listener failure = %v", err)
	}
}

func TestServeRuntimeShutsDownWhenCanceled(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	done := make(chan error, 1)
	go func() {
		done <- serveRuntime(ctx, fiber.New(fiber.Config{DisableStartupMessage: true}), listener)
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("server did not shut down")
	}
}
