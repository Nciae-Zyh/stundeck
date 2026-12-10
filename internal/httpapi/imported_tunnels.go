package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	cf "github.com/Nciae-Zyh/stundeck/internal/cloudflare"
	"github.com/Nciae-Zyh/stundeck/internal/security"
	"github.com/Nciae-Zyh/stundeck/internal/store"
)

func (s *Server) cloudflareZones(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	zones, err := s.publisher.ConnectionZones(ctx, r.PathValue("id"))
	if err != nil {
		writeError(w, 400, "zone_access_failed", err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"zones": zones})
}

func (s *Server) cloudflareTunnels(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	tunnels, err := s.publisher.Tunnels(ctx, r.PathValue("id"))
	if err != nil {
		writeError(w, 400, "tunnel_access_failed", err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"tunnels": tunnels})
}

func (s *Server) importCloudflareTunnel(w http.ResponseWriter, r *http.Request) {
	s.serviceMu.Lock()
	defer s.serviceMu.Unlock()
	var input struct {
		Transport string `json:"transport"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	id, err := security.RandomToken(18)
	if err != nil {
		writeError(w, 500, "random_failed", "无法创建服务")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	service, err := s.publisher.ImportTunnel(ctx, r.PathValue("id"), r.PathValue("tunnelId"), id, input.Transport)
	if err != nil {
		writeError(w, 400, "tunnel_import_failed", err.Error())
		return
	}
	s.addEvent(ctx, store.Event{ServiceID: id, Type: "tunnel.imported", Level: "info", Message: "已接管现有 Tunnel 并保存完整路由配置，等待启动"})
	writeJSON(w, 201, map[string]any{"service": service})
}

func (s *Server) importedTunnelConfiguration(w http.ResponseWriter, r *http.Request) {
	s.serviceMu.Lock()
	defer s.serviceMu.Unlock()
	service, err := s.store.Service(r.Context(), r.PathValue("id"))
	if err != nil {
		mapStoreError(w, err)
		return
	}
	if service.TunnelID == "" {
		writeError(w, 400, "not_imported_tunnel", "此服务不是接管的 Tunnel")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	var configuration cf.TunnelConfiguration
	if r.Method == http.MethodPut {
		if !decodeJSON(w, r, &configuration) {
			return
		}
		configuration, err = s.publisher.UpdateImportedTunnelConfiguration(ctx, service, configuration)
	} else {
		configuration, err = s.publisher.ImportedTunnelConfiguration(ctx, service)
	}
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, cf.ErrTunnelConfigConflict) {
			status = http.StatusConflict
		}
		writeError(w, status, "tunnel_config_failed", err.Error())
		return
	}
	if r.Method == http.MethodPut {
		s.addEvent(ctx, store.Event{ServiceID: service.ID, Type: "tunnel.configured", Level: "info", Message: "Tunnel 路由配置已保存并回读确认"})
	}
	writeJSON(w, 200, map[string]any{"configuration": configuration})
}
