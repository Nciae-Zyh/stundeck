package cloudflare

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestImportedTunnelPreservesSharedConfigurationAndNeverDeletesRemote(t *testing.T) {
	const id = "00000000-0000-4000-8000-000000000001"
	config := json.RawMessage(`{"ingress":[{"hostname":"one.example.com","path":"/api/.*","service":"https://10.0.0.1:443","originRequest":{"noTLSVerify":true,"httpHostHeader":"internal.example"}},{"hostname":"two.other.com","service":"tcp://10.0.0.2:3306"},{"service":"http_status:404"}],"originRequest":{"connectTimeout":30},"warp-routing":{"enabled":true}}`)
	version := int64(7)
	mutations := 0
	c, _ := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != "GET" {
			mutations++
		}
		base := "/accounts/account-1/cfd_tunnel/" + id
		switch r.URL.Path {
		case base:
			cfReply(w, 200, Tunnel{ID: id, Name: "Original shared tunnel", ConfigSrc: "cloudflare"})
			return true
		case base + "/configurations":
			if r.Method == "PUT" {
				var input TunnelConfiguration
				if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
					t.Fatal(err)
				}
				config = input.Config
				version++
			}
			cfReply(w, 200, TunnelConfiguration{Config: config, Version: version})
			return true
		case base + "/token":
			cfReply(w, 200, "private-connector-token")
			return true
		}
		return false
	})
	p := testPublisher(t, c)
	ctx := context.Background()
	svc, err := p.ImportTunnel(ctx, "conn", id, "imported", "http2")
	if err != nil {
		t.Fatal(err)
	}
	if svc.Enabled || svc.TunnelID != id || svc.TunnelTransport != "http2" {
		t.Fatalf("unexpected import: %+v", svc)
	}
	stored, err := p.Store.Service(ctx, svc.ID)
	if err != nil || string(stored.TunnelConfig) != string(config) || stored.TunnelConfigVersion != 7 {
		t.Fatalf("snapshot was not retained: %v", err)
	}
	if _, err = p.ImportTunnel(ctx, "conn", id, "duplicate", ""); err == nil {
		t.Fatal("duplicate import accepted")
	}
	for i := 0; i < 2; i++ {
		token, err := p.TunnelToken(ctx, svc)
		if err != nil || token != "private-connector-token" {
			t.Fatalf("connector preparation: %v", err)
		}
	}
	if mutations != 0 {
		t.Fatal("import or connector restart changed the shared tunnel")
	}
	_, err = p.UpdateImportedTunnelConfiguration(ctx, svc, TunnelConfiguration{Config: config, Version: 6})
	if !errors.Is(err, ErrTunnelConfigConflict) || mutations != 0 {
		t.Fatal("stale edit overwrote remote state")
	}
	changed := json.RawMessage(strings.Replace(string(config), "10.0.0.1:443", "10.0.0.3:443", 1))
	result, err := p.UpdateImportedTunnelConfiguration(ctx, svc, TunnelConfiguration{Config: changed, Version: 7})
	if err != nil || result.Version != 8 || !strings.Contains(string(result.Config), `"noTLSVerify":true`) || !strings.Contains(string(result.Config), `"warp-routing"`) {
		t.Fatalf("config lost settings: %s %v", result.Config, err)
	}
	if err = p.Cleanup(ctx, svc); err != nil {
		t.Fatal(err)
	}
	if mutations != 1 {
		t.Fatalf("cleanup touched remote resources: %d writes", mutations)
	}
	resources, _ := p.Store.CloudflareResources(ctx, "conn")
	if len(resources) != 0 {
		t.Fatal("local ownership record remains")
	}
}

func TestConnectionSelectsAuthorizedZoneForHostname(t *testing.T) {
	c, _ := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/zones":
			cfReply(w, 200, []Zone{{ID: "zone-2", Name: "other.com"}, {ID: "zone-3", Name: "nested.other.com"}})
			return true
		case "/zones/zone-2":
			cfReply(w, 200, Zone{ID: "zone-2", Name: "other.com", Status: "active"})
			return true
		case "/zones/zone-3":
			cfReply(w, 200, Zone{ID: "zone-3", Name: "nested.other.com", Status: "active"})
			return true
		}
		return false
	})
	p := testPublisher(t, c)
	for _, tc := range []struct{ host, zone string }{{"app.example.com", "zone-1"}, {"app.other.com", "zone-2"}, {"app.nested.other.com", "zone-3"}} {
		_, connection, zone, err := p.ClientFor(context.Background(), "conn", tc.host)
		if err != nil || zone.ID != tc.zone || connection.ID != "conn" {
			t.Fatalf("host %s: %s %v", tc.host, zone.ID, err)
		}
	}
	for _, host := range []string{"badother.com", "other.com.attacker.test"} {
		if _, _, _, err := p.ClientFor(context.Background(), "conn", host); err == nil {
			t.Fatalf("foreign host accepted: %s", host)
		}
	}
}

func TestImportedTunnelConfigurationRequiresCatchAll(t *testing.T) {
	for _, raw := range []string{`null`, `{}`, `{"ingress":[{"hostname":"app.example.com","service":"http://localhost:80"}]}`, `{"ingress":[{}]}`} {
		if validateTunnelConfiguration(json.RawMessage(raw)) == nil {
			t.Fatalf("invalid configuration accepted: %s", raw)
		}
	}
}
