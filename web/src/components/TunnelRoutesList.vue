<script setup lang="ts">
import { computed } from 'vue'
import type { Service, TunnelRoute } from '../types'
import { tunnelOrigin, tunnelRouteURL } from '../tunnelRoutes'

const props = defineProps<{ service: Service }>()
defineEmits<{ edit: [route: TunnelRoute] }>()
const rows = computed(() => (props.service.tunnelConfig?.ingress ?? []).map((route) => ({ route, origin: tunnelOrigin(route.service), url: tunnelRouteURL(route) })))
</script>

<template>
  <div class="tunnel-overview">
    <p class="route-note">以下域名共用此隧道。停止隧道会影响所有路由。</p>
    <table v-if="rows.length" class="route-table">
      <caption class="sr-only">{{ service.name }} 的域名与回源地址</caption>
      <thead><tr><th scope="col">域名 / 路径</th><th scope="col">回源 IP / 主机名</th><th scope="col">端口 / 协议</th><th scope="col">管理</th></tr></thead>
      <tbody>
        <tr v-for="({ route, origin, url }, index) in rows" :key="index">
          <td class="route-domain">
            <a v-if="url" :href="url" target="_blank" rel="noreferrer">{{ route.hostname }} ↗</a>
            <strong v-else>{{ route.hostname || (route.path ? '任意域名' : '兜底路由') }}</strong>
            <small v-if="route.path">路径：<code>{{ route.path }}</code></small>
            <small v-else>{{ route.hostname ? '所有路径' : '未匹配其他规则的请求' }}</small>
          </td>
          <td class="route-origin"><span class="mobile-label">回源 IP / 主机名</span><code>{{ origin.host }}</code><small v-if="origin.web || origin.port !== '—'">{{ origin.address }}</small></td>
          <td class="route-port"><span class="mobile-label">端口 / 协议</span><strong>{{ origin.port }}</strong><small>{{ origin.protocol }}</small></td>
          <td class="route-actions"><button class="text-button" type="button" :aria-label="`编辑路由 ${route.hostname || '兜底路由'}${route.path ? ` ${route.path}` : ''}`" @click="$emit('edit', route)">编辑路由</button></td>
        </tr>
      </tbody>
    </table>
    <p v-else class="form-hint">尚未读取隧道路由，请点击「管理全部路由」读取云端配置。</p>
  </div>
</template>

<style scoped>
.tunnel-overview { min-width: 0; padding: 0 1rem 1rem; }
.route-note { color: var(--muted); font-size: .7rem; line-height: 1.6; }
.route-table { width: 100%; table-layout: fixed; border-collapse: collapse; text-align: left; font-size: .76rem; }
th { color: var(--muted); font-weight: 500; font-size: .68rem; }
th:nth-child(1) { width: 42%; } th:nth-child(2) { width: 30%; } th:nth-child(3) { width: 15%; } th:nth-child(4) { width: 13%; }
th, td { padding: .85rem .65rem; border-bottom: 1px solid var(--line); vertical-align: top; overflow-wrap: anywhere; }
td small { display: block; margin-top: .35rem; color: var(--muted); font-size: .66rem; line-height: 1.6; }
.route-domain a { color: var(--cyan); }
.route-domain strong, .route-port strong { font-weight: 500; }
.route-actions { text-align: right; }
.route-actions button { white-space: nowrap; }
.mobile-label { display: none; }
.sr-only { position: absolute; width: 1px; height: 1px; padding: 0; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
@media (max-width: 760px) {
  .tunnel-overview { padding: 0 .5rem .5rem; }
  .route-table, tbody { display: block; }
  thead { display: none; }
  tr { display: grid; grid-template-columns: minmax(0, 1fr) minmax(5rem, .4fr); gap: .75rem; padding: 1rem .5rem; border-bottom: 1px solid var(--line); }
  td { display: block; padding: 0; border: 0; }
  .route-domain, .route-actions { grid-column: 1 / -1; }
  .route-actions { text-align: left; }
  .mobile-label { display: block; margin-bottom: .35rem; color: var(--muted); font-size: .62rem; }
}
</style>
