# 映射查询 API

为已绑定 Cloudflare 连接和发布域名的 STUN 服务提供只读查询。支持 DNS、Redirect（302/307）、HTTP 代理、Workers 和 Spectrum；Tunnel、Quick Tunnel、WARP 没有 STUN 公网 IP/端口，因此不提供此接口。

## 控制台设置

1. 给 StunDeck 控制台配置 HTTPS 入口，例如 `https://control.example.com`。可以使用 Cloudflare Tunnel。
2. 在「安全设置」中允许该控制台域名，并选择需要的访问范围。查询接口遵守同一套来源网络和 Host 限制，不会绕过安全设置。
3. 在「映射服务 → 映射 API」中创建此服务的查询 Key，选择有效期（包括「永久有效」）并保存到调用方的密钥配置。Key 原文仅在创建或轮换时显示一次。已有 Key 可选择新有效期后轮换，调用方需要替换为新 Key。
4. 通过控制台域名调用 API。不要使用服务的 302 跳转域名作为 API 地址，它会跳转到业务服务。

## 查询

```bash
# 在调用方的秘密配置中设置 STUNDECK_MAPPING_KEY，不要写入公开脚本或 URL。
curl --fail-with-body \
  -H "Authorization: Bearer $STUNDECK_MAPPING_KEY" \
  'https://control.example.com/api/v1/services/SERVICE_ID/mapping'
```

已登录的客户端也可使用现有 `stundeck_session` Cookie 调用同一 GET 接口，不需要另建 Key。登录仍走 `/api/v1/auth/login`，启用 TOTP 时仍需提供验证码；查询 Key 不能登录或调用管理接口。不要在浏览器跨域前端嵌入 Key，应由自己的后端请求。

成功返回 HTTP 200：

```json
{
  "mapping": {
    "serviceId": "SERVICE_ID",
    "name": "NAS",
    "protocol": "tcp",
    "publishMode": "redirect",
    "entryHostname": "nas.example.com",
    "status": "healthy",
    "available": true,
    "publicIp": "203.0.113.10",
    "publicPort": 45678,
    "mappingChangedAt": "2026-12-10T01:00:00Z",
    "checkedAt": "2026-12-10T01:05:00Z",
    "externalInboundVerified": false
  }
}
```

`available` 表示本次查询时 NATMap 仍在运行且有当前映射；不是公网连通性证明。`externalInboundVerified` 固定为 `false`，需要调用方用独立外部网络验证。`mappingChangedAt` 是 IP 或端口最后变化时间，长期不变并不代表失效。`checkedAt` 是本次查询时间。

服务停止、启动中、进程退出或没有有效映射时仍返回 200，但 `available=false`，并省略 `publicIp`、`publicPort`、`mappingChangedAt`，避免客户端使用旧端口。CF 同步失败或网关放行失败时可能仍有有效 STUN 映射，请同时检查 `status`。建议每 30–60 秒查询，并对失败退避重试。

常见错误：401 表示 Key 无效、过期、被撤销、服务配置变更或尚未登录；403 表示来源网络不允许；421 表示控制台 Host 不允许；409 表示服务类型不支持。接口不接受任何查询参数（400）；提供无效 Authorization 时不会回退使用 Cookie。

## Key 管理

下列接口只接受已登录管理员会话，POST/DELETE 还必须发送登录返回的 `X-CSRF-Token`：

| 方法 | 路径 | 用途 |
| --- | --- | --- |
| GET | `/api/v1/services/{id}/mapping-key` | 获取创建/到期时间和 active 状态，不返回 Key |
| POST | `/api/v1/services/{id}/mapping-key` | 创建或轮换；定期过期 `{"expiresInSeconds":604800}`，永久有效 `{"neverExpires":true}` |
| DELETE | `/api/v1/services/{id}/mapping-key` | 立即撤销 |

每个服务同时只有一个 Key，默认有效期 7 天，允许 60 秒至 90 天，也可显式选择永久有效。`neverExpires=true` 时不要同时传 `expiresInSeconds`，否则返回 400；`expiresInSeconds=0` 不表示永久，仍返回 400。POST 返回 201，含 `key` 元数据、`active` 和仅此一次的 `token`。永久 Key 的 `key.expiresAt` 为 `null`，定期过期 Key 仍返回时间字符串。GET 元数据接口使用同一格式。

永久 Key 不会自动过期，仍可随时撤销或轮换。轮换立即替换旧 Key；自动化客户端可以用管理员登录会话定期轮换，但普通查询只需服务 Key。已有 Key 的有效期不会因升级而改变。

Key 由 32 字节密码学随机数生成，数据库仅存 SHA-256 摘要。它只授权指定服务；变更目标主机、目标端口、协议、发布模式、Cloudflare 连接或发布域名后原 Key 失效，须重新创建。删除服务同时删除其 Key。响应禁止缓存，接口不返回本地目标、Cloudflare Token、管理凭据或内部错误详情。
