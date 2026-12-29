<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import EmptyState from './EmptyState.vue'

const props = defineProps<{ request: (path: string, init?: RequestInit) => Promise<Response> }>()
const actions = {
  publish: '发布节目',
  stop: '停播',
  resume: '恢复播放',
  asset_upload: '上传素材',
  asset_remove: '移除素材',
  target_assign: '分配终端',
  target_unassign: '移除终端分配',
  device_revoke: '吊销终端凭据',
}
type Operation = {
  id: number
  occurred_at: number
  actor: string
  action: keyof typeof actions
  details: {
    program?: {id: number; name: string; version: number}
    targets?: {id: number; name: string; revision?: number}[]
    assets?: {digest: string; name: string; mime: string; duration_seconds: number}[]
    valid_from?: string
    valid_until?: string
    stop_id?: number
  }
}
const entries = ref<Operation[]>([])
const query = ref('')
const action = ref('')
const next = ref('')
const busy = ref(false)
const error = ref('')
const applied = {query: '', action: ''}
let request: AbortController | undefined
const date = new Intl.DateTimeFormat('zh-CN', {dateStyle:'short', timeStyle:'medium', hourCycle:'h23'})

async function load(before = '') {
  if (busy.value) return
  if (!before) {
    applied.query = query.value.trim()
    applied.action = action.value
    entries.value = []
    next.value = ''
  }
  const search = new URLSearchParams({q: applied.query, action: applied.action})
  if (before) search.set('before',before)
  const controller = new AbortController()
  request = controller
  busy.value = true
  error.value = ''
  try {
    const response = await props.request('/api/v1/operations?' + search, {signal: controller.signal})
    if (!response.ok) throw new Error((await response.text()).trim())
    const result = await response.json() as {entries: Operation[]; next: string}
    if (controller.signal.aborted) return
    entries.value = before ? [...entries.value,...result.entries] : result.entries
    next.value = result.next
  } catch (reason) {
    if (!controller.signal.aborted) error.value = reason instanceof Error && reason.message ? reason.message : '无法读取操作日志'
  } finally { busy.value = false }
}

onMounted(() => void load())
onUnmounted(() => request?.abort())
</script>

<template>
  <section class="panel" aria-labelledby="operations-title">
    <div class="section-heading"><h2 id="operations-title">操作记录</h2></div>
    <form class="operation-filters" @submit.prevent="load()">
      <label>关键词<input v-model="query" placeholder="账号、文件名、节目或终端" maxlength="80" :disabled="busy"></label>
      <label>操作类型<select v-model="action" :disabled="busy">
        <option value="">全部操作</option>
        <option v-for="(label, value) in actions" :key="value" :value="value">{{ label }}</option>
      </select></label>
      <button type="submit" :disabled="busy">查询</button>
    </form>
    <p v-if="error" role="alert">{{ error }}</p>
    <div class="data-table list-table" :aria-busy="busy">
      <table aria-label="操作日志">
        <thead><tr><th scope="col">时间</th><th scope="col">账号</th><th scope="col">操作</th><th scope="col">对象与明细</th></tr></thead>
        <tbody>
          <tr v-for="entry in entries" :key="entry.id">
            <th scope="row">{{ date.format(entry.occurred_at) }}</th>
            <td data-label="账号">{{ entry.actor }}</td>
            <td data-label="操作">{{ actions[entry.action] || entry.action }}</td>
            <td data-label="对象与明细">
              <details class="operation-details">
                <summary>{{ entry.details.program?.name || entry.details.assets?.[0]?.name || entry.details.targets?.[0]?.name || '查看明细' }}</summary>
                <p v-if="entry.details.program">节目 #{{ entry.details.program.id }} · 草稿版本 {{ entry.details.program.version }}</p>
                <p v-if="entry.details.valid_from">排期开始 {{ date.format(new Date(entry.details.valid_from)) }}</p>
                <p v-if="entry.details.valid_until">有效至 {{ date.format(new Date(entry.details.valid_until)) }}</p>
                <p v-if="entry.details.stop_id">停播指令 #{{ entry.details.stop_id }}</p>
                <ul v-if="entry.details.targets?.length" aria-label="目标终端">
                  <li v-for="target in entry.details.targets" :key="target.id">
                    {{ target.name }} · 终端 #{{ target.id }}<span v-if="target.revision"> · 下发版本 {{ target.revision }}</span>
                  </li>
                </ul>
                <ol v-if="entry.details.assets?.length" aria-label="素材明细">
                  <li v-for="(asset,index) in entry.details.assets" :key="index">
                    {{ asset.name || '未命名素材' }}<span v-if="asset.duration_seconds"> · {{ asset.duration_seconds }} 秒</span>
                    <small class="muted operation-digest">{{ asset.digest }}</small>
                  </li>
                </ol>
              </details>
            </td>
          </tr>
          <tr v-if="!entries.length"><td colspan="4" class="empty-state">
            <EmptyState icon="list" :title="busy ? '正在读取操作日志…' : error ? '操作日志暂不可用' : '暂无符合条件的操作记录'" />
          </td></tr>
        </tbody>
      </table>
    </div>
    <button v-if="next" class="operation-more" type="button" :disabled="busy" @click="load(next)">加载更多</button>
  </section>
</template>

<style scoped>
.operation-filters { display: flex; flex-wrap: wrap; align-items: end; gap: 12px; margin-bottom: 16px; }
.operation-filters label { flex: 1 1 180px; }
.operation-filters input, .operation-filters select { margin-bottom: 0; }
.operation-details summary { cursor: pointer; overflow-wrap: anywhere; }
.operation-details :is(ul, ol) { margin: 8px 0; padding-inline-start: 22px; }
.operation-details p { margin: 8px 0; }
.operation-digest { display: block; overflow-wrap: anywhere; }
.operation-more { margin-top: 16px; }
</style>
