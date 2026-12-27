<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { binding, saveBinding, forgetDevice, readPlan, readMedia, preparePlan, pruneMedia,
  startEvent, finishEvent, flushEvents, persistentMedia, CredentialRejected,
  type Binding, type Item, type Program } from './browser-device'

const device = ref<Binding | undefined>(binding())
const program = ref<Program>()
const current = ref<Item>()
const source = ref('')
const index = ref(0)
const frame = ref(0)
const pairingCode = ref('')
const message = ref('正在连接标牌服务')
const warning = ref('')
const needsPairing = ref(!device.value)
const pairingBusy = ref(false)
const offlineReady = ref(false)
const ready = ref(false)
const active = ref(false)
const playbackFailure = ref('')
const screen = ref<HTMLElement>()
const rotation = computed(() => device.value?.rotation ?? 0)
const quarterTurn = computed(() => rotation.value === 90 || rotation.value === 270)
let timer: ReturnType<typeof setTimeout> | undefined
let firstFrameTimer: ReturnType<typeof setTimeout> | undefined
let ticker: ReturnType<typeof setInterval> | undefined
let expiryTicker: ReturnType<typeof setInterval> | undefined
let statusTicker: ReturnType<typeof setInterval> | undefined
let polling = false
let reporting = false
let reportPending = false
let closed = false
let firstFrame = 0
let transfer: AbortController | undefined
let frameRequest: AbortController | undefined

function finish(kind: 'completed' | 'interrupted', reason: string) {
  if (!device.value) return
  try { finishEvent(device.value.id,kind,reason) }
  catch { warning.value = '无法保存本地播出记录' }
}
function releaseSource() {
  clearTimeout(firstFrameTimer)
  if (source.value.startsWith('blob:')) URL.revokeObjectURL(source.value)
  source.value = ''
  frameRequest?.abort()
}
function clearFrame(state: string, reason = 'player_reset') {
  if (active.value) finish('interrupted',reason)
  clearTimeout(timer)
  releaseSource()
  current.value = undefined
  active.value = false
  ready.value = false
  firstFrame = 0
  playbackFailure.value = ''
  message.value = state
}
function failFrame(reason: string, message: string) {
  clearFrame(message, reason)
  playbackFailure.value = reason
}
async function showItem(position: number) {
  const plan = program.value
  if (!plan || Date.now() >= plan.expires) { clearFrame('节目已到期','expired'); return }
  clearTimeout(timer)
  releaseSource()
  ready.value = false
  playbackFailure.value = ''
  firstFrame = 0
  active.value = true
  index.value = position
  const sequence = ++frame.value
  const item = plan.items[position]
  current.value = item
  message.value = '正在加载素材'
  const paired = device.value
  if (!paired) return
  const request = new AbortController()
  frameRequest = request
  firstFrameTimer = setTimeout(() => {
    if (sequence === frame.value && active.value && !ready.value) {
      failFrame('first_frame_timeout', '等待素材首帧超时，可以重新播放。')
    }
  }, 60_000)
  try {
    let blob = await readMedia(paired.id,item)
    if (!blob) {
      const response = await fetch(item.url, {
        headers:{Authorization:'Bearer '+paired.token},signal:request.signal,
      })
      if (response.status === 401) throw new CredentialRejected()
      if (!response.ok) throw new Error('素材无法下载')
      blob = await response.blob()
    }
    if (closed || request.signal.aborted || sequence !== frame.value || !active.value) return
    source.value = URL.createObjectURL(blob)
  } catch (e) {
    if (closed || request.signal.aborted || sequence !== frame.value) return
    if (e instanceof CredentialRejected) await revoked()
    else failFrame('render_failed', '素材加载失败，可以重新播放。')
  }
}
function advance(reason: string) {
  const plan = program.value
  if (!plan || !active.value) return
  if (Date.now() >= plan.expires) { clearFrame('节目已到期','expired'); return }
  finish('completed',reason)
  if (index.value + 1 < plan.items.length) void showItem(index.value + 1)
  else if (plan.loop) void showItem(0)
  else clearFrame('节目已播完')
}
function isCurrent(event: Event) {
  return (event.target as HTMLElement | null)?.dataset.frame === String(frame.value) && active.value
}
function rendered(event: Event) {
  if (!isCurrent(event) || ready.value) return
  if (!program.value || Date.now() >= program.value.expires) { clearFrame('节目已到期','expired'); return }
  clearTimeout(firstFrameTimer)
  ready.value = true
  firstFrame = Date.now()
  const paired = device.value
  if (paired) {
    try { startEvent(paired.id, program.value.revision) }
    catch { warning.value = '无法保存本地播出记录' }
  }
  const item = current.value
  if (item && item.mime !== 'video/mp4' && item.duration_seconds > 0) {
    timer = setTimeout(() => advance('image_duration'), item.duration_seconds * 1000)
  }
}
function ended(event: Event) { if (isCurrent(event)) advance('media_end') }
function failed(event: Event) {
  if (isCurrent(event)) failFrame('render_failed', '素材加载或解码失败，可以重新播放。')
}

