package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Nciae-Zyh/stundeck/internal/engine"
	"github.com/Nciae-Zyh/stundeck/internal/store"
)

func mappingTestServer(t *testing.T) (*Server, store.Service) {
	t.Helper()
	s := featureServer(t)
	ctx := context.Background()
	if err := s.store.CreateAdmin(ctx, store.User{ID: "admin", Username: "admin", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := s.store.CreateSession(ctx, store.Session{Token: "test-session", UserID: "admin", CSRFToken: "test-csrf", ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	svc := store.Service{ID: "one", Name: "Test", TargetHost: "192.0.2.2", TargetPort: 8080,
		Protocol: "tcp", PublishMode: "redirect", CloudflareConnectionID: "conn", EntryHostname: "service.example.com",
		Status: "healthy", Enabled: true, PublicIP: "203.0.113.2", PublicPort: 12345, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if err := s.store.CreateService(ctx, svc); err != nil {
		t.Fatal(err)
	}
	return s, svc
}

func mappingRequest(s *Server, method, path, token string, session, csrf bool, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:1234"
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	if session {
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
	}
	if csrf {
		r.Header.Set("X-CSRF-Token", "test-csrf")
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}

func issueMappingKey(t *testing.T, s *Server) string {
	t.Helper()
	return issueMappingKeyWithLifetime(t, s, `{"expiresInSeconds":3600}`)
}

func issueMappingKeyWithLifetime(t *testing.T, s *Server, body string) string {
	t.Helper()
	w := mappingRequest(s, "POST", "/api/v1/services/one/mapping-key", "", true, true, body)
	if w.Code != http.StatusCreated {
		t.Fatalf("issue: %d %s", w.Code, w.Body.String())
	}
	var value struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &value); err != nil || len(value.Token) != 43 {
		t.Fatalf("invalid token response: %v", err)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("key response is cacheable")
	}
	return value.Token
}

func TestMappingKeyAuthorizationLifecycle(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"expiring", `{"expiresInSeconds":3600}`},
		{"permanent", `{"neverExpires":true}`},
	} {
		t.Run(tc.name, func(t *testing.T) { testMappingKeyAuthorizationLifecycle(t, tc.body) })
	}
}

func testMappingKeyAuthorizationLifecycle(t *testing.T, body string) {
	t.Helper()
	s, svc := mappingTestServer(t)
	key := issueMappingKeyWithLifetime(t, s, body)
	for _, tc := range []struct {
		name, method, path, token string
		session, csrf             bool
		code                      int
	}{
		{"anonymous", "GET", "/api/v1/services/one/mapping", "", false, false, 401},
		{"key", "GET", "/api/v1/services/one/mapping", key, false, false, 200},
		{"login", "GET", "/api/v1/services/one/mapping", "", true, false, 200},
		{"invalid key must not fall back to login", "GET", "/api/v1/services/one/mapping", "invalid", true, false, 401},
		{"another service", "GET", "/api/v1/services/two/mapping", key, false, false, 401},
		{"no URL keys", "GET", "/api/v1/services/one/mapping?key=" + key, "", true, false, 400},
		{"no admin access", "GET", "/api/v1/services", key, false, false, 401},
		{"no key management", "POST", "/api/v1/services/one/mapping-key", key, false, true, 401},
		{"CSRF required", "POST", "/api/v1/services/one/mapping-key", "", true, false, 403},
		{"revoke CSRF required", "DELETE", "/api/v1/services/one/mapping-key", "", true, false, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := mappingRequest(s, tc.method, tc.path, tc.token, tc.session, tc.csrf, `{}`)
			if w.Code != tc.code {
				t.Fatalf("got %d want %d: %s", w.Code, tc.code, w.Body.String())
			}
		})
	}
	w := mappingRequest(s, "GET", "/api/v1/services/one/mapping", key, false, false, "")
	for _, private := range []string{"targetHost", "targetPort", "cloudflareConnectionId", "lastError", "token", "203.0.113.2", "publicPort"} {
		if strings.Contains(w.Body.String(), private) {
			t.Fatalf("inactive process leaked %s", private)
		}
	}
	if !strings.Contains(w.Body.String(), `"available":false`) {
		t.Fatal("stale database mapping advertised as live")
	}
	w = mappingRequest(s, "GET", "/api/v1/services/one/mapping-key", "", true, false, "")
	if strings.Contains(w.Body.String(), key) || strings.Contains(w.Body.String(), "TokenHash") || strings.Contains(w.Body.String(), "scope") {
		t.Fatal("metadata leaked credential")
	}
	newKey := issueMappingKeyWithLifetime(t, s, body)
	if mappingRequest(s, "GET", "/api/v1/services/one/mapping", key, false, false, "").Code != 401 {
		t.Fatal("rotated key still valid")
	}
	if mappingRequest(s, "GET", "/api/v1/services/one/mapping", newKey, false, false, "").Code != 200 {
		t.Fatal("new key invalid")
	}
	svc.TargetPort++
	if err := s.store.UpdateService(context.Background(), svc); err != nil {
		t.Fatal(err)
	}
	if mappingRequest(s, "GET", "/api/v1/services/one/mapping", newKey, false, false, "").Code != 401 {
		t.Fatal("key followed a different target")
	}
	newKey = issueMappingKeyWithLifetime(t, s, body)
	if mappingRequest(s, "DELETE", "/api/v1/services/one/mapping-key", "", true, true, "").Code != 204 {
		t.Fatal("revoke failed")
	}
	if mappingRequest(s, "GET", "/api/v1/services/one/mapping", newKey, false, false, "").Code != 401 {
		t.Fatal("revoked key still valid")
	}
	expired := time.Now().Add(-time.Second)
	if _, err := s.store.RotateMappingKey(context.Background(), svc.ID, newKey, mappingScope(svc), &expired); err != nil {
		t.Fatal(err)
	}
	if mappingRequest(s, "GET", "/api/v1/services/one/mapping", newKey, false, false, "").Code != 401 {
		t.Fatal("expired key still valid")
	}
}

func TestMappingKeyLifetimeAndAccessPolicy(t *testing.T) {
	s, _ := mappingTestServer(t)
	for _, body := range []string{`{"expiresInSeconds":0}`, `{"expiresInSeconds":59}`, `{"expiresInSeconds":7776001}`, `{"expiresInSeconds":1e20}`, `{"neverExpires":true,"expiresInSeconds":3600}`, `{"neverExpires":true,"expiresInSeconds":0}`, `{"neverExpires":"true"}`} {
		if w := mappingRequest(s, "POST", "/api/v1/services/one/mapping-key", "", true, true, body); w.Code != 400 {
			t.Fatalf("lifetime accepted: %s", body)
		}
	}
	key := issueMappingKey(t, s)
	if err := s.store.SetAccessPolicy(context.Background(), store.AccessPolicy{Mode: "public", AllowedHosts: []string{"control.example.com"}}); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "https://control.example.com/api/v1/services/one/mapping", nil)
	r.RemoteAddr = "198.51.100.2:1234"
	r.Header.Set("Authorization", "Bearer "+key)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("public allowed request: %d", w.Code)
	}
	r.Host = "wrong.example.com"
	w = httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != 421 {
		t.Fatal("key bypassed host policy")
	}
	if err := s.store.SetAccessPolicy(context.Background(), store.AccessPolicy{Mode: "lan"}); err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal("key bypassed network policy")
	}
}

