<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api } from '../api'
import type { Service } from '../types'
const props = defineProps<{ service: Service }>()
const emit = defineEmits<{ changed: []; close: [] }>()
type Route = { hostname?: string; path?: string; service: string; originRequest?: Record<string, unknown> }
type Config = { ingress: Route[]; [key: string]: unknown }
const config = ref<Config | null>(null)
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
    config.value = result.configuration.config; version.value = result.configuration.version
    raw.value = JSON.stringify(config.value, null, 2); advanced.value = false
  } catch (cause) { error.value = cause instanceof Error ? cause.message : '读取失败' }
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
    raw.value = JSON.stringify(config.value, null, 2)
    message.value = '路由已保存并回读确认，运行中的连接会自动接收配置。'; emit('changed')
  } catch (cause) { error.value = cause instanceof Error ? cause.message : '保存失败' }
  finally { busy.value = false }
}
onMounted(load)
</script>

<template>
  <section class="permission-card">
    <header><div><p class="eyebrow">TUNNEL ROUTES</p><h3>{{ service.name }}</h3></div><button class="text-button" @click="emit('close')">收起</button></header>
    <p class="form-hint">保留现有 DNS 与 Access。可编辑多条域名和路径路由；高级配置包含原有 TLS、Host 请求头及其他回源设置。</p>
    <p v-if="error" class="error-text">{{ error }}</p><p v-if="message" class="form-hint">{{ message }}</p>
    <template v-if="config">
      <div v-if="!advanced" class="tunnel-routes">
        <div v-for="(route, i) in config.ingress" :key="i" class="form-grid tunnel-route">
          <template v-if="i < config.ingress.length - 1">
            <label>域名<input v-model.trim="route.hostname" :disabled="busy" /></label>
            <label>路径匹配（可选）<input v-model="route.path" :disabled="busy" /></label>
          </template>
          <label class="span-2">{{ i === config.ingress.length - 1 ? '兜底响应' : '回源地址' }}<input v-model.trim="route.service" :disabled="busy" /></label>
          <small v-if="route.originRequest" class="span-2">已保留此路由的回源设置，可在高级配置中查看。</small>
          <button v-if="i < config.ingress.length - 1" class="text-button danger" :disabled="busy" @click="config.ingress.splice(i, 1)">移除此路由</button>
        </div>
        <button class="button small secondary" :disabled="busy" @click="config.ingress.splice(config.ingress.length - 1, 0, {hostname:'', service:'http://'})">添加路由</button>
      </div>
      <label v-else>完整 Tunnel 配置<textarea v-model="raw" rows="18" spellcheck="false" :disabled="busy" /></label>
      <div class="form-actions"><button class="text-button" :disabled="busy" @click="toggleAdvanced">{{ advanced ? '返回路由表单' : '高级配置（JSON）' }}</button><button class="button secondary" :disabled="busy" @click="load">重新读取</button><button class="button primary" :disabled="busy" @click="save">保存路由</button></div>
    </template>
  </section>
</template>

<style scoped>
.tunnel-route { padding: 1rem 0; border-bottom: 1px solid var(--border, #24343c); margin-bottom: 1rem; }
textarea { width: 100%; font-family: monospace; }
</style>