function parse(raw: any): Program {
  const expires = Date.parse(raw.valid_until)
  const input = raw.items
  if (raw.schema_version !== 2 || !Number.isSafeInteger(raw.revision) || raw.revision < 1 ||
      !Number.isFinite(expires) || typeof raw.loop !== 'boolean' ||
      !Array.isArray(input) || input.length < 1 || input.length > 50) throw new Error('节目清单无效')
  const items = input.map((item: Item) => {
    const seconds = item.duration_seconds
    const video = item.mime === 'video/mp4'
    if (!/^[a-f0-9]{64}$/.test(item.sha256) || item.url !== '/api/v1/device/assets/' + item.sha256 ||
        !['video/mp4','image/jpeg','image/png'].includes(item.mime) ||
        !Number.isSafeInteger(item.bytes) || item.bytes < 1 || item.bytes > (video ? 1073741824 : 33554432) ||
        !Number.isInteger(seconds) || (video ? seconds !== 0 : seconds < 1 || seconds > 3600)) {
      throw new Error('节目素材信息无效')
    }
    return { ...item, duration_seconds: seconds }
  })
  return { revision: raw.revision, expires, loop: raw.loop, items }
}


async function revoked() {
  const old = device.value
  transfer?.abort()
  clearFrame('设备凭据已失效，请重新配对','credential_revoked')
  program.value = undefined
  device.value = undefined
  offlineReady.value = false
  needsPairing.value = true
  if (old) await forgetDevice(old.id)
}

async function sendStatus() {
  const paired = device.value
  if (!paired || closed) return
  if (reporting) { reportPending = true; return }
  reporting = true
  try {
    const currentProgram = program.value
    const response = await fetch('/api/v1/device/status', {
      method:'POST', headers:{Authorization:'Bearer '+paired.token,'Content-Type':'application/json'},
      signal:AbortSignal.timeout(5000),
      body:JSON.stringify({
        revision: active.value || playbackFailure.value ? currentProgram?.revision || 0 : 0,
        state: playbackFailure.value ? 'failed' : active.value ? ready.value ? 'displaying' : 'rendering' : 'idle',
        details:{
          app_version:'Web', os_version:'', model:'浏览器播放器',
          width:Math.round(window.screen.width * window.devicePixelRatio),
          height:Math.round(window.screen.height * window.devicePixelRatio),
          verified_revision:offlineReady.value ? currentProgram?.revision || 0 : 0,
          cache_expires_at:offlineReady.value ? currentProgram?.expires || 0 : 0, first_frame_at:firstFrame,
          playing_digest:ready.value ? current.value?.sha256 : undefined,
          failure:playbackFailure.value,
        },
      }),
    })
    if (response.status === 401 && device.value?.id === paired.id) { await revoked(); return }
    if (response.ok) await flushEvents(paired)
  } catch (e) {
    if (e instanceof CredentialRejected && device.value?.id === paired.id) await revoked()
  } finally {
    reporting = false
    if (reportPending) { reportPending = false; void sendStatus() }
  }
}
watch([active, ready, frame, playbackFailure], () => void sendStatus())

async function poll() {
  const paired = device.value
  if (polling || closed || !paired) return
  polling = true
  const request = new AbortController()
  transfer = request
  try {
    const headers: Record<string,string> = { Authorization: 'Bearer ' + paired.token }
    if (program.value) headers['If-None-Match'] = '"' + program.value.revision + '"'
    const getManifest = () => fetch('/api/v1/device/manifest', {
      headers, signal:AbortSignal.any([request.signal,AbortSignal.timeout(8000)]),
    })
    const response = await getManifest()
    if (closed || request.signal.aborted || device.value?.token !== paired.token) return
    if (response.status === 401) { await revoked(); return }
    const angle = Number(response.headers.get('X-Display-Rotation') ?? '0')
    if ((response.ok || response.status === 304) &&
        [0, 90, 180, 270].includes(angle) && angle !== rotation.value) {
      const updated = { ...paired, rotation: angle }
      device.value = updated
      try { saveBinding(updated) } catch { warning.value = '无法保存离线显示设置' }
    }
    if (response.status === 204) {
      if (!active.value) message.value = '等待发布节目'
      return
    }
    if (response.status === 304) return
    if (!response.ok) throw new Error('无法读取节目')
    const next = parse(await response.json())
    if (closed || (program.value && next.revision <= program.value.revision)) return
    if (Date.now() >= next.expires) {
      if (!active.value) clearFrame('节目已到期')
      return
    }
    if (paired && persistentMedia) {
      warning.value = '正在下载并校验节目'
      await preparePlan(paired,next,() => {},request.signal)
    }
    if (!closed && !request.signal.aborted) {
      clearFrame('正在切换节目','version_changed')
      program.value = next
      offlineReady.value = Boolean(paired && persistentMedia)
      warning.value = ''
      await showItem(0)
      if (paired && persistentMedia) void pruneMedia(paired.id,next).catch(() => {})
    }
  } catch (e) {
    if (closed || request.signal.aborted) return
    if (e instanceof CredentialRejected && paired) await revoked()
    else if (!active.value) message.value = '连接或缓存异常，等待恢复'
    else warning.value = '当前节目继续播放，新节目尚未就绪'
  } finally { polling = false }
}

