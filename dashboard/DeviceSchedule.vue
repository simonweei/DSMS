<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'

type Program = { id: number; version: number; name: string }
type Slot = { program_id: number; version: number; name?: string; starts_at: string; ends_at: string; revision?: number }
type State = { revision: number; slots: Slot[]; direct?: Slot; stopped: boolean; now: string; until: string }
type Row = { key: number; program: number; start: string; end: string }
type Interval = { label: string; start: number; end: number; key: number }
const props = defineProps<{
  deviceId: number
  programs: Program[]
  cachedRevision?: number
  fresh?: boolean
  request: (path: string, init?: RequestInit) => Promise<Response>
}>()
const emit = defineEmits<{ published: [] }>()
const state = ref<State>()
const rows = ref<Row[]>([])
const editing = ref(false)
const busy = ref(false)
const error = ref('')
const notice = ref('')
const now = ref(Date.now())
let offset = 0
let key = 0
let clock: ReturnType<typeof setInterval>
const hour = 3600_000
const until = computed(() => now.value + 24 * hour)
const timezone = Intl.DateTimeFormat().resolvedOptions().timeZone
const formatter = new Intl.DateTimeFormat('zh-CN', {
  month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23',
})
const format = (time: number) => formatter.format(time)

function localInput(time: number) {
  const date = new Date(time)
  return new Date(time - date.getTimezoneOffset() * 60_000).toISOString().slice(0, 19)
}
function parseLocal(value: string) {
  const time = new Date(value).getTime()
  return Number.isFinite(time) && localInput(time) === (value.length === 16 ? value + ':00' : value) ? time : NaN
}
const candidate = computed(() => rows.value.map(row => {
  const program = props.programs.find(program => program.id === row.program)
  const start = parseLocal(row.start)
  const end = parseLocal(row.end)
  return { key: row.key, program, start, end, label: program?.name ?? '未选择节目',
    valid: Boolean(program && start < end && start >= now.value - 24 * hour && end > now.value && end <= until.value) }
}))
const conflicts = computed(() => {
  const keys = new Set<number>()
  for (const [index, a] of candidate.value.entries()) {
    for (const b of candidate.value.slice(index + 1)) {
      if (Math.max(a.start, b.start) < Math.min(a.end, b.end)) {
        keys.add(a.key)
        keys.add(b.key)
      }
    }
  }
  return keys
})
const intervals = computed<Interval[]>(() => {
  if (editing.value) return candidate.value.filter(item => item.start < item.end)
  const data = state.value
  if (!data || data.stopped) return []
  return (data.direct ? [data.direct] : data.slots).map(slot => ({
    key: slot.revision ?? 0, label: slot.name ?? '节目',
    start: Date.parse(slot.starts_at), end: Date.parse(slot.ends_at),
  }))
})
const timeline = computed(() => {
  const from = now.value
  const to = until.value
  const boundaries = [from, to]
  for (const slot of intervals.value) {
    if (slot.start > from && slot.start < to) boundaries.push(slot.start)
    if (slot.end > from && slot.end < to) boundaries.push(slot.end)
  }
  const points = [...new Set(boundaries)].sort((a,b) => a - b)
  return points.slice(0, -1).map((start, index) => {
    const end = points[index + 1]
    const matches = intervals.value.filter(slot => slot.start <= start && slot.end >= end)
    return { start, end, conflict: matches.length > 1, empty: !matches.length,
      label: matches.map(slot => slot.label).join('、') || '保底画面' }
  })
})
const canSave = computed(() => !busy.value && !state.value?.stopped && candidate.value.length > 0 &&
  candidate.value.every(item => item.valid) && !conflicts.value.size)
const path = () => '/api/v1/schedules/' + props.deviceId

function apply(data: State) {
  state.value = data
  offset = Date.parse(data.now) - Date.now()
  now.value = Date.now() + offset
}
async function load() {
  busy.value = true
  error.value = ''
  try {
    const response = await props.request(path())
    if (!response.ok) throw new Error(await response.text())
    apply(await response.json())
  } catch (e) { error.value = e instanceof Error ? e.message : '无法读取排期' }
  finally { busy.value = false }
}
function edit() {
  error.value = ''
  notice.value = ''
  editing.value = true
  rows.value = (state.value?.slots ?? []).filter(slot => Date.parse(slot.ends_at) > now.value).map(slot => ({
    key: ++key, program: slot.program_id, start: localInput(Date.parse(slot.starts_at)), end: localInput(Date.parse(slot.ends_at)),
  }))
  if (!rows.value.length) add()
}
function add() {
  const start = Math.max(Math.floor(now.value / 1000) * 1000, ...rows.value.map(row => parseLocal(row.end)).filter(Number.isFinite))
  const end = Math.min(start + hour, Math.floor(until.value / 1000) * 1000)
  rows.value.push({ key: ++key, program: 0, start: localInput(start), end: localInput(end) })
}
async function publish() {
  if (!state.value || !canSave.value ||
      !window.confirm('发布本屏排期？终端会切换到这份时间线，空档显示保底画面。')) return
  busy.value = true
  error.value = ''
  try {
    const slots = candidate.value.map(({ program, start, end }) => ({
      program_id: program!.id, version: program!.version,
      starts_at: new Date(start).toISOString(), ends_at: new Date(end).toISOString(),
    }))
    const response = await props.request(path(), { method: 'PUT', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ revision: state.value.revision, slots }) })
    if (!response.ok) throw new Error(await response.text())
    apply(await response.json())
    editing.value = false
    notice.value = '排期已发布'
    emit('published')
  } catch (e) { error.value = e instanceof Error ? e.message : '排期发布失败' }
  finally { busy.value = false }
}
onMounted(() => {
  void load()
  clock = setInterval(() => { now.value = Date.now() + offset }, 1000)
})
onUnmounted(() => clearInterval(clock))
</script>

