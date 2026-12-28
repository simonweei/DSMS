<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import BrandMark from './BrandMark.vue'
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
const pairingError = ref('')
const message = ref('正在连接标牌服务')
const warning = ref('')
const needsPairing = ref(!device.value)
const pairingBusy = ref(false)
const offlineReady = ref(false)
const ready = ref(false)
const active = ref(false)
const playbackFailure = ref('')
const screen = ref<HTMLElement>()
const canFullscreen = document.fullscreenEnabled
const fullscreen = ref(false)
const fullscreenError = ref('')
const controlsVisible = ref(true)
let controlsTimer: ReturnType<typeof setTimeout> | undefined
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

function revealControls() {
  if (!fullscreen.value) return
  controlsVisible.value = true
  clearTimeout(controlsTimer)
  controlsTimer = setTimeout(() => { controlsVisible.value = false }, 2500)
}
function syncFullscreen() {
  fullscreen.value = document.fullscreenElement === screen.value
  fullscreenError.value = ''
  if (fullscreen.value) screen.value?.focus({ preventScroll: true })
  revealControls()
}
async function toggleFullscreen() {
  try {
    if (fullscreen.value) await document.exitFullscreen()
    else await screen.value?.requestFullscreen()
  } catch {
    fullscreenError.value = '无法切换全屏，请检查浏览器权限'
  }
}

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
      failFrame('first_frame_timeout', '等待素材首帧超时')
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
    else failFrame('render_failed', '素材加载失败')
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
  if (isCurrent(event)) failFrame('render_failed', '素材加载或解码失败')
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
  pairingError.value = '设备凭据已失效，请重新配对'
  clearFrame(pairingError.value,'credential_revoked')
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
  pairingError.value = ''
  try {
    const response = await fetch('/api/v1/device/pair', {
      method:'POST',headers:{'Content-Type':'application/json'},
      body:JSON.stringify({code:pairingCode.value.trim(),platform:'browser'}),
    })
    if (!response.ok) { pairingError.value = '配对码无效或已过期，请重新获取';return }
    const result = await response.json()
    const paired = { id: result.device_id, token: result.token }
    saveBinding(paired)
    device.value = paired
    needsPairing.value = false
    pairingCode.value = ''
    message.value = '已配对，等待节目'
    await poll()
  } catch { pairingError.value = '无法连接标牌服务，请检查网络后重试' }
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
  document.addEventListener('fullscreenchange',syncFullscreen)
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
  document.removeEventListener('fullscreenchange',syncFullscreen)
  clearTimeout(controlsTimer)
  closed = true
  transfer?.abort()
  releaseSource()
  window.removeEventListener('pagehide',leaving)
  clearInterval(ticker);clearInterval(statusTicker);clearInterval(expiryTicker);clearTimeout(timer)
})
</script>

