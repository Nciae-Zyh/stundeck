package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/Nciae-Zyh/stundeck/internal/security"
	"github.com/Nciae-Zyh/stundeck/internal/store"
)

func mappingEligible(service store.Service) bool {
	switch service.PublishMode {
	case "dns", "redirect", "proxy", "workers", "spectrum":
		return service.CloudflareConnectionID != "" && service.EntryHostname != ""
	default:
		return false
	}
}

// A key must not silently authorize a different target after configuration edits.
func mappingScope(service store.Service) string {
	data, _ := json.Marshal([]any{service.TargetHost, service.TargetPort, service.Protocol,
		service.PublishMode, service.CloudflareConnectionID, service.EntryHostname})
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

type mappingView struct {
	ServiceID               string     `json:"serviceId"`
	Name                    string     `json:"name"`
	Protocol                string     `json:"protocol"`
	PublishMode             string     `json:"publishMode"`
	EntryHostname           string     `json:"entryHostname"`
	Status                  string     `json:"status"`
	Available               bool       `json:"available"`
	PublicIP                string     `json:"publicIp,omitempty"`
	PublicPort              int        `json:"publicPort,omitempty"`
	MappingChangedAt        *time.Time `json:"mappingChangedAt,omitempty"`
	CheckedAt               time.Time  `json:"checkedAt"`
	ExternalInboundVerified bool       `json:"externalInboundVerified"`
}

func currentMapping(service store.Service, running bool) mappingView {
	view := mappingView{ServiceID: service.ID, Name: service.Name, Protocol: service.Protocol,
		PublishMode: service.PublishMode, EntryHostname: service.EntryHostname, Status: service.Status,
		CheckedAt: time.Now().UTC()}
	if !service.Enabled || !running || net.ParseIP(service.PublicIP) == nil || service.PublicPort < 1 || service.PublicPort > 65535 {
		return view
	}
	switch service.Status {
	case "mapped", "gateway_mapped", "healthy", "sync_error", "gateway_error":
		view.Available, view.PublicIP, view.PublicPort = true, service.PublicIP, service.PublicPort
		if !service.MappingChangedAt.IsZero() {
			view.MappingChangedAt = &service.MappingChangedAt
		}
	}
	return view
}

func (s *Server) serviceMapping(w http.ResponseWriter, r *http.Request) {
	s.serviceMu.Lock()
	defer s.serviceMu.Unlock()
	// Credentials belong in headers, never URLs (including when a cookie is present).
	if r.URL.RawQuery != "" {
		writeError(w, http.StatusBadRequest, "query_not_supported", "Use an Authorization header or a login session; query parameters are not accepted")
		return
	}
	service, serviceErr := s.store.Service(r.Context(), r.PathValue("id"))
	authorized := false
	if values, present := r.Header["Authorization"]; present {
		if len(values) == 1 {
			parts := strings.Fields(values[0])
			if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") && len(parts[1]) == 43 && serviceErr == nil {
				key, err := s.store.MappingKey(r.Context(), service.ID)
				authorized = err == nil && key.Accepts(parts[1], mappingScope(service), time.Now())
			}
		}
	} else if cookie, err := r.Cookie(sessionCookie); err == nil {
		_, authorized = s.loadSession(r.Context(), cookie.Value)
	}
	if !authorized {
		w.Header().Set("WWW-Authenticate", `Bearer realm="service-mapping"`)
		writeError(w, http.StatusUnauthorized, "mapping_authentication_required", "A valid service query key or login session is required")
		return
	}
	if serviceErr != nil {
		mapStoreError(w, serviceErr)
		return
	}
	if !mappingEligible(service) {
		writeError(w, http.StatusConflict, "mapping_not_supported", "This service needs a Cloudflare domain and a STUN publishing mode")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"mapping": currentMapping(service, s.engine.Running(service.ID))})
}

func (s *Server) getMappingKey(w http.ResponseWriter, r *http.Request) {
	s.serviceMu.Lock()
	defer s.serviceMu.Unlock()
	service, err := s.store.Service(r.Context(), r.PathValue("id"))
	if err != nil {
		mapStoreError(w, err)
		return
	}
	key, err := s.store.MappingKey(r.Context(), service.ID)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusOK, map[string]any{"key": nil, "active": false})
		return
	}
	if err != nil {
		mapStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"key": key, "active": mappingEligible(service) && key.Active(mappingScope(service), time.Now())})
}

func (s *Server) rotateMappingKey(w http.ResponseWriter, r *http.Request) {
	s.serviceMu.Lock()
	defer s.serviceMu.Unlock()
	service, err := s.store.Service(r.Context(), r.PathValue("id"))
	if err != nil {
		mapStoreError(w, err)
		return
	}
	if !mappingEligible(service) {
		writeError(w, http.StatusConflict, "mapping_not_supported", "This service needs a Cloudflare domain and a STUN publishing mode")
		return
	}
	var input struct {
		ExpiresInSeconds *int64 `json:"expiresInSeconds"`
		NeverExpires     bool   `json:"neverExpires"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if input.NeverExpires && input.ExpiresInSeconds != nil {
		writeError(w, http.StatusBadRequest, "invalid_key_lifetime", "Choose either neverExpires or expiresInSeconds")
		return
	}
	var expiresAt *time.Time
	if !input.NeverExpires {
		seconds := int64(7 * 24 * 60 * 60)
		if input.ExpiresInSeconds != nil {
			seconds = *input.ExpiresInSeconds
		}
		if seconds < 60 || seconds > 90*24*60*60 {
			writeError(w, http.StatusBadRequest, "invalid_key_lifetime", "Query key lifetime must be between 60 seconds and 90 days, or use neverExpires")
			return
		}
		expires := time.Now().Add(time.Duration(seconds) * time.Second)
		expiresAt = &expires
	}
	token, err := security.RandomToken(32)
	if err != nil {
		writeError(w, 500, "random_failed", "Unable to create query key")
		return
	}
	key, err := s.store.RotateMappingKey(r.Context(), service.ID, token, mappingScope(service), expiresAt)
	if err != nil {
		mapStoreError(w, err)
		return
	}
	s.addEvent(r.Context(), store.Event{ServiceID: service.ID, Type: "mapping_key.rotated", Level: "info", Message: "Service query key created or rotated"})
	writeJSON(w, http.StatusCreated, map[string]any{"key": key, "active": true, "token": token})
}

func (s *Server) revokeMappingKey(w http.ResponseWriter, r *http.Request) {
	s.serviceMu.Lock()
	defer s.serviceMu.Unlock()
	service, err := s.store.Service(r.Context(), r.PathValue("id"))
	if err != nil {
		mapStoreError(w, err)
		return
	}
	if err := s.store.RevokeMappingKey(r.Context(), service.ID); err != nil {
		mapStoreError(w, err)
		return
	}
	s.addEvent(r.Context(), store.Event{ServiceID: service.ID, Type: "mapping_key.revoked", Level: "info", Message: "Service query key revoked"})
	w.WriteHeader(http.StatusNoContent)
}