func TestMappingKeyLifetimeMetadata(t *testing.T) {
	s, _ := mappingTestServer(t)
	for _, tc := range []struct {
		name, body string
		lifetime   time.Duration
	}{
		{"default", `{}`, 7 * 24 * time.Hour},
		{"minimum", `{"expiresInSeconds":60}`, time.Minute},
		{"maximum", `{"expiresInSeconds":7776000}`, 90 * 24 * time.Hour},
		{"permanent", `{"neverExpires":true}`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := time.Now()
			token := issueMappingKeyWithLifetime(t, s, tc.body)
			w := mappingRequest(s, "GET", "/api/v1/services/one/mapping-key", "", true, false, "")
			var result struct {
				Key    store.MappingKey `json:"key"`
				Active bool             `json:"active"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != 200 || !result.Active {
				t.Fatalf("invalid metadata: %d %s, %v", w.Code, w.Body.String(), err)
			}
			if strings.Contains(w.Body.String(), token) {
				t.Fatal("metadata exposed query key")
			}
			if tc.lifetime == 0 {
				if result.Key.ExpiresAt != nil || !strings.Contains(w.Body.String(), `"expiresAt":null`) {
					t.Fatalf("permanent expiry not explicit: %s", w.Body.String())
				}
			} else if result.Key.ExpiresAt == nil || result.Key.ExpiresAt.Before(before.Add(tc.lifetime)) || result.Key.ExpiresAt.After(time.Now().Add(tc.lifetime)) {
				t.Fatalf("incorrect finite expiry: %s", w.Body.String())
			}
		})
	}
}

func TestCurrentMappingNeverAdvertisesStoppedOrInvalidEndpoints(t *testing.T) {
	svc := store.Service{ID: "one", Enabled: true, PublicIP: "203.0.113.2", PublicPort: 12345, Status: "healthy", MappingChangedAt: time.Now()}
	view := currentMapping(svc, true)
	if !view.Available || view.PublicIP != svc.PublicIP || view.PublicPort != svc.PublicPort || view.MappingChangedAt == nil || view.ExternalInboundVerified {
		t.Fatalf("unexpected mapping: %+v", view)
	}
	for _, status := range []string{"stopped", "error", "discovering", "tunnel_retrying", "unknown"} {
		svc.Status = status
		view := currentMapping(svc, true)
		if view.Available || view.PublicIP != "" || view.PublicPort != 0 || view.MappingChangedAt != nil {
			t.Fatalf("stale mapping for %s", status)
		}
	}
	svc.Status = "healthy"
	for _, change := range []func(*store.Service){func(s *store.Service) { s.Enabled = false }, func(s *store.Service) { s.PublicIP = "invalid" }, func(s *store.Service) { s.PublicPort = 65536 }} {
		invalid := svc
		change(&invalid)
		if currentMapping(invalid, true).Available {
			t.Fatal("invalid mapping available")
		}
	}
	for _, mode := range []string{"direct", "quick", "tunnel", "warp"} {
		if mappingEligible(store.Service{PublishMode: mode, CloudflareConnectionID: "conn", EntryHostname: "test.example.com"}) {
			t.Fatalf("non-STUN mode %s eligible", mode)
		}
	}
}

func TestMappingHTTPTracksRunningProcessAndPortChanges(t *testing.T) {
	s, svc := mappingTestServer(t)
	svc.Protocol = "udp" // No TCP target probe; this test stays entirely offline.
	if err := s.store.UpdateService(context.Background(), svc); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(t.TempDir(), "fake-natmap")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\nexec sleep 60\n"), 0700); err != nil {
		t.Fatal(err)
	}
	s.engine = engine.NewManager(engine.Config{Binary: binary, NotifyBinary: binary}, s.store, s.logger)
	t.Cleanup(s.engine.StopAll)
	if err := s.engine.Start(context.Background(), svc); err != nil {
		t.Fatal(err)
	}
	key := issueMappingKey(t, s)
	for _, port := range []int{12345, 23456} {
		if _, err := s.store.SetServiceMapping(context.Background(), svc.ID, "203.0.113.2", port); err != nil {
			t.Fatal(err)
		}
		w := mappingRequest(s, "GET", "/api/v1/services/one/mapping", key, false, false, "")
		var body struct {
			Mapping mappingView `json:"mapping"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if w.Code != 200 || !body.Mapping.Available || body.Mapping.PublicPort != port || body.Mapping.PublicIP != "203.0.113.2" {
			t.Fatalf("mapping not refreshed: %s", w.Body.String())
		}
	}
	if err := s.engine.Stop(svc.ID); err != nil {
		t.Fatal(err)
	}
	w := mappingRequest(s, "GET", "/api/v1/services/one/mapping", key, false, false, "")
	if strings.Contains(w.Body.String(), "publicIp") || !strings.Contains(w.Body.String(), `"available":false`) {
		t.Fatalf("stopped mapping exposed: %s", w.Body.String())
	}
}