<template>
  <main ref="screen" class="player" tabindex="-1" @pointermove="revealControls" @pointerdown="revealControls"
    @keydown="revealControls">
    <div class="display" :class="{ 'quarter-turn': quarterTurn, playing: active, immersive: fullscreen && active,
      'hide-controls': fullscreen && active && !controlsVisible }" :style="{ '--rotation': rotation + 'deg' }">
      <header>
        <div class="brand">
          <BrandMark class="brand-mark" />
          <strong>公共数字标牌</strong>
          <span>浏览器播放器</span>
        </div>
        <div v-if="device || warning || fullscreenError" class="details">
          <span v-if="device">终端 #{{ device.id }}</span>
          <span v-if="program">版本 {{ program.revision }} · {{ index + 1 }}/{{ program.items.length }}</span>
          <span v-if="device" class="cache" :class="{ cached: offlineReady }">
            {{ offlineReady ? '离线缓存已就绪' : !persistentMedia ? '仅支持在线播放' : '等待缓存' }}
          </span>
          <span v-if="warning || fullscreenError" class="warning" role="status">{{ fullscreenError || warning }}</span>
        </div>
        <div class="actions">
          <a href="./" aria-label="返回管理" title="返回管理">
            <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M20 12H4m7-7-7 7 7 7"/></svg>
            <span>返回管理</span>
          </a>
          <button v-if="canFullscreen" type="button" class="screen-toggle" @click="toggleFullscreen">
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path v-if="fullscreen" d="M3 8h5V3m8 0v5h5m0 8h-5v5m-8 0v-5H3"/>
              <path v-else d="M3 8V3h5m8 0h5v5m0 8v5h-5m-8 0H3v-5"/>
            </svg>
            {{ fullscreen ? '退出全屏' : '全屏' }}
          </button>
        </div>
      </header>
      <div class="canvas">
        <img v-if="current && source && current.mime !== 'video/mp4'" :key="frame" :src="source" :data-frame="frame"
          alt="" @load="rendered" @error="failed">
        <video v-else-if="current && source" :key="frame" :src="source" :data-frame="frame"
          autoplay muted playsinline controls @playing="rendered" @ended="ended" @error="failed"></video>
        <form v-if="needsPairing" class="pairing" @submit.prevent="connect">
          <div class="symbol">
            <svg viewBox="0 0 32 32" aria-hidden="true">
              <rect x="2" y="5" width="28" height="19" rx="3"/>
              <path d="M16 24v4m-6 0h12M13 10l7 4.5-7 4.5Z"/>
            </svg>
          </div>
          <h1>配对浏览器终端</h1>
          <p>请管理员在「终端管理」生成配对码。</p>
          <div class="field-label">
            <label for="pairing-code">一次性配对码</label>
            <span id="pairing-limit">10 分钟内有效</span>
          </div>
          <input id="pairing-code" v-model="pairingCode" placeholder="输入 16 位配对码" autocomplete="off"
            autocapitalize="off" spellcheck="false" minlength="16" maxlength="16" required :disabled="pairingBusy"
            :aria-describedby="pairingError ? 'pairing-limit pairing-error' : 'pairing-limit'" @input="pairingError = ''">
          <p v-if="pairingError" id="pairing-error" role="alert">{{ pairingError }}</p>
          <button type="submit" :disabled="pairingBusy || pairingCode.trim().length !== 16">
            {{ pairingBusy ? '正在配对…' : '配对' }}
            <svg v-if="!pairingBusy" viewBox="0 0 24 24" aria-hidden="true"><path d="M4 12h16m-7-7 7 7-7 7"/></svg>
          </button>
        </form>
        <section v-else-if="!current" class="message" role="status">
          <div class="symbol" :class="{ failed: playbackFailure }">
            <svg viewBox="0 0 32 32" aria-hidden="true">
              <circle cx="16" cy="16" r="13"/>
              <path v-if="playbackFailure" d="M16 9v9m0 4v.5"/>
              <path v-else d="M16 8v8l5 3"/>
            </svg>
          </div>
          <h1>{{ message }}</h1>
          <button v-if="program && Date.now() < program.expires" @click="showItem(playbackFailure ? index : 0)">
            <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 10a8.5 8.5 0 1 1 1 8M4 4v6h6"/></svg>
            重新播放
          </button>
          <p v-else>新节目就绪后将自动播放</p>
        </section>
        <span v-else-if="!ready" class="loading" role="status">{{ message }}</span>
      </div>
    </div>
  </main>
</template>

