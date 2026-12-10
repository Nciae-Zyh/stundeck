package cloudflare

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"time"

	"github.com/Nciae-Zyh/stundeck/internal/store"
)

var tunnelIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-(?:[0-9a-fA-F]{4}-){3}[0-9a-fA-F]{12}$`)

type TunnelConfiguration struct {
	Config  json.RawMessage `json:"config"`
	Version int64           `json:"version"`
}

func (p *Publisher) ConnectionZones(ctx context.Context, id string) ([]Zone, error) {
	c, _, _, err := p.ClientFor(ctx, id)
	if err != nil {
		return nil, err
	}
	return c.Zones(ctx)
}

func (p *Publisher) Tunnels(ctx context.Context, connectionID string) ([]Tunnel, error) {
	c, _, zone, err := p.ClientFor(ctx, connectionID)
	if err != nil {
		return nil, err
	}
	if zone.Account.ID == "" {
		return nil, errors.New("连接未返回 Cloudflare 账户 ID")
	}
	return listAll[Tunnel](ctx, c, "/accounts/"+escaped(zone.Account.ID)+"/cfd_tunnel?is_deleted=false", 50)
}

func remoteTunnel(ctx context.Context, c *Client, accountID, tunnelID string) (Tunnel, TunnelConfiguration, error) {
	var tunnel Tunnel
	var configuration TunnelConfiguration
	if accountID == "" || !tunnelIDPattern.MatchString(tunnelID) {
		return tunnel, configuration, errors.New("账户或 Tunnel ID 无效")
	}
	base := "/accounts/" + escaped(accountID) + "/cfd_tunnel/" + escaped(tunnelID)
	if err := c.do(ctx, http.MethodGet, base, nil, &tunnel); err != nil {
		return tunnel, configuration, err
	}
	if tunnel.ID != tunnelID || tunnel.ConfigSrc != "cloudflare" {
		return tunnel, configuration, errors.New("只支持接管 Cloudflare 远程管理的 Tunnel")
	}
	err := c.do(ctx, http.MethodGet, base+"/configurations", nil, &configuration)
	if err == nil {
		err = validateTunnelConfiguration(configuration.Config)
	}
	return tunnel, configuration, err
}

// Importing retains the remote ID, DNS and the complete configuration. Starting
// or restarting a connector must never replace a shared tunnel's ingress list.
func (p *Publisher) ImportTunnel(ctx context.Context, connectionID, tunnelID, serviceID, transport string) (store.Service, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if transport != "" && transport != "auto" && transport != "http2" && transport != "quic" {
		return store.Service{}, errors.New("Tunnel 连接协议无效")
	}
	services, err := p.Store.Services(ctx)
	if err != nil {
		return store.Service{}, err
	}
	for _, service := range services {
		if service.TunnelID == tunnelID {
			return store.Service{}, errors.New("此 Tunnel 已在 StunDeck 中接管")
		}
		if service.PublishMode == "tunnel" || service.PublishMode == "warp" {
			resource, e := p.Store.CloudflareResource(ctx, service.CloudflareConnectionID, service.ID, "tunnel")
			if e == nil && resource.RemoteID == tunnelID {
				return store.Service{}, errors.New("此 Tunnel 已由现有 StunDeck 服务管理")
			}
			if e != nil && !errors.Is(e, store.ErrNotFound) {
				return store.Service{}, e
			}
		}
	}
	c, _, zone, err := p.ClientFor(ctx, connectionID)
	if err != nil {
		return store.Service{}, err
	}
	tunnel, configuration, err := remoteTunnel(ctx, c, zone.Account.ID, tunnelID)
	if err != nil {
		return store.Service{}, err
	}
	service := store.Service{ID: serviceID, Name: "Tunnel · " + tunnel.Name, PublishMode: "tunnel", CloudflareConnectionID: connectionID,
		Protocol: "tcp", TunnelProtocol: "http", Scheme: "http", GatewayMode: "none", Status: "stopped",
		TunnelID: tunnel.ID, TunnelConfig: configuration.Config, TunnelConfigVersion: configuration.Version, TunnelTransport: transport,
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	if err = p.Store.CreateService(ctx, service); err != nil {
		return store.Service{}, err
	}
	return service, nil
}

func (p *Publisher) syncImportedTunnel(ctx context.Context, c *Client, connection store.CloudflareConnection, zone Zone, service store.Service) (SyncResult, error) {
	if service.PublishMode != "tunnel" {
		return SyncResult{}, errors.New("接管 Tunnel 的发布方式不能改变")
	}
	_, configuration, err := remoteTunnel(ctx, c, zone.Account.ID, service.TunnelID)
	if err != nil {
		return SyncResult{}, err
	}
	if err = p.Store.SetTunnelConfiguration(ctx, service.ID, configuration.Config, configuration.Version); err != nil {
		return SyncResult{}, err
	}
	err = p.Store.SaveCloudflareResource(ctx, store.CloudflareResource{ConnectionID: connection.ID, OwnerID: service.ID, Kind: "imported_tunnel", RemoteID: service.TunnelID})
	return SyncResult{ResourceID: service.TunnelID}, err
}

func (p *Publisher) ImportedTunnelConfiguration(ctx context.Context, service store.Service) (TunnelConfiguration, error) {
	c, _, zone, err := p.ClientFor(ctx, service.CloudflareConnectionID)
	if err != nil {
		return TunnelConfiguration{}, err
	}
	_, configuration, err := remoteTunnel(ctx, c, zone.Account.ID, service.TunnelID)
	return configuration, err
}

var ErrTunnelConfigConflict = errors.New("Tunnel 配置已在其他位置更新，请重新读取后再保存")

func (p *Publisher) UpdateImportedTunnelConfiguration(ctx context.Context, service store.Service, input TunnelConfiguration) (TunnelConfiguration, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := validateTunnelConfiguration(input.Config); err != nil {
		return TunnelConfiguration{}, err
	}
	c, _, zone, err := p.ClientFor(ctx, service.CloudflareConnectionID)
	if err != nil {
		return TunnelConfiguration{}, err
	}
	_, current, err := remoteTunnel(ctx, c, zone.Account.ID, service.TunnelID)
	if err != nil {
		return current, err
	}
	if input.Version != current.Version {
		return current, ErrTunnelConfigConflict
	}
	var updated TunnelConfiguration
	path := "/accounts/" + escaped(zone.Account.ID) + "/cfd_tunnel/" + escaped(service.TunnelID) + "/configurations"
	if err = c.do(ctx, http.MethodPut, path, map[string]any{"config": input.Config}, &updated); err != nil {
		return updated, err
	}
	// Read back the authoritative version before recording the local snapshot.
	if err = c.do(ctx, http.MethodGet, path, nil, &updated); err != nil {
		return updated, err
	}
	err = p.Store.SetTunnelConfiguration(ctx, service.ID, updated.Config, updated.Version)
	return updated, err
}

func validateTunnelConfiguration(raw json.RawMessage) error {
	if len(raw) > 1<<20 {
		return errors.New("Tunnel 配置过大")
	}
	var config struct {
		Ingress []struct {
			Hostname string `json:"hostname"`
			Path     string `json:"path"`
			Service  string `json:"service"`
		} `json:"ingress"`
	}
	if err := json.Unmarshal(raw, &config); err != nil || len(config.Ingress) == 0 {
		return errors.New("Tunnel 配置必须包含 ingress 路由")
	}
	for i, route := range config.Ingress {
		if route.Service == "" {
			return fmt.Errorf("第 %d 条路由缺少 service", i+1)
		}
		if i == len(config.Ingress)-1 && (route.Hostname != "" || route.Path != "") {
			return errors.New("最后一条路由必须是无 hostname/path 的兜底规则")
		}
	}
	return nil
}
