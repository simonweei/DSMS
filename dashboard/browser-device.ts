import { sha256 } from '@noble/hashes/sha2.js'

export type Item = { sha256: string; mime: string; url: string; bytes: number; duration_seconds: number }
export type Program = { revision: number; starts?: number; expires: number; loop: boolean; items: Item[] }
export type Plan = { revision: number; programs: Program[] }
export type Stop = { stop_id: number; revision_floor: number }
export type Binding = { id: number; token: string; rotation?: number }
export type PlayEvent = { id: string; instance: string; revision: number; kind: string; occurred_at: number; reason: string }

export const persistentMedia = window.isSecureContext && 'caches' in window
const bindingKey = 'signage-browser-device-v1'
const cacheName = (id: number) => 'signage-device-media-' + id
const planKey = (id: number) => 'signage-device-plan-' + id
const queueKey = (id: number) => 'signage-device-events-' + id
const activeKey = (id: number) => 'signage-device-active-' + id

function load<T>(key: string, fallback: T): T {
  try { return JSON.parse(localStorage.getItem(key) || 'null') ?? fallback }
  catch { return fallback }
}
export function binding(): Binding | undefined {
  const result = load<Binding | null>(bindingKey, null)
  return result && Number.isSafeInteger(result.id) && result.id > 0 && /^[a-f0-9]{64}$/.test(result.token)
    ? result : undefined
}
export function saveBinding(value: Binding) { localStorage.setItem(bindingKey, JSON.stringify(value)) }
export async function forgetDevice(id: number) {
  for (const key of [bindingKey, planKey(id), queueKey(id), activeKey(id)]) localStorage.removeItem(key)
  if (persistentMedia) await caches.delete(cacheName(id))
}
export function readPlan(id: number): Plan | undefined {
  if (!persistentMedia) return undefined
  const value = load<Plan | Program | null>(planKey(id), null)
  if (!value || !Number.isSafeInteger(value.revision)) return undefined
  return 'programs' in value ? value : { revision: value.revision, programs: [value] }
}
export function currentProgram(plan: Plan | undefined, now = Date.now()) {
  return plan?.programs.find(program => (program.starts ?? -Infinity) <= now && now < program.expires)
}
function planItems(plan: Plan | undefined) {
  return plan?.programs.flatMap(program => program.items) ?? []
}
export function readStop(id: number): Stop | undefined {
  const stop = load<Stop | null>(planKey(id), null)
  return stop && Number.isSafeInteger(stop.stop_id) && stop.stop_id > 0 &&
    Number.isSafeInteger(stop.revision_floor) && stop.revision_floor >= 0 ? stop : undefined
}
export function savePlan(id: number, plan: Plan | Stop) {
  localStorage.setItem(planKey(id), JSON.stringify(plan))
}
export async function readMedia(id: number, item: Item): Promise<Blob | undefined> {
  if (!persistentMedia) return
  return (await (await caches.open(cacheName(id))).match(item.url))?.blob()
}
export class CredentialRejected extends Error {}
export async function preparePlan(device: Binding, plan: Plan, onProgress: () => void, signal: AbortSignal) {
  if (!persistentMedia) return
  const cache = await caches.open(cacheName(device.id))
  const oldPlan = readPlan(device.id)
  const verified = new Set(planItems(oldPlan).map(item => item.url))
  const future = plan.programs.filter(program => program.expires > Date.now())
  for (const item of new Map(future.flatMap(program => program.items).map(item => [item.url,item])).values()) {
    if (signal.aborted) throw signal.reason
    if (verified.has(item.url) && await cache.match(item.url)) continue
    const response = await fetch(item.url, {
      headers: { Authorization: 'Bearer ' + device.token }, cache: 'no-store', signal,
    })
    if (response.status === 401) throw new CredentialRejected()
    if (!response.ok || !response.body) throw new Error('素材下载失败')
    const reader = response.clone().body!.getReader()
    const verify = async () => {
      const hash = sha256.create()
      let size = 0
      try {
        while (true) {
          const {done,value} = await reader.read()
          if (done) break
          size += value.length
          if (size > item.bytes) throw new Error('素材长度错误')
          hash.update(value)
          onProgress()
        }
      } finally { void reader.cancel().catch(() => {}) }
      const digest = Array.from(hash.digest(), byte => byte.toString(16).padStart(2,'0')).join('')
      if (size !== item.bytes || digest !== item.sha256) throw new Error('素材校验失败')
    }
    const results = await Promise.allSettled([cache.put(item.url,response),verify()])
    if (results.some(result => result.status === 'rejected')) {
      await cache.delete(item.url)
      throw new Error('素材缓存失败或校验失败')
    }
  }
  if (signal.aborted) throw signal.reason
}
export async function pruneMedia(id: number, plan: Plan) {
  if (!persistentMedia) return
  const cache = await caches.open(cacheName(id))
  const keep = new Set(planItems(plan).map(item => new URL(item.url,location.origin).href))
  for (const item of await cache.keys()) if (!keep.has(item.url)) await cache.delete(item)
}

function uuid() {
  const b = crypto.getRandomValues(new Uint8Array(16))
  b[6] = (b[6] & 15) | 64
  b[8] = (b[8] & 63) | 128
  const hex = Array.from(b, v => v.toString(16).padStart(2,'0')).join('')
  return hex.replace(/^(.{8})(.{4})(.{4})(.{4})(.{12})$/, '$1-$2-$3-$4-$5')
}
function append(device: number, item: Omit<PlayEvent,'id'|'occurred_at'>) {
  const items = load<PlayEvent[]>(queueKey(device), [])
  if (items.length >= 4000) throw new Error('播出记录队列已满')
  items.push({ ...item, id: uuid(), occurred_at: Date.now() })
  localStorage.setItem(queueKey(device), JSON.stringify(items))
}
export function finishEvent(device: number, kind: 'completed'|'interrupted', reason: string) {
  const previous = load<{instance: string;revision: number} | null>(activeKey(device), null)
  if (!previous) return
  append(device, { ...previous,kind,reason })
  localStorage.removeItem(activeKey(device))
}
export function startEvent(device: number, revision: number) {
  finishEvent(device,'interrupted','player_restart')
  const active = { instance: uuid(),revision }
  append(device, { ...active,kind:'started',reason:'' })
  localStorage.setItem(activeKey(device),JSON.stringify(active))
}
export async function flushEvents(device: Binding) {
  const items = load<PlayEvent[]>(queueKey(device.id),[])
  if (!items.length) return
  const response = await fetch('/api/v1/device/events', {
    method:'POST',
    headers:{Authorization:'Bearer '+device.token,'Content-Type':'application/json'},
    body:JSON.stringify(items.slice(0,50)),signal:AbortSignal.timeout(5000),
  })
  if (response.status === 401) throw new CredentialRejected()
  if (!response.ok) throw new Error('播出记录同步失败')
  const result = await response.json()
  const sent = new Set(items.slice(0,50).map(item => item.id))
  const ids = new Set<string>([...result.accepted,...result.rejected].filter(id => sent.has(id)))
  const current = load<PlayEvent[]>(queueKey(device.id),[])
  localStorage.setItem(queueKey(device.id),JSON.stringify(current.filter(item => !ids.has(item.id))))
  if (result.rejected.length) throw new Error('服务端拒收部分播出记录')
}