<style scoped>
:global(body) { margin: 0; }
.player {
  position: relative; width: 100%; height: 100dvh; container-type: size; overflow: hidden;
  color: #f4f6ff; background: #10172c; color-scheme: dark;
  font: 14px/1.6 "Segoe UI", "Microsoft YaHei", system-ui, sans-serif;
}
.player:focus { outline: none; }
.player * { box-sizing: border-box; }
.display {
  position: absolute; inset: 50% auto auto 50%; width: 100cqw; height: 100cqh; container-type: size;
  transform: translate(-50%, -50%) rotate(var(--rotation)); display: flex; flex-direction: column;
  background: radial-gradient(ellipse at 50% 35%, #293267 0%, transparent 68%), #10172c;
}
.display.quarter-turn { width: 100cqh; height: 100cqw; }
.display:not(.playing)::before {
  content: ""; position: absolute; inset: 0; pointer-events: none;
  background-image: linear-gradient(#acb8ff0b 1px, transparent 1px), linear-gradient(90deg, #acb8ff0b 1px, transparent 1px);
  background-size: 48px 48px; mask-image: radial-gradient(#000, transparent 90%);
}
header, .brand, .actions, .details, button, a { display: flex; gap: 10px; align-items: center; }
header {
  position: relative; z-index: 1; justify-content: space-between; padding: 18px clamp(16px, 3cqw, 48px);
  font-size: 13px; flex-wrap: wrap;
}
.brand { white-space: nowrap; }
.brand-mark { width: 34px; height: 34px; }
.brand strong { font-size: 17px; }
.brand span { padding-left: 14px; margin-left: 4px; border-left: 1px solid #ffffff36; color: #c1c9e6; }
.details { justify-content: center; flex: 1; flex-wrap: wrap; gap: 4px 18px; color: #c1c9e6; }
.cache::before { content: ""; display: inline-block; width: 7px; height: 7px; border-radius: 50%; background: #8591bc; margin-right: 7px; }
.cached::before { background: #48dfb6; }
.warning { color: #ffd18a; }
button, a, input { font: inherit; }
button, a {
  justify-content: center; gap: 7px; cursor: pointer; color: inherit; text-decoration: none; white-space: nowrap;
  min-height: 38px; padding: 7px 13px; border: 1px solid transparent; border-radius: 9px; background: transparent;
}
button:focus-visible, a:focus-visible { outline: 3px solid #aebeff; outline-offset: 3px; }
button:disabled { cursor: default; opacity: .6; }
.screen-toggle { border-color: #ffffff35; background: #ffffff0f; }
.actions :is(button, a):hover { background: #ffffff1f; }
svg:not(.brand-mark) {
  width: 18px; height: 18px; fill: none; stroke: currentColor;
  stroke-width: 1.8; stroke-linecap: round; stroke-linejoin: round;
}
.canvas {
  position: relative; display: flex; flex: 1; min-height: 0; overflow: auto; padding: 18px 16px clamp(18px, 9cqh, 96px);
}
.pairing, .message { width: min(100%, 440px); margin: auto; text-align: center; }
.pairing {
  padding: clamp(24px, 6cqw, 40px); border-radius: 22px; background: #fff; color: #161d38; color-scheme: light;
  box-shadow: 0 24px 80px #04092066;
}
.symbol {
  display: grid; place-items: center; width: 62px; height: 62px; margin: 0 auto 18px;
  border-radius: 18px; color: #5155e8; background: #eeefff;
}
.symbol svg { width: 33px; height: 33px; stroke-width: 2; }
h1 { margin: 0; font-size: clamp(22px, 4cqw, 26px); line-height: 1.4; }
p { margin: 8px 0 0; color: #626b85; }
.field-label { display: flex; flex-wrap: wrap; justify-content: space-between; align-items: center; margin: 28px 0 8px; font-weight: 600; }
.field-label span { color: #677189; font-size: 13px; font-weight: 400; }
input {
  width: 100%; height: 50px; border-radius: 10px; border: 1px solid #ced4e4; color: #161d38;
  text-align: center; font: 600 clamp(16px, 4.5cqw, 20px) ui-monospace, Consolas, monospace; letter-spacing: .1em;
}
input::placeholder { font: 15px "Microsoft YaHei", system-ui, sans-serif; letter-spacing: 0; color: #768097; }
input:focus { outline: 3px solid #5155e820; border-color: #5155e8; }
[role=alert] { color: #c32543; text-align: left; }
.canvas button {
  min-height: 48px; margin: 22px auto 0; padding-inline: 24px; font-size: 16px;
  color: #fff; background: #5155e8; font-weight: 600;
}
.pairing button { width: 100%; }
.canvas button:not(:disabled):hover { background: #4145ce; }
.message .symbol { color: #b6c0ff; background: #ffffff16; }
.message .failed { color: #ffd18a; }
.message p { color: #c1c9e6; }
.playing .canvas { padding: 0; overflow: hidden; background: #000; }
.playing header { padding-block: 10px; background: #10172c; }
.playing .brand { display: none; }
.playing .details { justify-content: flex-start; }
.canvas img, .canvas video { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: contain; }
.loading { margin: auto; position: relative; animation: show-loading 150ms 500ms backwards; }
@keyframes show-loading { from { opacity: 0; } }
.immersive header { position: absolute; inset: 0 0 auto; background: #10172ceb; transition: opacity .2s; }
.hide-controls { cursor: none; }
.hide-controls header:not(:has(:focus-visible)) { opacity: 0; pointer-events: none; }
@container (max-width: 880px) {
  .details { order: 1; flex-basis: 100%; }
  .playing .details { order: 0; flex: 1; }
}
@container (max-width: 600px) {
  .brand span { display: none; }
  .actions { gap: 4px; }
  .actions a span { display: none; }
  .playing .details { gap: 2px 12px; font-size: 12px; }
  .playing .actions a, .screen-toggle { padding-inline: 8px; }
  header { padding-block: 12px; }
}
@container (max-height: 560px) {
  .canvas { padding-block: 12px; }
  header { padding-block: 8px; }
  .pairing { padding-block: 20px; }
  .pairing .symbol { display: none; }
  .field-label, .pairing button { margin-top: 12px; }
}
@container (max-height: 350px) {
  .pairing { padding-block: 14px; }
  .pairing h1 { font-size: 21px; }
  .pairing input, .pairing button { height: 42px; min-height: 42px; }
}
</style>
