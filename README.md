# StunDeck

StunDeck 是一个本地优先、开源的 STUN 映射控制面板。它负责监管 NATMap 与 cloudflared，通过公网映射或 Cloudflare Tunnel 发布局域网服务，并管理 Cloudflare DNS、Redirect、HTTP 代理、Spectrum 和按域名配置的 Access。

> STUN 不是中继服务，也不能穿透所有 NAT。StunDeck 只自动化可行环境中的探测、保活、转发与发布，不会把对称型 NAT 或受限 CGNAT 变成公网入口。

## 当前能力

- 单节点 TCP/UDP NATMap 监管。
- 局域网目标可达性预检。
- 首页网络诊断：按 RFC 5780 展示 NAT 映射类型，并分别检查 TCP/UDP STUN 支持。
- 服务级 STUN 诊断：代理环境、TCP/UDP Binding、保活出口、目标协议、网关能力与映射进程。
- 可选的 UPnP / NAT-PMP 网关端口映射，适配 StunDeck 运行在普通局域网主机的场景。
- Cloudflare API Token 验证、Zone 选择、按功能权限检测与域名清单。
- Cloudflare DNS、HTTP 代理、Single Redirect、Tunnel、Quick Tunnel、WARP 私网、Workers 与 Spectrum 发布。
- 按域名配置 Cloudflare Access 邮箱允许策略，并回读确认。
- 仅支持明确记录在 Single Redirect 文档中的 `302` 和 `307`。
- 映射变化事件、持久化历史与自动同步。
- HMAC-SHA256 签名 Webhook、重试与 SSRF 防护。
- Argon2id 本地管理员密码、SameSite 会话与 CSRF 防护。
- 首次启动自定义管理员、TOTP 验证器 2FA。
- 仅本机／局域网／公网访问模式与 Host 域名/IP 白名单。
- AES-256-GCM 加密保存 Cloudflare Token 和 Webhook Secret。
- Vue 3 响应式 Dashboard。
- Docker Compose、Docker 镜像和原生二进制构建。

仓库、Docker 镜像、CI 和示例文件都不包含 Cloudflare Token、Global API Key 或默认管理员密码。

## 快速开始

### Docker Compose

Linux 主机或软路由是推荐运行环境。STUN 映射需要看到真实网络栈，因此容器使用 host network，但默认不会启用 `privileged`。

运行容器默认显式清空 HTTP、HTTPS 和 ALL_PROXY。镜像拉取阶段如需代理，只应临时配置 Docker 守护进程或拉取命令，启动 StunDeck 前必须撤销；管理页的“STUN 检测”会检查运行时代理变量。

```bash
docker compose up -d --build
```

打开 `http://服务器局域网IP:8080`，自行创建管理员用户名和密码，并选择控制面访问模式。首次初始化只接受本机或局域网请求；完成后可以在“控制面安全”中开启 TOTP 2FA、设置允许访问域名/IP，再添加 Cloudflare API Token。

控制台推荐顺序是：先查看首页 NAT/STUN 检测，再配置 Cloudflare，最后创建映射服务。Cloudflare 页可直接打开官方 Token 管理页面，并给出可复制的最小权限清单。

正式暴露管理页面前，请通过反向代理或 Cloudflare Tunnel 提供 HTTPS，并设置：

```yaml
environment:
  STUNDECK_SECURE_COOKIES: "true"
```

### 直接运行

需要 Go 1.25、Node.js 24、pnpm 10，以及可执行文件 `natmap`：

```bash
make bootstrap
make build
./bin/stundeck
```

`stundeck-notify` 和 `natmap` 必须位于 `PATH`，也可以通过环境变量指定完整路径。

### 飞牛 fnOS FPK

仓库包含飞牛管理的 Docker FPK 模板、安装/卸载向导和打包脚本。FPK 使用 host network，并把 fnOS 包数据目录映射到 `/var/lib/stundeck`；普通 Docker Compose 和原生二进制模式保持不变。

```bash
FNPACK_BIN=/absolute/path/to/fnpack \
FPK_VERSION=0.1.0 \
FPK_IMAGE_TAG=v0.1.0 \
make fpk
```

