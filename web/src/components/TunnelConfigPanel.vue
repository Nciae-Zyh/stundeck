<script setup lang="ts">
import { computed, nextTick, onMounted, ref } from 'vue'
import { api } from '../api'
import type { Service, TunnelConfig as Config, TunnelRoute as Route } from '../types'
import { findTunnelRoute } from '../tunnelRoutes'
const props = defineProps<{ service: Service; route?: Route }>()
const emit = defineEmits<{ changed: []; close: [] }>()
const config = ref<Config | null>(null)
const panel = ref<HTMLElement>()
const targetRoute = ref(props.route)
const selectedIndex = ref<number | null>(null)
const visibleRoutes = computed(() => (config.value?.ingress ?? []).map((route, index) => ({ route, index })).filter(({ index }) => selectedIndex.value === null || index === selectedIndex.value))
const version = ref(0)
const raw = ref('')
const advanced = ref(false)
const busy = ref(false)
const error = ref('')
const message = ref('')
function parseConfig(text: string): Config {
  const value = JSON.parse(text)
  if (!value || typeof value !== 'object' || !Array.isArray(value.ingress) || !value.ingress.length || value.ingress.some((route: unknown) => !route || typeof route !== 'object' || typeof (route as Route).service !== 'string')) throw new Error('配置必须包含有效的 ingress 路由数组')
  return value as Config
}
async function load() {
  busy.value = true; error.value = ''; message.value = ''
  try {
    const result = await api<{ configuration: { config: Config; version: number } }>(`/api/v1/services/${props.service.id}/tunnel-config`)
    if (targetRoute.value) {
      const index = findTunnelRoute(result.configuration.config.ingress, targetRoute.value)
      if (index < 0) throw new Error('这条路由已变化或存在重复匹配，请先点击「同步 CF」刷新列表，或使用「管理全部路由」。')
      selectedIndex.value = index
    }
    config.value = result.configuration.config; version.value = result.configuration.version
    raw.value = JSON.stringify(config.value, null, 2); advanced.value = false
  } catch (cause) { config.value = null; error.value = cause instanceof Error ? cause.message : '读取失败' }
  finally { busy.value = false }
}
function toggleAdvanced() {
  if (!advanced.value) raw.value = JSON.stringify(config.value, null, 2)
  else {
    try { config.value = parseConfig(raw.value) }
    catch { error.value = '配置 JSON 格式有误'; return }
  }
  advanced.value = !advanced.value
}
async function save() {
  busy.value = true; error.value = ''; message.value = ''
  try {
    const value = advanced.value ? parseConfig(raw.value) : config.value
    const result = await api<{ configuration: { config: Config; version: number } }>(`/api/v1/services/${props.service.id}/tunnel-config`, { method: 'PUT', body: JSON.stringify({ config: value, version: version.value }) })
    config.value = result.configuration.config; version.value = result.configuration.version
    if (selectedIndex.value !== null) targetRoute.value = { ...config.value.ingress[selectedIndex.value]! }
    raw.value = JSON.stringify(config.value, null, 2)
    message.value = '路由已保存并回读确认，运行中的连接会自动接收配置。'; emit('changed')
  } catch (cause) { error.value = cause instanceof Error ? cause.message : '保存失败' }
  finally { busy.value = false }
}
onMounted(async () => {
  await load()
  await nextTick()
  panel.value?.scrollIntoView({ block: 'start' })
  panel.value?.querySelector('input')?.focus({ preventScroll: true })
})
</script>

<template>
  <section ref="panel" class="permission-card tunnel-editor">
    <header><div><p class="eyebrow">TUNNEL ROUTES</p><h3>{{ selectedIndex !== null ? `编辑路由 · ${targetRoute?.hostname || '兜底路由'}` : service.name }}</h3></div><button class="text-button" @click="emit('close')">收起</button></header>
    <p class="form-hint">{{ selectedIndex !== null ? '编辑当前路由，保存时保留隧道内其他路由及回源设置。' : '可编辑多条域名和路径路由；高级配置包含原有 TLS、Host 请求头及其他回源设置。' }}保留现有 DNS 与 Access。</p>
    <p v-if="busy" class="form-hint" role="status">正在读取或保存路由…</p>
    <p v-if="error" class="error-text">{{ error }}</p><p v-if="message" class="form-hint">{{ message }}</p>
    <button v-if="!config && error" class="button secondary" :disabled="busy" @click="load">重新读取</button>
    <template v-if="config">
      <div v-if="!advanced" class="tunnel-routes">
        <div v-for="{ route, index: i } in visibleRoutes" :key="i" class="form-grid tunnel-route">
          <template v-if="i < config.ingress.length - 1">
            <label>域名<input v-model.trim="route.hostname" :disabled="busy" /></label>
            <label>路径匹配（可选）<input v-model="route.path" :disabled="busy" /></label>
          </template>
          <label class="span-2">{{ i === config.ingress.length - 1 ? '兜底响应' : '回源地址' }}<input v-model.trim="route.service" :disabled="busy" /></label>
          <small v-if="route.originRequest" class="span-2">已保留此路由的回源设置，可在高级配置中查看。</small>
          <button v-if="selectedIndex === null && i < config.ingress.length - 1" class="text-button danger" :disabled="busy" @click="config.ingress.splice(i, 1)">移除此路由</button>
        </div>
        <button v-if="selectedIndex === null" class="button small secondary" :disabled="busy" @click="config.ingress.splice(config.ingress.length - 1, 0, {hostname:'', service:'http://'})">添加路由</button>
      </div>
      <label v-else>完整 Tunnel 配置<textarea v-model="raw" rows="18" spellcheck="false" :disabled="busy" /></label>
      <div class="form-actions"><button v-if="selectedIndex !== null" class="text-button" :disabled="busy" @click="selectedIndex = null; targetRoute = undefined">查看全部路由</button><button v-else class="text-button" :disabled="busy" @click="toggleAdvanced">{{ advanced ? '返回路由表单' : '高级配置（JSON）' }}</button><button class="button secondary" :disabled="busy" @click="load">重新读取</button><button class="button primary" :disabled="busy" @click="save">保存路由</button></div>
    </template>
  </section>
</template>

<style scoped>
.tunnel-editor { scroll-margin-top: 5rem; min-width: 0; }
.tunnel-editor header { display: flex; align-items: start; justify-content: space-between; gap: 1rem; }
.tunnel-editor h3 { overflow-wrap: anywhere; }
.form-actions { flex-wrap: wrap; }
.tunnel-route { padding: 1rem 0; border-bottom: 1px solid var(--border, #24343c); margin-bottom: 1rem; }
textarea { width: 100%; font-family: monospace; }
</style>