async function connect() {
  pairingBusy.value = true
  try {
    const response = await fetch('/api/v1/device/pair', {
      method:'POST',headers:{'Content-Type':'application/json'},
      body:JSON.stringify({code:pairingCode.value.trim(),platform:'browser'}),
    })
    if (!response.ok) { message.value = '配对码无效或已过期';return }
    const result = await response.json()
    const paired = { id: result.device_id, token: result.token }
    saveBinding(paired)
    device.value = paired
    needsPairing.value = false
    pairingCode.value = ''
    message.value = '已配对，等待节目'
    await poll()
  } catch { message.value = '无法连接标牌服务' }
  finally { pairingBusy.value = false }
}

function leaving() { if (active.value) finish('interrupted','player_closed') }

onMounted(async () => {
  if (persistentMedia && 'serviceWorker' in navigator) {
    void navigator.serviceWorker.register('./player-sw.js').catch(() => { warning.value = '无法缓存播放器页面' })
  }
  const paired = device.value
  if (paired) {
    leaving()
    try { finishEvent(paired.id,'interrupted','player_restart') } catch { warning.value = '无法恢复本地播出记录' }
    const cached = readPlan(paired.id)
    if (cached) {
      program.value = cached
      offlineReady.value = true
      void showItem(0)
    }
  }
  if (needsPairing.value) message.value = '使用一次性配对码连接'
  window.addEventListener('pagehide',leaving)
  void poll()
  ticker = setInterval(poll,5000)
  statusTicker = setInterval(sendStatus,5000)
  expiryTicker = setInterval(() => {
    if ((active.value || playbackFailure.value) && program.value && Date.now() >= program.value.expires) clearFrame('节目已到期','expired')
  },500)
})
onUnmounted(() => {
  leaving()
  closed = true
  transfer?.abort()
  releaseSource()
  window.removeEventListener('pagehide',leaving)
  clearInterval(ticker);clearInterval(statusTicker);clearInterval(expiryTicker);clearTimeout(timer)
})
</script>

<template>
  <main ref="screen" class="player">
    <div class="display" :class="{ 'quarter-turn': quarterTurn }" :style="{ '--rotation': rotation + 'deg' }">
    <div class="canvas">
      <img v-if="current && source && current.mime !== 'video/mp4'" :key="frame" :src="source" :data-frame="frame"
        alt="" @load="rendered" @error="failed">
      <video v-else-if="current && source" :key="frame" :src="source" :data-frame="frame"
        autoplay muted playsinline controls @playing="rendered" @ended="ended" @error="failed"></video>
      <section v-if="!current || !ready" class="message">
        <h1>{{ message }}</h1>
        <form v-if="needsPairing" @submit.prevent="connect">
          <label>一次性配对码 <input v-model="pairingCode" autocomplete="off" minlength="16" maxlength="16" required></label>
          <button type="submit" :disabled="pairingBusy">配对</button>
        </form>
        <button v-else-if="program && !current && Date.now() < program.expires" @click="showItem(playbackFailure ? index : 0)">重新播放</button>
      </section>
    </div>
    <footer>
      <span v-if="program">版本 {{ program.revision }} · {{ index + 1 }}/{{ program.items.length }}</span>
      <span v-else>浏览器播放器</span>
      <span v-if="device">设备 #{{ device.id }} · {{ offlineReady ? '离线缓存已就绪' : !persistentMedia ? '当前地址仅支持在线播放' : '等待缓存' }}</span>
      <span v-if="warning" role="status">{{ warning }}</span>
      <div><button @click="screen?.requestFullscreen?.()">全屏</button> <a href="./">返回管理</a></div>
    </footer>
    </div>
  </main>
</template>

<style scoped>
.player { width: 100%; height: 100dvh; position: relative; container-type: size; overflow: hidden; background: #0e1922; color: #e8f1f5; font-family: system-ui,sans-serif; }
.display { position: absolute; inset: 50% auto auto 50%; width: 100cqw; height: 100cqh; transform: translate(-50%, -50%) rotate(var(--rotation)); display: grid; grid-template-rows: minmax(0,1fr) auto; }
.display.quarter-turn { width: 100cqh; height: 100cqw; }
.canvas { position: relative; display: grid; place-items: center; }
.canvas img, .canvas video { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: contain; }
.message { position: absolute; top: 45%; text-align: center; padding: 1rem; background: #1c3445ee; border-radius: 10px; }
.message h1 { font-size: 1.1rem; margin: 0 0 .6rem; }
footer { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; padding: .8rem 1rem; gap: .5rem 1rem; background: #20384a; }
button, input { padding: .45rem; margin: .15rem; } a { color: #c5eceb; }
:global(body) { margin: 0; }
</style>
