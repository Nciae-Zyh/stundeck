<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { api } from '../api'
import type { Service } from '../types'

const props = defineProps<{ service: Service }>()
defineEmits<{ close: [] }>()
interface KeyState { key: { createdAt: string; expiresAt: string | null } | null; active: boolean; token?: string }
const state = ref<KeyState>({ key: null, active: false })
const token = ref('')
const lifetime = ref<number | 'permanent'>(604800)
const busy = ref(false)
const error = ref('')
const result = ref('')
const copied = ref(false)
const path = computed(() => `/api/v1/services/${encodeURIComponent(props.service.id)}/mapping`)
const endpoint = computed(() => `${window.location.origin}${path.value}`)
const example = computed(() => `curl --fail-with-body \\\n  -H "Authorization: Bearer $STUNDECK_MAPPING_KEY" \\\n  '${endpoint.value}'`)

async function action(kind: 'load' | 'rotate' | 'revoke' | 'query') {
  busy.value = true
  error.value = ''
  copied.value = false
  try {
    if (kind === 'query') {
      const response = await api<{ mapping: unknown }>(path.value)
      result.value = JSON.stringify(response, null, 2)
    } else if (kind === 'revoke') {
      await api(`${path.value}-key`, { method: 'DELETE' })
      token.value = ''
      state.value = { key: null, active: false }
    } else {
      const response = await api<KeyState>(`${path.value}-key`, kind === 'rotate' ? {
        method: 'POST', body: JSON.stringify(lifetime.value === 'permanent' ? { neverExpires: true } : { expiresInSeconds: lifetime.value }),
      } : {})
      state.value = { key: response.key, active: response.active }
      token.value = response.token ?? ''
      if (kind === 'load' && response.key?.expiresAt === null) lifetime.value = 'permanent'
    }
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '操作失败'
  } finally { busy.value = false }
}

async function copyToken() {
  try { await navigator.clipboard.writeText(token.value); copied.value = true }
  catch { error.value = '无法自动复制，请选中 Key 手动复制。' }
}
onMounted(() => action('load'))
</script>

<template>
  <section class="mapping-api" aria-label="映射查询 API">
    <header><div><p class="eyebrow">MAPPING API</p><h3>{{ service.name }} · 映射查询</h3></div><button class="text-button" type="button" @click="$emit('close')">关闭</button></header>
    <p>从外部查询此服务当前映射的 IP 和端口。登录后可直接查询；脚本使用独立的只读 Key。</p>
    <label>请求地址<input :value="endpoint" readonly aria-label="映射查询地址" /></label>
    <p class="form-hint">外网调用请使用 StunDeck 控制台的 HTTPS 域名，并在安全设置中允许该域名。服务的 302 跳转域名不能代替控制台地址。</p>
    <p v-if="state.key">Key {{ state.active ? '有效' : '已失效' }} · {{ state.key.expiresAt === null ? '有效期：永久（不过期）' : `到期时间 ${new Date(state.key.expiresAt).toLocaleString()}` }}</p>
    <p v-else>尚未创建查询 Key。</p>
    <div class="key-actions">
      <label>有效期<select v-model="lifetime" :disabled="busy"><option :value="3600">1 小时</option><option :value="86400">1 天</option><option :value="604800">7 天</option><option :value="2592000">30 天</option><option value="permanent">永久有效</option></select></label>
      <button class="button small primary" type="button" :disabled="busy" @click="action('rotate')">{{ state.key ? '轮换 Key' : '创建 Key' }}</button>
      <button v-if="state.key" class="text-button danger" type="button" :disabled="busy" @click="action('revoke')">撤销 Key</button>
      <button class="button small secondary" type="button" :disabled="busy" @click="action('query')">使用当前登录查询</button>
    </div>
    <div v-if="token" class="new-key">
      <label>新 Key（仅显示这一次）<input :value="token" readonly autocomplete="off" spellcheck="false" aria-label="新查询 Key" /></label>
      <button class="text-button" type="button" @click="copyToken">{{ copied ? '已复制' : '复制 Key' }}</button>
    </div>
    <p class="form-hint">Key 只允许读取当前服务。永久 Key 不会自动过期，仍可随时撤销或轮换。轮换立即使旧 Key 失效；修改目标或发布域名后须重新创建。请将 Key 保存到调用方的密钥配置中，不要放入网址。</p>
    <pre><code>{{ example }}</code></pre>
    <p class="form-hint">将 STUNDECK_MAPPING_KEY 设置为查询 Key。返回 available=false 时没有当前映射，IP 和端口会省略；取得映射不代表公网端口已放行。</p>
    <p v-if="error" class="error-text" role="alert">{{ error }}</p>
    <pre v-if="result" aria-label="映射查询结果"><code>{{ result }}</code></pre>
  </section>
</template>

<style scoped>
.mapping-api { margin: 1rem 0; padding: 1.4rem; border: 1px solid var(--line, #1d3842); border-radius: 14px; min-width: 0; }
header, .key-actions, .new-key { display: flex; align-items: center; gap: 1rem; flex-wrap: wrap; }
header { justify-content: space-between; }
label { display: grid; gap: .5rem; min-width: 0; }
.new-key label { flex: 1; min-width: min(100%, 16rem); }
.key-actions { margin: 1rem 0; align-items: end; }
pre { overflow-x: auto; padding: 1rem; border-radius: 8px; background: #050f15; font-size: .85rem; }
input { width: 100%; min-width: 0; box-sizing: border-box; }
p { line-height: 1.6; }
</style>
