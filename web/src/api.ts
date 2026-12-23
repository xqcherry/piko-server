export interface Settings {
  serverId: string
  name: string
  port: number
  address: string
  scanMinutes: number
  cacheMb: number
}
export interface Library {
  id: string
  name: string
  path: string
  status: string
  bytes: number
  videos: number
  images: number
  includeImages: boolean
  updated: number
  detail: string
}
export type Network = {
  url: string
  notice: string
  fingerprint: string
  addresses: { ip: string; adapter: string }[]
}
export type Device = { id: string; name: string; created: number; lastSeen: number }
export type Invitation = {
  type: string
  address: string
  fingerprint: string
  code: string
  expires: number
}
export interface Snapshot {
  network: Network
  devices: Device[]
  settings: Settings
  version: string
  libraries: Library[]
  progress: { libraryId: string; done: number; total: number; probed: number; failed: number }
}
export interface Session {
  authenticated: boolean
  needsSetup: boolean
  version: string
}
export type Directory = { path: string; parent: string; directories: string[]; roots: string[] }
export class APIError extends Error {
  constructor(
    public status: number,
    message: string
  ) {
    super(message)
  }
}
export async function request<T = void>(path: string, method = 'GET', body?: unknown): Promise<T> {
  const res = await fetch('/admin/' + path, {
    method,
    headers: { 'X-Piko': '1', 'Content-Type': 'application/json' },
    body: body == null ? undefined : JSON.stringify(body),
    signal: AbortSignal.timeout(15000),
  })
  if (res.status === 204) return undefined as T
  const json = await res.json().catch(() => null)
  if (!res.ok) {
    if (res.status === 401 && path !== 'login') window.dispatchEvent(new Event('piko-logout'))
    throw new APIError(res.status, json?.error || '操作失败，请稍后重试')
  }
  return json
}
export function explain(err: unknown) {
  return err instanceof APIError ? err.message : '无法连接服务端，请检查程序是否正在运行'
}
export function size(bytes: number) {
  const units = ['B', 'KB', 'MB', 'GB', 'TB', 'PB']
  let i = 0
  while (bytes >= 1024 && i < units.length - 1) {
    bytes /= 1024
    i++
  }
  return bytes.toLocaleString('zh-CN', { maximumFractionDigits: 1 }) + ' ' + units[i]
}
export function leaf(path: string) {
  return path.split(/[\\/]/).pop() || path
}