<template>
  <section class="panel schedule" aria-labelledby="device-schedule-heading">
    <div class="schedule-heading">
      <div>
        <h2 id="device-schedule-heading">逐屏排期</h2>
        <p class="muted">{{ format(now) }} 至 {{ format(until) }} · {{ timezone }}</p>
      </div>
      <div class="actions">
        <button v-if="!editing" type="button" :disabled="busy" @click="load">刷新</button>
        <button v-if="state && !editing" type="button" :disabled="busy || state.stopped" @click="edit">编辑排期</button>
      </div>
    </div>
    <p v-if="error" role="alert">{{ error }}</p>
    <p v-if="notice" role="status">{{ notice }}</p>
    <template v-if="state">
      <p v-if="state.stopped" class="muted">终端已停播，时间线显示保底画面。</p>
      <p v-else-if="state.slots.length && !editing" class="muted">
        排期 V{{ state.revision }} · {{ fresh && cachedRevision === state.revision ? '终端已缓存全部有效时段' : '等待终端确认完整缓存' }}
      </p>
      <form v-if="editing" class="schedule-form" @submit.prevent="publish">
        <p class="muted">跨午夜时请选择次日的结束日期。发布采用节目当前保存版本，空档显示保底画面。</p>
        <fieldset v-for="(row, index) in rows" :key="row.key" :disabled="busy">
          <legend>时段 {{ index + 1 }}</legend>
          <label>节目
            <select v-model="row.program" required>
              <option :value="0" disabled>选择节目</option>
              <option v-for="program in programs" :key="program.id" :value="program.id">{{ program.name }} · V{{ program.version }}</option>
            </select>
          </label>
          <label>开始 <input v-model="row.start" type="datetime-local" step="1" required /></label>
          <label>结束 <input v-model="row.end" type="datetime-local" step="1" required /></label>
          <button type="button" :aria-label="'移除时段 ' + (index + 1)" @click="rows.splice(index, 1)">移除</button>
          <p v-if="conflicts.has(row.key)" class="schedule-conflict" role="alert">与本屏另一时段重叠</p>
          <p v-else-if="row.program && !candidate[index]?.valid" class="schedule-conflict">结束须晚于开始，并在未来 24 小时内。</p>
        </fieldset>
        <div class="actions">
          <button type="button" :disabled="busy || rows.length >= 12" @click="add">添加时段</button>
          <button type="button" :disabled="busy" @click="editing = false">取消</button>
          <button class="primary" type="submit" :disabled="!canSave">发布排期</button>
        </div>
      </form>
      <div class="data-table">
        <table :aria-label="editing ? '待发布的 24 小时排期预览' : '已发布的 24 小时排期预览'">
          <thead><tr><th scope="col">开始</th><th scope="col">结束</th><th scope="col">{{ editing ? '待发布预览' : '已发布预览' }}</th></tr></thead>
          <tbody>
            <tr v-for="slot in timeline" :key="slot.start" :class="{ 'schedule-conflict': slot.conflict, muted: slot.empty }">
              <td>{{ format(slot.start) }}</td><td>{{ format(slot.end) }}</td>
              <td>{{ slot.conflict ? '排期冲突 · ' : '' }}{{ slot.label }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </template>
  </section>
</template>

<style scoped>
.schedule { margin-top: 16px; padding: 18px; display: grid; gap: 12px; }
.schedule-heading, .actions { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.schedule-heading { justify-content: space-between; }
.schedule h2, .schedule p { margin: 0; }
.schedule-form { display: grid; gap: 12px; }
fieldset { display: flex; align-items: end; flex-wrap: wrap; gap: 10px; border: 1px solid var(--color-border); border-radius: 8px; }
label { display: grid; gap: 4px; max-width: 100%; }
.schedule-conflict { color: var(--color-danger); }
td { white-space: normal; }
</style>
