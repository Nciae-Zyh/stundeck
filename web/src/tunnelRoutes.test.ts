import { describe, expect, it } from 'vitest'
import { findTunnelRoute, tunnelOrigin, tunnelRouteURL } from './tunnelRoutes'

describe('Tunnel route overview', () => {
  it('shows explicit and default web ports, including bracketed IPv6', () => {
    expect(tunnelOrigin('http://10.1.2.191:8081')).toMatchObject({ host: '10.1.2.191', port: '8081', protocol: 'HTTP' })
    expect(tunnelOrigin('https://nas.local')).toMatchObject({ host: 'nas.local', port: '443' })
    expect(tunnelOrigin('http://[2001:db8::1]:80')).toMatchObject({ host: '2001:db8::1', port: '80' })
    expect(tunnelOrigin('tcp://10.0.0.1:3306')).toMatchObject({ host: '10.0.0.1', port: '3306', web: false })
    expect(tunnelOrigin('tcp://10.0.0.1')).toMatchObject({ port: '未指定' })
  })
  it('does not invent network endpoints for fixed responses or sockets', () => {
    expect(tunnelOrigin('http_status:404')).toMatchObject({ host: '返回 404', port: '—', web: false })
    expect(tunnelOrigin('unix:/run/app.sock')).toMatchObject({ host: 'unix:/run/app.sock', port: '—' })
    expect(tunnelOrigin('hello_world')).toMatchObject({ host: 'Hello World', port: '—' })
  })
  it('only links browser-accessible exact hostnames, never regex paths or wildcards', () => {
    const route = { hostname: 'nas.example.com', service: 'http://localhost:8081', path: '^/api/.*$' }
    expect(tunnelRouteURL(route)).toBe('https://nas.example.com')
    expect(tunnelRouteURL({ ...route, hostname: '*.example.com' })).toBe('')
    expect(tunnelRouteURL({ ...route, hostname: 'example.com/@other.test' })).toBe('')
    expect(tunnelRouteURL({ ...route, service: 'ssh://localhost:22' })).toBe('')
  })
  it('finds the same path route after reordering and rejects changed or ambiguous routes', () => {
    const route = { hostname: 'api.example.com', service: 'http://10.0.0.1:80', path: '^/api/' }
    const other = { ...route, path: '^/admin/' }
    expect(findTunnelRoute([other, route, { service: 'http_status:404' }], route)).toBe(1)
    expect(findTunnelRoute([{ ...route, service: 'http://10.0.0.2:80' }], route)).toBe(-1)
    expect(findTunnelRoute([route, route], route)).toBe(-1)
    expect(findTunnelRoute([{ ...route, originRequest: { noTLSVerify: true } }], route)).toBe(0)
  })
})
