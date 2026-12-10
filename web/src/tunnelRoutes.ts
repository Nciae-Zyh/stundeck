import type { TunnelRoute } from './types'

const defaultPorts: Record<string, string> = { http: '80', https: '443', ssh: '22', rdp: '3389' }

export function tunnelOrigin(service: string) {
  const status = /^http_status:(\d{3})$/.exec(service)
  if (status) return { protocol: 'HTTP 响应', host: `返回 ${status[1]}`, port: '—', address: service, web: false }
  if (service === 'hello_world') return { protocol: '内置服务', host: 'Hello World', port: '—', address: service, web: false }
  try {
    const url = new URL(service)
    const protocol = url.protocol.slice(0, -1)
    if (url.hostname && !url.username && !url.password && !['unix', 'unix+tls', 'bastion'].includes(protocol)) {
      return {
        protocol: protocol.toUpperCase(),
        host: url.hostname.replace(/^\[|\]$/g, ''),
        port: url.port || defaultPorts[protocol] || '未指定',
        address: service,
        web: protocol === 'http' || protocol === 'https',
      }
    }
  } catch { /* Non-network origins remain visible without inventing an IP or port. */ }
  return { protocol: '特殊回源', host: service, port: '—', address: service, web: false }
}

export function tunnelRouteURL(route: TunnelRoute) {
  if (!route.hostname || !tunnelOrigin(route.service).web || /[^a-zA-Z0-9._-]/.test(route.hostname)) return ''
  return `https://${route.hostname}`
}

// Match the route after fetching current cloud configuration, never by a stale row index.
export function findTunnelRoute(routes: TunnelRoute[], target: TunnelRoute) {
  const matches = routes.flatMap((route, index) =>
    (route.hostname || '') === (target.hostname || '') && (route.path || '') === (target.path || '') && route.service === target.service ? [index] : [])
  return matches.length === 1 ? matches[0]! : -1
}