正式打包前必须先发布同标签的多架构镜像。完整的目录、安装配置、数据备份、升级和排障说明见 [飞牛 fnOS FPK 打包](scripts/fpk/README.md)。

## Cloudflare Token

不要使用 Global API Key。推荐创建仅限目标 Zone 的 API Token：

- Zone > Zone > Read
- Zone > DNS > Edit，仅在让 StunDeck 管理 DNS 时需要
- Zone > Single Redirect > Edit（Redirect）
- Account > Cloudflare Tunnel > Edit（Tunnel / WARP；限制到 Zone 所属账户）
- Account > Cloudflare One Networks > Edit（私网路由也接受 Tunnel Edit）
- Account > Workers Scripts > Edit + Zone > Workers Routes > Edit（Workers 代理，另需 DNS Edit）
- Access: Apps and Policies > Edit（Access；所选账户或 Zone）
- Zone > Zone Settings > Edit（Spectrum；另需套餐授权）
- Zone Resources > Include > Specific zone

详细说明见 [Cloudflare 配置](docs/cloudflare.md)。

## 工作方式

```text
NATMap mapping event
        ↓
internal authenticated callback
        ↓
SQLite desired/actual state
        ↓
optional UPnP / NAT-PMP gateway mapping
        ↓
Cloudflare single-rule reconcile + signed webhooks
```

StunDeck 为每个 Redirect Rule 写入稳定的 `ref`，只通过 Cloudflare 的单规则 API 更新自己的规则。DNS 记录也带有 `managed-by=stundeck:<service-id>` 注释；遇到同名非托管记录时会停止，不会接管用户已有资源。

## 网络与安全边界

- Cloudflare Redirect 只保护入口请求。浏览器收到 `Location` 后会直连公网 IP 和动态端口。
- 第二跳不会经过 Cloudflare WAF、Access 或缓存，并会暴露公网 IP/端口。
- DNS 不能保存端口，普通浏览器也不会使用 SRV 记录发现 Web 端口。
- HTTPS 直连必须配置目标域名，并让局域网服务持有覆盖该域名的有效证书。
- Cloudflare Redirect 不是 Tunnel；“STUN 检测”能证明本机 Binding 与映射进程正常，但公网入站仍需手机蜂窝网络或独立外部探针复核。
- StunDeck 不在主路由上运行时，可按服务启用 UPnP 或 NAT-PMP。留空网关会自动发现默认网关；多路由环境应明确填写网关 IP。
- 路由器端口映射默认关闭。启用后 StunDeck 只管理当前服务取得的公网端口，并在正常停止服务时撤销映射。
- 敏感管理服务优先使用 Cloudflare Tunnel，而不是 STUN Redirect。
- Docker Desktop 不适合作为正式 STUN 网关；推荐 Linux host network。
- `STUNDECK_LISTEN` 决定进程监听地址，控制面访问模式负责请求级限制；要从局域网或公网进入，两层都必须允许。
- 公网模式必须使用 HTTPS、强密码和域名/IP 白名单，并强烈建议开启 2FA。

## 文档

- [部署与运行](docs/deployment.md)
- [飞牛 fnOS FPK 打包](scripts/fpk/README.md)
- [Cloudflare 配置](docs/cloudflare.md)
- [Webhook 协议](docs/webhooks.md)
- [授权映射查询 API](docs/mapping-api.md)
- [架构说明](docs/architecture.md)
- [安全策略](SECURITY.md)

## 社区链接

- [LINUX DO](https://linux.do/) — 真诚、友善、团结、专业的技术社区。

## 开源组件

StunDeck 使用 Apache-2.0 许可证。Docker 镜像包含 MIT 许可的 [NATMap](https://github.com/heiher/natmap)，版本和下载校验值固定在 Dockerfile 中；其许可证位于 [third_party/NATMap-LICENSE](third_party/NATMap-LICENSE)。

## Development status

The current release is an MVP. It is suitable for controlled self-hosted testing, but external reachability must still be verified from a different network. Named Tunnel, Quick Tunnel, WARP private routes and a fixed-origin Workers HTTPS proxy are available as explicit publishing modes. Multi-node agents and automatic fallback between modes remain future work.
