<script setup lang="ts">
import { ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import { api } from '../api'
import type { CloudflareConnection } from '../types'
defineProps<{ connections: CloudflareConnection[] }>()
const emit = defineEmits<{ changed: [] }>()
const connectionId = ref('')
const tunnels = ref<{ id: string; name: string; status: string; config_src: string }[]>([])
const transport = ref('auto')
const busy = ref(false)
const error = ref('')
const message = ref('')
watch(connectionId, () => { tunnels.value = []; error.value = ''; message.value = '' })
async function load() {
  busy.value = true; error.value = ''
  const id = connectionId.value
  try {
    const result = await api<{ tunnels: typeof tunnels.value }>(`/api/v1/cloudflare/connections/${id}/tunnels`)
    if (connectionId.value === id) tunnels.value = result.tunnels
  } catch (cause) { error.value = cause instanceof Error ? cause.message : '无法读取 Tunnel' }
  finally { busy.value = false }
}
async function importTunnel(id: string) {
  busy.value = true; error.value = ''; message.value = ''
  try {
    await api(`/api/v1/cloudflare/connections/${connectionId.value}/tunnels/${id}/import`, { method: 'POST', body: JSON.stringify({ transport: transport.value }) })
    message.value = '完整路由配置已导入。前往映射服务启动连接，并验证访问后再关闭原连接。'
    emit('changed')
  } catch (cause) { error.value = cause instanceof Error ? cause.message : '接管失败' }
  finally { busy.value = false }
}
</script>

<template>
  <section class="panel">
    <header class="section-heading"><div><p class="eyebrow">EXISTING TUNNELS</p><h2>接管现有 Tunnel</h2></div></header>
    <p class="form-hint">从连接所属账户读取隧道，保留原有域名、多条路由和回源设置。由 StunDeck 运行连接、自动重试并管理路由。</p>
    <div class="form-grid">
      <label>Cloudflare 连接<select v-model="connectionId" :disabled="busy"><option value="" disabled>选择具备 Tunnel 权限的连接</option><option v-for="c in connections" :key="c.id" :value="c.id">{{ c.name }}</option></select></label>
      <label>连接协议<select v-model="transport" :disabled="busy"><option value="auto">自动</option><option value="http2">HTTP/2</option><option value="quic">QUIC</option></select></label>
      <div class="span-2"><button class="button secondary" :disabled="busy || !connectionId" @click="load">{{ busy ? '处理中…' : '读取现有隧道' }}</button></div>
    </div>
    <p v-if="error" class="error-text">{{ error }}</p>
    <p v-if="message" class="form-hint">{{ message }} <RouterLink to="/services">打开映射服务 →</RouterLink></p>
    <div v-for="t in tunnels" :key="t.id" class="connection-row">
      <div><strong>{{ t.name }}</strong><small>{{ t.status }} · {{ t.id }}</small></div>
      <button class="button small secondary" :disabled="busy || t.config_src !== 'cloudflare'" @click="importTunnel(t.id)">{{ t.config_src === 'cloudflare' ? '接管并导入路由' : '仅支持远程管理隧道' }}</button>
    </div>
  </section>
</template>
