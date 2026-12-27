<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import ListToolbar from './ListToolbar.vue'
import SelectionCheckbox from './SelectionCheckbox.vue'
import { useList } from './list-state'

const account = ref('')
type Role = 'admin' | 'editor' | 'publisher'
type User = { id: number; username: string; role: Role; enabled: boolean }
const role = ref<Role>()
const accountId = ref(0)
const roleNames = { admin:'管理员', editor:'素材编辑', publisher:'节目发布' }
const roleDescriptions = {
  admin: '管理用户、终端和全部节目操作。',
  editor: '上传素材、编辑节目和保存草稿。',
  publisher: '发布已保存的节目并查看终端。',
}
const canManage = computed(() => role.value === 'admin')
const canEdit = computed(() => role.value === 'admin' || role.value === 'editor')
const canPublish = computed(() => role.value === 'admin' || role.value === 'publisher')
const users = ref<User[]>([])
const newUsername = ref('')
const newPassword = ref('')
const newRole = ref<Role>('editor')
const resetUser = ref<User>()
const replacementPassword = ref('')
const userError = ref('')
const userNotice = ref('')
const userDialog = ref<HTMLDialogElement>()
const userDialogOpen = ref(false)

async function openUserDialog(target?: User) {
  error.value = ''
  resetUser.value = target
  replacementPassword.value = ''
  newUsername.value = ''
  newPassword.value = ''
  newRole.value = 'editor'
  await nextTick()
  if (userDialog.value && !userDialog.value.open) {
    userDialog.value.showModal()
    userDialogOpen.value = true
  }
}
function clearUserDialog() {
  userDialogOpen.value = false
  resetUser.value = undefined
  replacementPassword.value = ''
  newPassword.value = ''
  error.value = ''
}
function cancelUserDialog(event: Event) {
  if (busy.value) event.preventDefault()
}

function applySession(user: User) {
  role.value = user.role
  accountId.value = user.id
  account.value = user.username
}
async function loadUsers() {
  if (!canManage.value || !account.value) return
  try {
    const response = await adminFetch('/api/v1/users')
    if (!response.ok) throw new Error('无法读取用户列表')
    const values = await response.json()
    if (canManage.value && account.value) users.value = values
    userError.value = ''
  } catch (e) { userError.value = e instanceof Error ? e.message : '无法读取用户列表' }
}
async function createUser() {
  userNotice.value = ''
  await run(async () => {
    await request<User>('users',JSON.stringify({
      username:newUsername.value.trim(),password:newPassword.value,role:newRole.value,
    }),'application/json')
    newUsername.value = ''
    userNotice.value = '用户已新增'
    userDialog.value?.close()
    await loadUsers()
  })
  newPassword.value = ''
}
async function savePassword() {
  const target = resetUser.value
  if (!target) return
  userNotice.value = ''
  await run(async () => {
    const response = await adminFetch('/api/v1/users/' + target.id + '/password', {
      method:'POST',headers:{'Content-Type':'application/json'},
      body:JSON.stringify({password:replacementPassword.value}),
    })
    if (!response.ok) throw new Error((await response.text()).trim() || '密码重置失败')
    userDialog.value?.close()
    if (target.id === accountId.value) {
      account.value = ''
      authError.value = '密码已更新，请重新登录。'
    } else userNotice.value = '密码已重置，旧会话已失效'
  })
  replacementPassword.value = ''
}
async function disableUser(user: User) {
  if (!window.confirm('停用账号 ' + user.username + '？该账号的会话会失效。')) return
  userNotice.value = ''
  await run(async () => {
    const response = await adminFetch('/api/v1/users/' + user.id + '/disable',{method:'POST'})
    if (!response.ok) throw new Error((await response.text()).trim() || '无法停用用户')
    if (user.id === accountId.value) {
      account.value = ''
      authError.value = '当前账号已停用。'
    } else {
      userNotice.value = '用户已停用'
      if (resetUser.value?.id === user.id) resetUser.value = undefined
      await loadUsers()
    }
  })
}
const username = ref('admin')
const password = ref('')
const checkingSession = ref(true)
const authBusy = ref(false)
const authError = ref('')
const navigation = [
  {key:'devices',label:'终端管理',icon:'▣'}, {key:'assets',label:'素材管理',icon:'▧'},
  {key:'compose',label:'发布管理',icon:'▷'}, {key:'users',label:'用户与权限',icon:'◎'},
] as const
type Tab = typeof navigation[number]['key']
const activeTab = ref<Tab>('compose')
const visibleNavigation = computed(() => navigation.filter(tab =>
  tab.key === 'users' ? canManage.value : tab.key === 'devices' ? canPublish.value : true))
const pageTitle = computed(() => navigation.find(tab => tab.key === activeTab.value)?.label)
const selectedDevice = computed(() => devices.value.find(item => item.id === monitorDevice.value))
const showDevice = ref(false)
const showPairing = ref(false)
function navigate(tab: Tab) {
  if (tab === 'compose' && activeTab.value === 'compose' && (draft.value || creatingDraft.value)) {
    backToPrograms()
    return
  }
  activeTab.value = tab
  if (tab === 'devices' || tab === 'compose') void loadDevices()
  if (tab === 'compose') {
    void loadDrafts()
    if (!library.value.length && !libraryBusy.value) void loadLibrary()
  }
  if (tab === 'users') void loadUsers()
}
function viewDevice(id: number) {
  monitorDevice.value = id
  showDevice.value = true
  void refreshTerminal()
}
function closeDevice() {
  showDevice.value = false
  monitorDevice.value = undefined
}
type Device = {
  id: number; name: string; platform: string; state: string; target_revision: number
  last_seen: number; program_id: number; program_name: string
  rotation: number; effective_width: number; effective_height: number
}
const devices = ref<Device[]>([])
const displayAngles = [0, 90, 180, 270]
const displayRotation = ref(0)
const deviceName = ref('')
const pairing = ref<{id: number; code: string; expires_at: string}>()
const monitorDevice = ref<number>()
watch([() => selectedDevice.value?.id, () => selectedDevice.value?.rotation], ([, rotation]) => {
  displayRotation.value = rotation ?? 0
})
const fleetError = ref('')
const pairedDevices = computed(() => devices.value.filter(item => item.state === 'paired'))
const deviceFilters = [
  { value: '', label: '全部状态' }, { value: '在线', label: '在线' }, { value: '离线', label: '离线' },
  { value: '等待配对', label: '等待配对' }, { value: '配对码过期', label: '配对码过期' }, { value: '已吊销', label: '已吊销' },
]
const deviceList = useList(() => devices.value, item => item.id,
  (item, query, filter) => (!filter || deviceStatus(item) === filter) &&
    searchIncludes(query, item.name, item.platform, platformName(item), String(item.id), item.program_name),
  item => canManage.value && (item.state === 'paired' || item.state === 'pending'))
function platformName(device: Device) {
  return device.platform === 'browser' ? '浏览器' : device.platform === 'android' ? 'Android' : '—'
}
function online(device: Device) {
  return device.state === 'paired' && device.last_seen > now.value - 20000
}
function deviceStatus(device: Device) {
  return device.state === 'paired' ? online(device) ? '在线' : '离线' : deviceLabels[device.state]
}
function deviceDisplay(device: Device) {
  const { effective_width: width, effective_height: height } = device
  if (!width || !height) return '尺寸待上报'
  const direction = width > height ? '横屏' : width < height ? '竖屏' : '方屏'
  return direction + ' · ' + width + ' × ' + height
}
async function saveDisplay(device: Device) {
  await run(async () => {
    const response = await adminFetch('/api/v1/devices/' + device.id + '/display', {
      method: 'PUT', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ rotation: displayRotation.value }),
    })
    if (!response.ok) throw new Error('画面旋转保存失败')
    await loadDevices()
  })
}
const deviceLabels: Record<string,string> = { pending: '等待配对', paired: '已配对', expired: '配对码过期', revoked: '已吊销' }
async function loadDevices() {
  if (!account.value || !canPublish.value) return
  const who = account.value
  const requestID = ++fleetRequest
  try {
    const response = await adminFetch('/api/v1/devices')
    if (!response.ok) throw new Error('无法读取设备列表')
    const entries = await response.json()
    if (account.value === who && requestID === fleetRequest) {
      devices.value = entries
      fleetError.value = ''
    }
  } catch (e) {
    if (account.value === who && requestID === fleetRequest) fleetError.value = e instanceof Error ? e.message : '无法读取设备列表'
  }
}
let fleetRequest = 0
async function createPairing() {
  const name = deviceName.value.trim()
  if (!name) return
  await run(async () => {
    pairing.value = await request('devices/pairing', JSON.stringify({ name }), 'application/json')
    deviceName.value = ''
    showPairing.value = false
    await loadDevices()
    if (pairing.value) viewDevice(pairing.value.id)
  })
}
async function revokeDevice(device: Device) {
  if (!window.confirm('吊销 ' + device.name + ' 的设备凭据？')) return
  await run(async () => {
    const response = await adminFetch('/api/v1/devices/' + device.id + '/revoke', { method: 'POST' })
    if (!response.ok) throw new Error('吊销失败')
    if (pairing.value?.id === device.id) pairing.value = undefined
    await loadDevices()
    await refreshTerminal()
  })
}

async function signIn() {
  authBusy.value = true
  authError.value = ''
  try {
    const response = await fetch('/api/v1/auth/login', {
      method: 'POST', headers: {'Content-Type':'application/json'},
      body: JSON.stringify({ username: username.value.trim(), password: password.value }),
    })
    if (!response.ok) throw new Error(response.status === 429 ? '尝试次数过多，请稍后再试。' :
      response.status === 401 ? '用户名或密码错误。' : '暂时无法登录，请检查服务。')
    applySession(await response.json())
  } catch (e) { authError.value = e instanceof Error ? e.message : '登录失败。' }
  finally { authBusy.value = false; password.value = '' }
}

async function signOut() {
  try {
    const response = await fetch('/api/v1/auth/logout', { method: 'POST' })
    if (!response.ok) throw new Error()
    account.value = ''
  } catch { error.value = '未能退出，请检查服务连接后重试。' }
}

async function adminFetch(path: string, init?: RequestInit) {
  const response = await fetch(path, init)
  if (response.status === 401) {
    account.value = ''
    authError.value = '会话已结束，请重新登录。'
  }
  return response
}
const file = ref<File>()
type ProgramEntry = { id: number; digest: string; name: string; mime: string; duration: number }
const program = ref<ProgramEntry[]>([])
type Draft = { id: number; name: string; version: number; loop: boolean; updated_at: number }
type DraftEntry = { digest: string; name: string; mime: string; duration_seconds: number }
const drafts = ref<Draft[]>([])
const draft = ref<Draft>()
const assignedDevices = computed(() => devices.value.filter(item => item.program_id === draft.value?.id))
const publishDevices = computed(() => assignedDevices.value.filter(item => item.state === 'paired'))
const targetOptions = computed(() => pairedDevices.value.filter(item => item.program_id !== draft.value?.id))
const pickedDevices = ref<number[]>([])
const availablePickedTargets = computed(() => targetOptions.value.filter(item => !item.program_id && pickedDevices.value.includes(item.id)))
const showTargetPicker = ref(false)
const creatingDraft = ref(false)
const newProgramName = ref('')
const draftName = ref('')
const savedSnapshot = ref('')
const saveMessage = ref('')
const draftListError = ref('')
const draftPayload = () => ({
  name: draftName.value.trim(),
  loop: loop.value,
  items: program.value.map(item => ({digest:item.digest,duration_seconds:item.duration})),
})
const draftDirty = computed(() => draft.value
  ? JSON.stringify(draftPayload()) !== savedSnapshot.value
  : Boolean(draftName.value.trim() || newProgramName.value.trim() || program.value.length))

async function loadDrafts() {
  if (!account.value) return
  const who = account.value
  try {
    const response = await adminFetch('/api/v1/programs')
    if (!response.ok) throw new Error('无法读取已保存节目')
    const data = await response.json()
    if (who !== account.value) return
    drafts.value = data
    draftListError.value = ''
  } catch (e) {
    if (who === account.value) draftListError.value = e instanceof Error ? e.message : '无法读取已保存节目'
  }
}
function canDiscard() { return !draftDirty.value || window.confirm('放弃当前未保存的节目修改？') }
function resetDraft() {
  draft.value = undefined
  creatingDraft.value = false
  newProgramName.value = ''
  pickedAssets.value = []
  pickedDevices.value = []
  showAssetPicker.value = false
  showTargetPicker.value = false
  draftName.value = ''
  program.value = []
  loop.value = true
  savedSnapshot.value = ''
  saveMessage.value = ''
  publishedCount.value = undefined
  hours.value = 1
}
function newDraft() {
  if (!canDiscard()) return
  resetDraft()
  creatingDraft.value = true
  error.value = ''
}
function startProgram() {
  const name = newProgramName.value.trim()
  if (!name) return
  draftName.value = name
  newProgramName.value = ''
}
function backToPrograms() {
  if (!canDiscard()) return
  resetDraft()
  error.value = ''
}
async function openDraft(id: number) {
  if (!canDiscard()) return
  await run(async () => {
    const response = await adminFetch('/api/v1/programs/' + id)
    if (!response.ok) throw new Error('无法打开节目草稿')
    const data = await response.json() as Draft & {items: DraftEntry[]}
    resetDraft()
    draft.value = data
    draftName.value = data.name
    loop.value = data.loop
    program.value = data.items.map(item => ({ id:++entryId,digest:item.digest,
      name:assetName(item),mime:item.mime,duration:item.duration_seconds }))
    savedSnapshot.value = JSON.stringify(draftPayload())
  })
}

function saveDraft() {
  if (!draftName.value.trim() || !durationsValid.value) return
  return run(async () => {
    const payload = draftPayload()
    const old = draft.value
    draft.value = await request<Draft>(old ? 'programs/' + old.id : 'programs',
      JSON.stringify({...payload,version:old?.version || 0}), 'application/json', {}, old ? 'PUT' : 'POST')
    savedSnapshot.value = JSON.stringify(payload)
    saveMessage.value = '草稿已保存'
    publishedCount.value = undefined
    await loadDrafts()
  })
}
const loop = ref(true)
let entryId = 0
const durationsValid = computed(() => program.value.every(item => item.mime === 'video/mp4' ||
  (Number.isInteger(item.duration) && item.duration >= 1 && item.duration <= 3600)))
const uploaded = ref('')
const showUpload = ref(false)
const uploadDialog = ref<HTMLDialogElement>()
function openUpload() {
  error.value = ''
  file.value = undefined
  uploadDialog.value?.showModal()
  showUpload.value = Boolean(uploadDialog.value?.open)
}
function closeUpload() {
  uploadDialog.value?.querySelector('form')?.reset()
  showUpload.value = false
  file.value = undefined
  error.value = ''
}
type LibraryAsset = { digest: string; name: string; mime: string; bytes: number; uploaded_at: number }
const library = ref<LibraryAsset[]>([])
const libraryNext = ref('')
const libraryError = ref('')
const libraryBusy = ref(false)
const assetResults = ref<LibraryAsset[]>([])
const assetResultsNext = ref('')
const assetResultsBusy = ref(false)
const assetResultsError = ref('')
const assetFilters = [
  { value: '', label: '全部类型' }, { value: 'image', label: '图片' }, { value: 'video', label: '视频' },
]
const assetList = useList(
  (): LibraryAsset[] => assetSearchActive.value ? assetResults.value : library.value,
  item => item.digest, () => true, () => canEdit.value,
)
const assetSearchActive = computed(() => Boolean(assetList.query.trim() || assetList.filter))
const assetCatalogBusy = computed(() => assetSearchActive.value ? assetResultsBusy.value : libraryBusy.value)
const assetCatalogNext = computed(() => assetSearchActive.value ? assetResultsNext.value : libraryNext.value)
let assetSearchRequest = 0
watch(() => [assetList.query, assetList.filter], (_, __, onCleanup) => {
  assetSearchRequest++
  assetResults.value = []
  assetResultsNext.value = ''
  assetResultsError.value = ''
  assetResultsBusy.value = assetSearchActive.value
  if (assetSearchActive.value) {
    const timer = setTimeout(() => void loadAssetCatalog(), 250)
    onCleanup(() => clearTimeout(timer))
  }
}, { flush: 'sync' })
async function loadAssetCatalog(append = false) {
  if (!assetSearchActive.value) return loadLibrary(append)
  const serial = ++assetSearchRequest
  const params = new URLSearchParams({q: assetList.query.trim(), type: assetList.filter})
  if (append && assetResultsNext.value) params.set('before', assetResultsNext.value)
  assetResultsBusy.value = true
  assetResultsError.value = ''
  try {
    const response = await adminFetch('/api/v1/assets?' + params)
    if (!response.ok) throw new Error('无法搜索素材库')
    const page = await response.json() as { assets: LibraryAsset[]; next: string }
    if (serial !== assetSearchRequest) return
    assetResults.value = append ? [...assetResults.value, ...page.assets] : page.assets
    assetResultsNext.value = page.next
  } catch (e) {
    if (serial === assetSearchRequest) assetResultsError.value = e instanceof Error ? e.message : '无法搜索素材库'
  } finally {
    if (serial === assetSearchRequest) assetResultsBusy.value = false
  }
}
const pickedAssets = ref<string[]>([])
const showAssetPicker = ref(false)
function addPickedAssets() {
  const picked = pickedAssets.value.map(digest => library.value.find(item => item.digest === digest))
  if (picked.length + program.value.length > 50) return
  for (const item of picked) if (item) selectAsset(item)
  pickedAssets.value = []
  showAssetPicker.value = false
}
let libraryRequest = 0
function assetName(item: Pick<LibraryAsset,'name'|'mime'|'digest'>) {
  return item.name || (item.mime === 'video/mp4' ? '历史视频 ' : '历史图片 ') + item.digest.slice(0, 12)
}
async function loadLibrary(append = false) {
  const credential = account.value
  if (!credential) return
  const id = ++libraryRequest
  const before = append ? '?before=' + encodeURIComponent(libraryNext.value) : ''
  libraryBusy.value = true
  libraryError.value = ''
  try {
    const response = await adminFetch('/api/v1/assets' + before)
    if (!response.ok) throw new Error('无法读取素材库（' + response.status + '）')
    const page = await response.json() as { assets: LibraryAsset[]; next: string }
    if (id !== libraryRequest) return
    library.value = append ? [...library.value, ...page.assets] : page.assets
    libraryNext.value = page.next
  } catch (e) {
    if (id === libraryRequest) libraryError.value = e instanceof Error ? e.message : '无法读取素材库'
  } finally {
    if (id === libraryRequest) libraryBusy.value = false
  }
}
function moveEntry(index: number, offset: number) {
  const destination = index + offset
  if (destination < 0 || destination >= program.value.length) return
  const entry = program.value.splice(index, 1)[0]
  program.value.splice(destination, 0, entry)
  publishedCount.value = undefined
}
function removeEntry(index: number) {
  program.value.splice(index, 1)
  publishedCount.value = undefined
}
function selectAsset(item: LibraryAsset) {
  if (program.value.length >= 50) return
  if (!draft.value) creatingDraft.value = true
  program.value.push({ id: ++entryId, digest: item.digest, name: assetName(item),
    mime: item.mime, duration: item.mime === 'video/mp4' ? 0 : 10 })
  publishedCount.value = undefined
  error.value = ''
}

function searchIncludes(query: string, ...fields: string[]) {
  return fields.some(value => value.toLowerCase().includes(query))
}
const userFilters = [
  { value: '', label: '全部账号' }, { value: 'enabled', label: '已启用' }, { value: 'disabled', label: '已停用' },
  ...Object.entries(roleNames).map(([value, label]) => ({value, label})),
]
const userList = useList(() => users.value, item => item.id,
  (item, query, filter) => searchIncludes(query, item.username, roleNames[item.role]) &&
    (!filter || (filter === 'enabled' ? item.enabled : filter === 'disabled' ? !item.enabled : item.role === filter)),
  item => canManage.value && item.enabled && item.id !== accountId.value)
const programFilters = computed(() => [
  { value: '', label: '全部节目' }, { value: 'loop', label: '循环播放' }, { value: 'once', label: '单次播放' },
  ...(canPublish.value ? [{ value: 'assigned', label: '有发布终端' }, { value: 'unassigned', label: '无发布终端' }] : []),
])
const devicesByProgram = computed(() => {
  const groups = new Map<number, number[]>()
  for (const device of pairedDevices.value) {
    if (!device.program_id) continue
    const ids = groups.get(device.program_id) || []
    ids.push(device.id)
    groups.set(device.program_id, ids)
  }
  return groups
})
function programTargets(id: number) { return devicesByProgram.value.get(id) || [] }
const programList = useList(() => drafts.value, item => item.id,
  (item, query, filter) => searchIncludes(query, item.name) &&
    (!filter || (filter === 'loop' ? item.loop : filter === 'once' ? !item.loop : (programTargets(item.id).length > 0) === (filter === 'assigned'))),
  item => canPublish.value && programTargets(item.id).length > 0)
const batchHours = ref(1)
const batchFeedback = reactive<Record<Tab, { done: number; failures: string[] } | undefined>>({
  devices: undefined, assets: undefined, compose: undefined, users: undefined,
})

function removeAssets(items: LibraryAsset[]) {
  if (!items.length) return
  const label = items.length === 1 ? '「' + assetName(items[0]) + '」' : items.length + ' 项素材'
  if (!window.confirm('从素材库移除' + label + '？已有节目中的素材仍可播放。')) return
  uploaded.value = ''
  return batchAction('assets', items, assetName, async item => {
    const response = await adminFetch('/api/v1/assets/' + item.digest, {method: 'DELETE'})
    if (!response.ok) throw new Error((await response.text()).trim() || '无法移除素材')
    assetList.toggle(item.digest, false)
    pickedAssets.value = pickedAssets.value.filter(digest => digest !== item.digest)
  }, refreshAssetLists)
}
async function refreshAssetLists() {
  await loadLibrary()
  if (assetSearchActive.value) await loadAssetCatalog()
}

async function batchAction<T>(tab: Tab, items: T[], name: (item: T) => string,
  action: (item: T) => Promise<void>, refresh: () => Promise<void>) {
  const who = account.value
  batchFeedback[tab] = undefined
  await run(async () => {
    let done = 0
    const failures: string[] = []
    for (const item of items) {
      try {
        await action(item)
        done++
      } catch (e) { failures.push(name(item) + '：' + (e instanceof Error ? e.message : '操作失败')) }
      if (account.value !== who) return
    }
    batchFeedback[tab] = {done, failures}
    await refresh()
  })
}
async function postBatchItem(path: string) {
  const response = await adminFetch('/api/v1/' + path, {method:'POST'})
  if (!response.ok) throw new Error((await response.text()).trim() || '操作失败')
}
function batchRevoke() {
  const items = deviceList.selected
  if (!items.length || !window.confirm('吊销已选 ' + items.length + ' 台终端？终端将无法继续连接服务。')) return
  return batchAction('devices', items, item => item.name, async item => {
    await postBatchItem('devices/' + item.id + '/revoke')
    if (pairing.value?.id === item.id) pairing.value = undefined
    deviceList.toggle(item.id, false)
  }, loadDevices)
}
function batchDisable() {
  const items = userList.selected
  if (!items.length || !window.confirm('停用已选 ' + items.length + ' 个账号？旧会话将失效。')) return
  userNotice.value = ''
  return batchAction('users', items, item => item.username, async item => {
    await postBatchItem('users/' + item.id + '/disable')
    userList.toggle(item.id, false)
  }, loadUsers)
}
function batchPublish() {
  const items = programList.selected.map(item => ({...item, targets: programTargets(item.id)}))
  if (!items.length || !Number.isFinite(batchHours.value) || batchHours.value < 1 || batchHours.value > 168) return
  const count = items.reduce((sum, item) => sum + item.targets.length, 0)
  if (!window.confirm('发布已选 ' + items.length + ' 个节目的已保存草稿到 ' + count + ' 台终端？')) return
  const until = new Date(Date.now() + batchHours.value * 3600000 - 5000).toISOString()
  return batchAction('compose', items, item => item.name, async item => {
    await request('programs/' + item.id + '/publish',
      JSON.stringify({version:item.version,valid_until:until,device_ids:item.targets}), 'application/json')
    programList.toggle(item.id, false)
  }, async () => { await loadDevices(); await loadDrafts() })
}
const hours = ref(1)
const publishedCount = ref<number>()
const busy = ref(false)
const error = ref('')
const expires = ref('')
type Details = {
  app_version: string; os_version: string; model: string; width: number; height: number;
  free_bytes: number; uptime_seconds: number; download_revision: number; download_bytes: number;
  total_bytes: number; verified_revision: number; cache_expires_at: number; first_frame_at: number;
  failure: string;
}
type PlaybackEvent = {id: string; instance: string; revision: number; kind: string; occurred_at: number; reason: string}
type Playing = {name: string; mime: string; url: string; started_at: number}
const terminal = ref<{target_revision: number; revision?: number; state: string; fresh: boolean; received_at?: string; details?: Details; playing?: Playing; last_playing?: Playing}>()
const playing = computed(() => selectedDevice.value?.state === 'revoked' ? undefined : terminal.value?.playing ?? terminal.value?.last_playing)
const playbackIssue = computed(() => {
  const status = terminal.value
  if (!status?.fresh || status.state !== 'failed') return ''
  return reasons[status.details?.failure ?? ''] || '终端播放失败'
})
const previewRotation = computed(() => selectedDevice.value?.rotation ?? 0)
const previewQuarterTurn = computed(() => previewRotation.value === 90 || previewRotation.value === 270)
const previewAspect = computed(() => {
  const width = selectedDevice.value?.effective_width
  const height = selectedDevice.value?.effective_height
  return width && height ? width / height : previewQuarterTurn.value ? 9 / 16 : 16 / 9
})
const previewKey = computed(() => playing.value?.url)
const previewError = ref(false)
const previewReady = ref(false)
watch(previewKey, () => {
  previewError.value = false
  previewReady.value = false
}, { flush: 'sync' })
const history = ref<PlaybackEvent[]>([])
const historyError = ref(false)
const now = ref(Date.now())
const eventLabels: Record<string,string> = { started: '开始', completed: '完成', interrupted: '中断' }
const reasons: Record<string,string> = {
  image_duration: '图片时长结束', media_end: '正常结束', player_closed: '播放器关闭', version_changed: '切换节目',
  new_playback: '开始新一轮播放', expired: '节目到期', render_failed: '渲染失败', first_frame_timeout: '终端等待素材首帧超时',
  player_restart: '应用重启', player_reset: '播放器重置',
  download_failed: '素材下载或校验失败', sync_failed: '查询节目失败',
  history_rejected: '服务端拒收部分播出记录', history_storage_failed: '本地记录写入失败',
}
const mib = (bytes: number) => (bytes / 1048576).toFixed(1) + ' MiB'
const localTime = (time: number) => new Date(time).toLocaleString()
const terminalError = ref(false)
const states: Record<string,string> = {
  unreported: '暂无终端回报', idle: '保底画面', rendering: '正在准备画面',
  displaying: '已显示节目', failed: '播放失败',
}
const previewMessage = computed(() => {
  if (selectedDevice.value?.state === 'revoked') return '设备凭据已吊销，无法接收新的播放回报。'
  if (previewError.value) return playing.value?.mime === 'video/mp4' ? '视频缩略图暂不可用。' : '素材预览加载失败。'
  if (playing.value) return '正在加载素材预览…'
  if (terminalError.value) return '暂时无法读取终端状态。'
  const status = terminal.value
  if (!status) return '正在读取终端状态…'
  if (!status.fresh) return status.received_at ? '终端回报已过期，等待新的播放回报。' : '等待终端回报。'
  if (playbackIssue.value) return playbackIssue.value
  return status.state === 'displaying' ? '终端尚未上报当前素材。' : states[status.state]
})
let refreshTimer: ReturnType<typeof setInterval> | undefined
let previewTimer: ReturnType<typeof setInterval> | undefined
let reading = false
watch(account, () => {
  userDialog.value?.close()
  userDialogOpen.value = false
  users.value = []
  resetUser.value = undefined
  replacementPassword.value = ''
  newPassword.value = ''
  userNotice.value = ''
  userError.value = ''
  if (!account.value) {
    role.value = undefined
    accountId.value = 0
  }
  if (!visibleNavigation.value.some(tab => tab.key === activeTab.value)) activeTab.value = 'compose'
  if (account.value) activeTab.value = canPublish.value ? 'devices' : 'compose'
  devices.value = []
  pairing.value = undefined
  monitorDevice.value = undefined
  terminal.value = undefined
  terminalError.value = false
  history.value = []
  historyError.value = false
  libraryRequest++
  library.value = []
  libraryNext.value = ''
  libraryError.value = ''
  libraryBusy.value = false
  uploaded.value = ''
  uploadDialog.value?.close()
  showUpload.value = false
  resetDraft()
  showDevice.value = false
  showPairing.value = false
  deviceList.reset()
  assetList.reset()
  programList.reset()
  userList.reset()
  batchHours.value = 1
  for (const tab of navigation) batchFeedback[tab.key] = undefined
  drafts.value = []
  if (account.value) { void loadLibrary(); void loadDevices(); void loadDrafts(); if (activeTab.value === "users") void loadUsers() }
})
watch(monitorDevice, () => {
  terminal.value = undefined
  terminalError.value = false
  history.value = []
  historyError.value = false
  void refreshTerminal()
})
async function refreshTerminal() {
  now.value = Date.now()
  const credential = account.value
  const selected = monitorDevice.value
  if (!credential || !canPublish.value || reading || selected === undefined) return
  reading = true
  const query = "?device_id=" + selected
  try {
    const response = await adminFetch('/api/v1/devices/status' + query)
    if (!response.ok) throw new Error('status unavailable')
    const status = await response.json()
    if (account.value === credential && monitorDevice.value === selected) {
      terminal.value = status
      terminalError.value = false
    }
    const events = await adminFetch('/api/v1/devices/events' + query)
    const entries = events.ok ? await events.json() : []
    if (account.value === credential && monitorDevice.value === selected) {
      history.value = entries
      historyError.value = !events.ok
    }
  } catch {
    if (account.value === credential && monitorDevice.value === selected) { terminal.value = undefined; terminalError.value = true }
  } finally { reading = false }
}
onMounted(async () => {
  refreshTimer = setInterval(() => { now.value = Date.now(); void loadDevices() }, 5000)
  previewTimer = setInterval(() => { if (activeTab.value === 'devices' && showDevice.value) void refreshTerminal() }, 2000)
  try {
    const response = await fetch('/api/v1/auth/session')
    if (response.ok) applySession(await response.json())
  } catch { authError.value = '无法连接标牌服务。' }
  finally { checkingSession.value = false }
})
onUnmounted(() => { clearInterval(refreshTimer); clearInterval(previewTimer) })

function choose(event: Event) {
  file.value = (event.target as HTMLInputElement).files?.[0]
  uploaded.value = ''
  publishedCount.value = undefined
  error.value = ''
}

async function request<T>(path: string, body: BodyInit, type: string, extra: Record<string, string> = {}, method = "POST"): Promise<T> {
  const response = await adminFetch('/api/v1/' + path, {
    method,
    headers: { 'Content-Type': type, ...extra },
    body,
  })
  if (!response.ok) throw new Error('请求失败（' + response.status + '）' + (await response.text()).trim())
  return response.json()
}

async function run(operation: () => Promise<void>) {
  busy.value = true
  error.value = ''
  try { await operation() } catch (e) { error.value = e instanceof Error ? e.message : '请求失败' }
  finally { busy.value = false }
}

function upload() {
  const selected = file.value
  if (!selected) return
  const limit = selected.type === 'video/mp4' || /[.]mp4$/i.test(selected.name) ? 1024 : 32
  if (selected.size > limit * 1024 * 1024) {
    error.value = '文件超过 ' + (limit === 1024 ? '1 GiB' : '32 MiB')
    return
  }
  return run(async () => {
    await request<{digest: string}>('assets', selected, 'application/octet-stream', {
      'X-Signage-Filename': encodeURIComponent(selected.name),
    })
    uploaded.value = selected.name
    file.value = undefined
    uploadDialog.value?.close()
    await refreshAssetLists()
  })
}

function publish() {
  const selected = draft.value
  if (!selected || publishHint.value) return
  return run(async () => {
    const until = new Date(Date.now() + hours.value * 3600000 - 5000)
    const result = await request<{revisions: Record<string, number>}>('programs/' + selected.id + '/publish',
      JSON.stringify({version:selected.version,valid_until:until.toISOString(),device_ids:publishDevices.value.map(item => item.id)}), 'application/json')
    publishedCount.value = Object.keys(result.revisions).length
    expires.value = until.toLocaleString()
    await loadDevices()
  })
}
function addTargets() {
  const id = draft.value?.id
  const deviceIDs = availablePickedTargets.value.map(item => item.id)
  if (!id || !deviceIDs.length) return
  return run(async () => {
    const response = await adminFetch('/api/v1/programs/' + id + '/targets', {
      method: 'POST',
      headers: {'Content-Type': 'application/json'},
      body: JSON.stringify({device_ids: deviceIDs}),
    })
    await loadDevices()
    if (!response.ok) throw new Error((await response.text()).trim() || '无法添加终端')
    publishedCount.value = undefined
    pickedDevices.value = []
    showTargetPicker.value = false
  })
}
function removeTarget(device: Device) {
  const id = draft.value?.id
  if (!id) return
  return run(async () => {
    const response = await adminFetch('/api/v1/programs/' + id + '/targets/' + device.id, {method: 'DELETE'})
    if (!response.ok) throw new Error((await response.text()).trim() || '无法移除终端')
    publishedCount.value = undefined
    await loadDevices()
  })
}
const publishHint = computed(() => {
  if (!program.value.length) return '添加素材后即可发布。'
  if (!draft.value || draftDirty.value) return '请先保存当前草稿。'
  if (!pairedDevices.value.length) return '配对终端后即可发布。'
  if (!publishDevices.value.length) return '请添加至少一台已配对终端。'
  if (!Number.isFinite(hours.value) || hours.value < 1 || hours.value > 168) return '有效期须为 1 到 168 小时。'
  return ''
})
</script>

<template>
  <main v-if="checkingSession || !account" class="admin-theme login-screen">
    <div class="login-intro">
      <div class="brand"><span class="brand-mark" aria-hidden="true">▣</span> 公共数字标牌</div>
      <h1>节目管理工作台</h1>
      <p>集中管理素材、编排节目，并查看终端的实际播出状态。</p>
    </div>
    <form class="panel login-card" @submit.prevent="signIn">
      <h2>登录管理后台</h2>
      <p v-if="checkingSession" role="status">正在检查登录状态…</p>
      <template v-else>
        <label>用户名<input v-model="username" autocomplete="username" maxlength="128" required></label>
        <label>密码<input v-model="password" type="password" autocomplete="current-password" minlength="6" maxlength="256" required></label>
        <button class="primary" type="submit" :disabled="authBusy">登录</button>
        <p v-if="authError" role="alert">{{ authError }}</p>
      </template>
      <a href="?view=player">打开浏览器播放器</a>
    </form>
  </main>
  <div v-else class="admin-theme workspace">
    <aside class="sidebar">
      <div class="brand"><span class="brand-mark" aria-hidden="true">▣</span> 公共数字标牌</div>
      <nav aria-label="后台导航">
        <button v-for="tab in visibleNavigation" :key="tab.key" :aria-current="activeTab === tab.key ? 'page' : undefined"
          @click="navigate(tab.key)"><span class="nav-icon" aria-hidden="true">{{ tab.icon }}</span>{{ tab.label }}</button>
      </nav>
      <div class="account">
        <div class="account-identity">
          <strong>{{ account }}</strong>
          <small v-if="role">{{ roleNames[role] }}</small>
        </div>
        <button :disabled="busy" @click="signOut">退出</button>
      </div>
    </aside>
    <main class="content">
      <header class="topbar">
        <h1>{{ pageTitle }}</h1>
      </header>
      <section v-if="activeTab === 'assets'" class="panel" aria-labelledby="asset-list-title">
        <div class="section-heading assets-heading">
          <h2 id="asset-list-title">素材库</h2>
          <div class="asset-actions">
            <button :disabled="assetCatalogBusy || busy" @click="loadAssetCatalog()">刷新素材</button>
            <button v-if="canEdit" class="primary" :disabled="busy" aria-haspopup="dialog" @click="openUpload">＋ 上传素材</button>
          </div>
        </div>
        <dialog v-if="canEdit" ref="uploadDialog" class="form-dialog" aria-labelledby="upload-title"
          @close="closeUpload" @cancel="busy && $event.preventDefault()">
          <h2 id="upload-title">上传素材</h2>
          <form @submit.prevent="upload">
            <label>选择文件
              <input type="file" accept="image/jpeg,image/png,video/mp4" @change="choose" :disabled="busy" aria-describedby="asset-upload-limits">
            </label>
            <p id="asset-upload-limits" class="muted">JPEG / PNG 最多 32 MiB，MP4 最多 1 GiB</p>
            <p v-if="error" role="alert">{{ error }}</p>
            <p v-if="busy" role="status">正在上传…</p>
            <div class="form-actions">
              <button type="button" :disabled="busy" @click="uploadDialog?.close()">取消</button>
              <button class="primary" type="submit" :disabled="busy || !file">上传</button>
            </div>
          </form>
        </dialog>
        <p v-if="uploaded" class="notice" role="status">已上传 {{ uploaded }}</p>
        <p v-if="assetSearchActive ? assetResultsError : libraryError" role="alert">{{ assetSearchActive ? assetResultsError : libraryError }}</p>
        <ListToolbar v-model:query="assetList.query" v-model:filter="assetList.filter" search-label="搜索素材名称或摘要"
          filter-label="筛选素材类型" :options="assetFilters" :count="assetList.rows.length" :selected="assetList.selected.length"
          :busy="busy" :feedback="batchFeedback.assets" @clear="assetList.clear">
          <button class="danger" :disabled="busy" @click="removeAssets(assetList.selected)">批量移除</button>
        </ListToolbar>
        <div class="data-table list-table">
          <table aria-label="素材库">
            <thead><tr>
              <th v-if="canEdit" scope="col" class="select-cell">
                <SelectionCheckbox label="全选当前素材" :checked="assetList.all" :mixed="!assetList.all && assetList.selected.length > 0"
                  :disabled="busy || !assetList.eligible.length" @change="assetList.toggleAll" />
              </th>
              <th scope="col">素材名称</th><th scope="col">类型</th><th scope="col">大小</th><th scope="col">上传时间</th><th v-if="canEdit" scope="col">操作</th>
            </tr></thead>
            <tbody>
              <tr v-for="item in assetList.rows" :key="item.digest">
                <td v-if="canEdit" class="select-cell"><SelectionCheckbox :label="'选择素材：' + assetName(item)"
                  :checked="assetList.checked.has(item.digest)" :disabled="busy" @change="assetList.toggle(item.digest, $event)" /></td>
                <th scope="row">{{ assetName(item) }}</th>
                <td>{{ item.mime === 'video/mp4' ? '视频' : '图片' }}</td>
                <td>{{ mib(item.bytes) }}</td>
                <td>{{ item.uploaded_at ? localTime(item.uploaded_at) : '—' }}</td>
                <td v-if="canEdit"><button class="danger" :disabled="busy" :aria-label="'移除素材：' + assetName(item)"
                  @click="removeAssets([item])">移除</button></td>
              </tr>
              <tr v-if="!assetList.rows.length"><td class="empty-state" :colspan="canEdit ? 6 : 4">{{ assetCatalogBusy ? '正在加载素材…' : assetSearchActive ? '没有符合条件的素材' : '暂无素材' }}</td></tr>
            </tbody>
          </table>
        </div>
        <button v-if="assetCatalogNext" class="load-more" :disabled="assetCatalogBusy || busy" @click="loadAssetCatalog(true)">加载更多</button>
      </section>
      <div v-else-if="activeTab === 'compose'" class="compose-layout">
        <section v-if="!draft && !creatingDraft" class="panel program-catalog" aria-labelledby="compose-library-title">
          <div class="section-heading">
            <h2 id="compose-library-title">节目列表</h2>
            <button v-if="canEdit" class="primary" :disabled="busy" @click="newDraft">＋ 新建节目</button>
          </div>
          <p v-if="draftListError" role="alert">{{ draftListError }}</p>
          <ListToolbar v-model:query="programList.query" v-model:filter="programList.filter" search-label="搜索节目名称"
            filter-label="筛选节目" :options="programFilters" :count="programList.rows.length" :selected="programList.selected.length"
            :busy="busy" :feedback="batchFeedback.compose" @clear="programList.clear">
            <label class="batch-hours">有效期（小时）<input v-model.number="batchHours" type="number" min="1" max="168" :disabled="busy"></label>
            <button class="primary" :disabled="busy || !Number.isFinite(batchHours) || batchHours < 1 || batchHours > 168" @click="batchPublish">批量发布</button>
          </ListToolbar>
          <div class="data-table list-table">
            <table aria-label="已保存节目">
              <thead><tr>
                <th v-if="canPublish" scope="col" class="select-cell">
                  <SelectionCheckbox label="全选当前可发布节目" :checked="programList.all" :mixed="!programList.all && programList.selected.length > 0"
                    :disabled="busy || !programList.eligible.length" @change="programList.toggleAll" />
                </th>
                <th scope="col">节目名称</th><th scope="col">草稿版本</th><th scope="col">播放方式</th>
                <th v-if="canPublish" scope="col">发布终端</th><th scope="col">更新时间</th><th scope="col">操作</th>
              </tr></thead>
              <tbody>
                <tr v-for="item in programList.rows" :key="item.id">
                  <td v-if="canPublish" class="select-cell"><SelectionCheckbox :label="'选择节目：' + item.name"
                    :checked="programTargets(item.id).length > 0 && programList.checked.has(item.id)" :disabled="busy || !programTargets(item.id).length"
                    @change="programList.toggle(item.id, $event)" /></td>
                  <th scope="row">{{ item.name }}</th>
                  <td>{{ item.version }}</td><td>{{ item.loop ? '循环播放' : '单次播放' }}</td>
                  <td v-if="canPublish">{{ programTargets(item.id).length ? programTargets(item.id).length + ' 台' : '未分配' }}</td>
                  <td>{{ localTime(item.updated_at) }}</td>
                  <td><button :disabled="busy" :aria-label="'查看节目：' + item.name" @click="openDraft(item.id)">查看详情</button></td>
                </tr>
                <tr v-if="!programList.rows.length"><td class="empty-state" :colspan="canPublish ? 7 : 5">{{ drafts.length ? '没有符合条件的节目' : '暂无已保存节目' }}</td></tr>
              </tbody>
            </table>
          </div>
        </section>
        <div v-else class="compose-main">
          <button class="back-button" :disabled="busy" @click="backToPrograms">← 返回节目列表</button>
          <section v-if="creatingDraft && !draftName" class="panel compose-editor">
            <h2>新建节目</h2>
            <form class="create-program-form" @submit.prevent="startProgram">
              <label>节目名称<input v-model="newProgramName" placeholder="输入节目名称" maxlength="80" required></label>
              <button class="primary" type="submit" :disabled="!newProgramName.trim()">开始编排</button>
            </form>
          </section>
          <template v-else>
          <section class="panel compose-editor">
            <header class="section-heading">
              <h2>{{ draft ? (canEdit ? '编辑节目' : '节目详情') : '新节目' }}</h2>
              <div class="compose-save">
                <span class="muted" role="status">{{ draftDirty ? '未保存' : saveMessage || (draft ? '已保存 · 版本 ' + draft.version : '') }}</span>
                <button v-if="canEdit" class="primary" :disabled="busy || !draftName.trim() || !durationsValid || !draftDirty"
                  @click="saveDraft">保存草稿</button>
              </div>
            </header>
            <fieldset class="program-settings">
              <legend>节目参数</legend>
              <div class="program-settings-fields">
                <label v-if="canPublish" class="validity-field">有效期（小时）
                  <input v-model.number="hours" type="number" min="1" max="168" :disabled="busy">
                </label>
                <label class="compose-loop"><input v-model="loop" type="checkbox" :disabled="busy || !canEdit">循环播放</label>
              </div>
            </fieldset>
            <div class="queue">
              <div class="section-heading queue-heading">
                <div><h3>节目素材</h3><small class="muted">{{ program.length }} / 50 项 · 按列表顺序播放</small></div>
                <button v-if="canEdit" :disabled="busy || program.length >= 50" :aria-expanded="showAssetPicker"
                  @click="showAssetPicker = !showAssetPicker; pickedAssets = []">{{ showAssetPicker ? '收起素材库' : '＋ 添加素材' }}</button>
              </div>
              <ol v-if="program.length" class="queue-list">
                <li v-for="(item, index) in program" :key="item.id" class="queue-row">
                  <span class="queue-index" aria-hidden="true">{{ index + 1 }}</span>
                  <span class="queue-title">
                    <strong>{{ item.name }}</strong>
                    <small>{{ item.mime === 'video/mp4' ? '视频' : '图片' }}</small>
                  </span>
                  <label v-if="item.mime !== 'video/mp4'" class="queue-duration">
                    <input v-model.number="item.duration" :aria-label="'播放时长（秒）：' + item.name"
                      type="number" min="1" max="3600" step="1" :disabled="busy || !canEdit" @change="publishedCount = undefined">秒
                  </label>
                  <span v-else class="muted">播完切换</span>
                  <div v-if="canEdit" class="queue-actions">
                    <button :aria-label="'上移：' + item.name" title="上移" :disabled="busy || index === 0" @click="moveEntry(index, -1)">↑</button>
                    <button :aria-label="'下移：' + item.name" title="下移" :disabled="busy || index === program.length - 1" @click="moveEntry(index, 1)">↓</button>
                    <button :aria-label="'移除：' + item.name" :disabled="busy" @click="removeEntry(index)">移除</button>
                  </div>
                </li>
              </ol>
              <div v-else class="queue-empty">
                <strong>播放列表为空</strong>
              </div>
              <div v-if="canEdit && showAssetPicker" class="batch-picker">
                <h4>可添加素材</h4>
                <ul v-if="library.length" class="checklist" aria-label="可添加素材">
                  <li v-for="item in library" :key="item.digest">
                    <label><input v-model="pickedAssets" type="checkbox" :value="item.digest"
                      :disabled="busy || (!pickedAssets.includes(item.digest) && pickedAssets.length + program.length >= 50)">
                      <span>{{ assetName(item) }}</span><small>{{ item.mime === 'video/mp4' ? '视频' : '图片' }}</small>
                    </label>
                  </li>
                </ul>
                <p v-else>{{ libraryBusy ? '正在加载素材…' : '素材库为空' }}</p>
                <div class="batch-actions">
                  <button v-if="libraryNext" :disabled="libraryBusy || busy" @click="loadLibrary(true)">加载更多素材</button>
                  <button v-if="!library.length && !libraryBusy" :disabled="busy" @click="navigate('assets')">前往素材管理</button>
                  <button class="primary" :disabled="busy || !pickedAssets.length" @click="addPickedAssets">添加已选素材（{{ pickedAssets.length }}）</button>
                </div>
              </div>
              <p v-if="libraryError" role="alert">{{ libraryError }}</p>
              <p v-if="!durationsValid" role="alert">图片时长请输入 1 到 3600 秒的整数。</p>
            </div>
          </section>
          <section v-if="canPublish" class="panel compose-publish">
            <div class="section-heading">
              <div>
                <h2>发布终端</h2>
                <small class="muted">{{ assignedDevices.length }} 台已添加</small>
              </div>
              <button :disabled="busy || !draft" :aria-expanded="showTargetPicker"
                @click="showTargetPicker = !showTargetPicker; pickedDevices = []">{{ showTargetPicker ? '收起终端列表' : '＋ 添加终端' }}</button>
            </div>
            <div class="data-table assigned-list">
              <table aria-label="已添加终端">
                <thead><tr><th scope="col">终端名称</th><th scope="col">状态</th><th scope="col">有效方向和分辨率</th><th scope="col">目标版本</th><th scope="col">操作</th></tr></thead>
                <tbody>
                  <tr v-for="device in assignedDevices" :key="device.id">
                    <th scope="row">{{ device.name }}</th>
                    <td><span class="status-chip" :class="{ 'is-positive': online(device), 'is-warning': device.state === 'pending' || device.state === 'expired' }">{{ deviceStatus(device) }}</span></td>
                    <td>{{ deviceDisplay(device) }}</td>
                    <td>{{ device.target_revision || '待发布' }}</td>
                    <td><button :disabled="busy" :aria-label="'移除终端：' + device.name"
                      title="移除后可分配给其他节目，已下发内容仍按原有效期播放" @click="removeTarget(device)">移除</button></td>
                  </tr>
                  <tr v-if="!assignedDevices.length">
                    <td colspan="5" class="assigned-empty">{{ draft ? '暂无已添加终端' : '保存草稿后可添加终端。' }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
            <div v-if="showTargetPicker && draft" class="batch-picker target-picker">
              <h4>可添加终端</h4>
              <ul v-if="targetOptions.length" class="checklist" aria-label="可添加终端">
                <li v-for="device in targetOptions" :key="device.id">
                  <label><input v-model="pickedDevices" type="checkbox" :value="device.id" :disabled="busy || Boolean(device.program_id)">
                    <span>{{ device.name }}<br><small>{{ deviceDisplay(device) }}</small></span>
                    <small>{{ device.program_id ? '已分配给 ' + device.program_name : deviceStatus(device) }}</small>
                  </label>
                </li>
              </ul>
              <p v-else class="muted">暂无其他已配对终端。</p>
              <div class="batch-actions">
                <button class="primary" :disabled="busy || !availablePickedTargets.length"
                  @click="addTargets">添加已选终端（{{ availablePickedTargets.length }}）</button>
              </div>
            </div>
            <p v-if="fleetError" role="alert">{{ fleetError }}</p>
            <div class="publish-fields">
              <button class="primary" :disabled="busy || Boolean(publishHint)" @click="publish">发布到 {{ publishDevices.length }} 台终端</button>
            </div>
            <p v-if="publishedCount" class="publish-result" role="status">已发布到 {{ publishedCount }} 台终端 · 到期时间 {{ expires }}</p>
            <p v-else-if="publishHint" class="muted publish-note">{{ publishHint }}</p>
          </section>
          </template>
        </div>
      </div>
      <div v-else-if="activeTab === 'devices'">
        <section v-if="!showDevice" class="panel" aria-labelledby="device-list-title">
          <div class="section-heading">
            <div><h2 id="device-list-title">终端列表</h2><small class="muted">{{ devices.length }} 台终端 · {{ devices.filter(online).length }} 台在线</small></div>
            <div class="asset-actions">
              <a class="secondary-action" href="?view=player" target="_blank" rel="noopener">打开浏览器终端 ↗</a>
              <button v-if="canManage" class="primary" :disabled="busy" :aria-expanded="showPairing" @click="showPairing = !showPairing">
                {{ showPairing ? '取消新增' : '＋ 配对新终端' }}
              </button>
            </div>
          </div>
          <form v-if="canManage && showPairing" class="pair-form" @submit.prevent="createPairing">
            <label>设备名称<input v-model="deviceName" maxlength="80" required></label>
            <button class="primary" type="submit" :disabled="busy">生成一次性配对码</button>
          </form>
          <p v-if="fleetError" role="alert">{{ fleetError }}</p>
          <ListToolbar v-model:query="deviceList.query" v-model:filter="deviceList.filter" search-label="搜索终端名称、平台或编号"
            filter-label="筛选终端状态" :options="deviceFilters" :count="deviceList.rows.length" :selected="deviceList.selected.length"
            :busy="busy" :feedback="batchFeedback.devices" @clear="deviceList.clear">
            <button class="danger" :disabled="busy" @click="batchRevoke">批量吊销凭据</button>
          </ListToolbar>
          <div class="data-table list-table">
            <table aria-label="终端列表">
              <thead><tr>
                <th v-if="canManage" scope="col" class="select-cell"><SelectionCheckbox label="全选当前可管理终端"
                  :checked="deviceList.all" :mixed="!deviceList.all && deviceList.selected.length > 0"
                  :disabled="busy || !deviceList.eligible.length" @change="deviceList.toggleAll" /></th>
                <th scope="col">终端名称</th><th scope="col">平台</th><th scope="col">状态</th><th scope="col">所属节目</th>
                <th scope="col">目标版本</th><th scope="col">最近在线</th><th scope="col">操作</th>
              </tr></thead>
              <tbody>
                <tr v-for="device in deviceList.rows" :key="device.id">
                  <td v-if="canManage" class="select-cell"><SelectionCheckbox :label="'选择终端：' + device.name"
                    :checked="device.state !== 'revoked' && deviceList.checked.has(device.id)" :disabled="busy || (device.state !== 'paired' && device.state !== 'pending')"
                    @change="deviceList.toggle(device.id, $event)" /></td>
                  <th scope="row">{{ device.name }} <small class="muted">#{{ device.id }}</small></th>
                  <td>{{ platformName(device) }}</td>
                  <td><span class="status-chip" :class="{ 'is-positive': online(device), 'is-warning': device.state === 'pending' || device.state === 'expired' }">{{ deviceStatus(device) }}</span></td>
                  <td>{{ device.program_name || '—' }}</td>
                  <td>{{ device.target_revision || '—' }}</td>
                  <td>{{ device.last_seen ? localTime(device.last_seen) : '—' }}</td>
                  <td><button @click="viewDevice(device.id)" :disabled="busy" :aria-label="'查看详情：' + device.name">查看详情</button></td>
                </tr>
                <tr v-if="!deviceList.rows.length"><td class="empty-state" :colspan="canManage ? 8 : 7">{{ devices.length ? '没有符合条件的终端' : '暂无终端' }}</td></tr>
              </tbody>
            </table>
          </div>
        </section>
        <div v-else>
          <button class="back-button" @click="closeDevice">← 返回终端列表</button>
          <section class="panel terminal-panel" aria-labelledby="terminal-detail-title">
            <header class="section-heading terminal-heading">
              <div class="terminal-identity">
                <h2 id="terminal-detail-title">{{ selectedDevice?.name || '终端详情' }}</h2>
                <div v-if="selectedDevice" class="terminal-meta">
                  <span class="muted">#{{ selectedDevice.id }} · {{ platformName(selectedDevice) }}</span>
                  <span class="status-chip" :class="{ 'is-positive': online(selectedDevice), 'is-warning': selectedDevice.state === 'pending' || selectedDevice.state === 'expired' }">{{ deviceStatus(selectedDevice) }}</span>
                </div>
              </div>
              <div class="terminal-actions">
                <button @click="refreshTerminal">刷新状态</button>
                <button v-if="canManage && selectedDevice && (selectedDevice.state === 'paired' || selectedDevice.state === 'pending')"
                  class="danger" :disabled="busy" @click="revokeDevice(selectedDevice)">吊销设备凭据</button>
              </div>
            </header>
            <p v-if="pairing && pairing.id === monitorDevice && selectedDevice?.state === 'pending'" class="notice">
              配对码 <strong>{{ pairing.code }}</strong> · {{ new Date(pairing.expires_at).toLocaleTimeString() }} 过期
            </p>
            <div class="terminal-playback">
              <section class="terminal-preview" aria-label="播放预览">
                <div class="preview-toolbar">
                  <dl class="preview-facts">
                    <div><dt>所属节目</dt><dd>{{ selectedDevice?.program_name || '未分配' }}</dd></div>
                    <div><dt>方向和分辨率</dt><dd>{{ selectedDevice ? deviceDisplay(selectedDevice) : '—' }}</dd></div>
                    <div><dt>播出状态</dt><dd>{{ terminalError ? '读取失败' : !terminal?.received_at ? '暂无回报' : !terminal.fresh ? '回报已过期' : states[terminal.state] || '—' }}<span v-if="terminal?.fresh && terminal.revision"> · 版本 {{ terminal.revision }}</span></dd></div>
                    <div v-if="terminal?.details"><dt>离线可播剩余</dt><dd>{{ Math.max(0, Math.floor((terminal.details.cache_expires_at - now) / 60000)) }} 分钟</dd></div>
                  </dl>
                  <form v-if="canManage && selectedDevice && selectedDevice.state !== 'revoked'" class="terminal-rotation"
                    @submit.prevent="saveDisplay(selectedDevice)">
                    <label>画面旋转
                      <select v-model="displayRotation" :disabled="busy">
                        <option v-for="angle in displayAngles" :key="angle" :value="angle">{{ angle }}°</option>
                      </select>
                    </label>
                    <button type="submit" :disabled="busy || displayRotation === selectedDevice.rotation">保存</button>
                  </form>
                </div>
                <div class="preview-stage">
                  <div v-if="playing && !previewError" class="preview-screen" :aria-busy="!previewReady"
                    :class="{ 'quarter-turn': previewQuarterTurn }"
                    :style="{ '--preview-rotation': previewRotation + 'deg', '--preview-aspect': previewAspect }">
                    <img :key="previewKey" :src="playing.url" :alt="playing.name || (playing.mime === 'video/mp4' ? '视频缩略图' : '素材图片')"
                      class="preview-media" :class="{ 'is-loading': !previewReady }" @load="previewReady = true" @error="previewError = true">
                  </div>
                  <p v-if="!playing || !previewReady || previewError" class="preview-message" role="status">{{ previewMessage }}</p>
                </div>
                <div v-if="playing" class="preview-caption">
                  <strong>{{ playing.name || (playing.mime === 'video/mp4' ? '视频素材' : '图片素材') }}</strong>
                  <span v-if="!terminal?.playing" class="status-chip">上次确认播出</span>
                  <span v-if="playing.mime === 'video/mp4'" class="muted">视频缩略图</span>
                  <span v-if="playing.started_at" class="muted">{{ localTime(playing.started_at) }} 开始显示</span>
                </div>
                <p v-if="playing && playbackIssue" class="preview-issue" role="status">{{ playbackIssue }}</p>
                <details v-if="terminal?.received_at || terminal?.details" class="terminal-diagnostics">
                  <summary>更多参数</summary>
                  <dl class="details">
                    <dt>目标版本</dt><dd>{{ terminal.target_revision || selectedDevice?.target_revision || '暂无' }}</dd>
                    <dt>最近回报</dt><dd>{{ terminal.received_at ? localTime(Date.parse(terminal.received_at)) : '—' }}</dd>
                    <template v-if="terminal.details">
                      <dt>设备</dt><dd>{{ terminal.details.model }}<span v-if="terminal.details.os_version"> · Android {{ terminal.details.os_version }}</span> · 应用 {{ terminal.details.app_version }}</dd>
                      <dt>上报分辨率</dt><dd>{{ terminal.details.width }} × {{ terminal.details.height }}</dd>
                      <dt>设备运行时长</dt><dd>{{ Math.floor(terminal.details.uptime_seconds / 60) }} 分钟</dd>
                      <dt>可用存储</dt><dd>{{ mib(terminal.details.free_bytes) }}</dd>
                      <dt>最近下载</dt><dd v-if="terminal.details.download_revision">版本 {{ terminal.details.download_revision }} · {{ Math.floor(100 * terminal.details.download_bytes / (terminal.details.total_bytes || 1)) }}%</dd><dd v-else>暂无</dd>
                      <dt>校验通过的缓存</dt><dd>{{ terminal.details.verified_revision ? '版本 ' + terminal.details.verified_revision : '暂无有效缓存' }}</dd>
                      <dt>最近首帧</dt><dd>{{ terminal.details.first_frame_at ? localTime(terminal.details.first_frame_at) : '暂无' }}</dd>
                      <template v-if="terminal.details.failure">
                        <dt>最近问题</dt><dd>{{ reasons[terminal.details.failure] || terminal.details.failure }}</dd>
                      </template>
                    </template>
                  </dl>
                </details>
              </section>
              <section class="terminal-history" aria-labelledby="terminal-events-title">
                <div class="section-heading">
                  <h3 id="terminal-events-title">最近播出记录</h3>
                  <span v-if="history.length" class="muted">{{ history.length }} 条</span>
                </div>
                <p v-if="historyError" role="alert">无法读取播出记录。</p>
                <div v-else class="data-table terminal-events-table">
                  <table aria-label="最近播出记录">
                    <thead><tr><th scope="col">时间</th><th scope="col">版本</th><th scope="col">事件</th><th scope="col">原因</th></tr></thead>
                    <tbody>
                      <tr v-for="event in history" :key="event.id">
                        <td>{{ localTime(event.occurred_at) }}</td><td>{{ event.revision }}</td>
                        <td>{{ eventLabels[event.kind] }}</td><td>{{ reasons[event.reason] || event.reason || '—' }}</td>
                      </tr>
                      <tr v-if="!history.length"><td class="empty-state" colspan="4">{{ terminal || terminalError ? '暂无终端上传的记录' : '正在读取播出记录…' }}</td></tr>
                    </tbody>
                  </table>
                </div>
              </section>
            </div>
          </section>
        </div>
      </div>
      <div v-else-if="canManage">
        <section class="panel users-panel" aria-labelledby="users-title">
          <div class="section-heading users-heading">
            <div>
              <h2 id="users-title">用户列表</h2>
              <small class="muted">{{ users.length }} 个账号</small>
            </div>
            <button class="primary" :disabled="busy" @click="openUserDialog()">＋ 新增用户</button>
          </div>
          <p v-if="userError" role="alert">{{ userError }}</p>
          <p v-if="userNotice" class="notice" role="status">{{ userNotice }}</p>
          <ListToolbar v-model:query="userList.query" v-model:filter="userList.filter" search-label="搜索用户名或角色"
            filter-label="筛选账号" :options="userFilters" :count="userList.rows.length" :selected="userList.selected.length"
            :busy="busy" :feedback="batchFeedback.users" @clear="userList.clear">
            <button class="danger" :disabled="busy" @click="batchDisable">批量停用</button>
          </ListToolbar>
          <div class="data-table list-table">
            <table aria-label="用户列表">
              <thead><tr>
                <th scope="col" class="select-cell"><SelectionCheckbox label="全选当前可停用账号"
                  :checked="userList.all" :mixed="!userList.all && userList.selected.length > 0"
                  :disabled="busy || !userList.eligible.length" @change="userList.toggleAll" /></th>
                <th scope="col">用户名</th><th scope="col">角色</th><th scope="col">状态</th><th scope="col">操作</th>
              </tr></thead>
              <tbody>
                <tr v-for="user in userList.rows" :key="user.id">
                  <td class="select-cell"><SelectionCheckbox :label="'选择账号：' + user.username"
                    :checked="user.enabled && userList.checked.has(user.id)" :disabled="busy || !user.enabled || user.id === accountId"
                    @change="userList.toggle(user.id, $event)" /></td>
                  <th scope="row">
                    <span class="user-identity">
                      <span class="user-initial" aria-hidden="true">{{ Array.from(user.username)[0]?.toUpperCase() }}</span>
                      <span><strong>{{ user.username }}</strong><small v-if="user.id === accountId">当前账号</small></span>
                    </span>
                  </th>
                  <td><span :title="roleDescriptions[user.role]">{{ roleNames[user.role] }}</span></td>
                  <td><span class="status-chip" :class="{ 'is-positive': user.enabled }">{{ user.enabled ? '已启用' : '已停用' }}</span></td>
                  <td>
                    <div v-if="user.enabled" class="user-actions">
                      <button :disabled="busy" :aria-label="'重置密码：' + user.username" @click="openUserDialog(user)">重置密码</button>
                      <button class="danger" :disabled="busy" :aria-label="'停用：' + user.username" @click="disableUser(user)">停用</button>
                    </div>
                    <span v-else aria-label="无可用操作">—</span>
                  </td>
                </tr>
                <tr v-if="!userList.rows.length"><td colspan="5" class="empty-state">{{ userError ? '用户列表暂不可用' : users.length ? '没有符合条件的账号' : '正在读取用户…' }}</td></tr>
              </tbody>
            </table>
          </div>
        </section>
        <dialog ref="userDialog" class="form-dialog" aria-labelledby="user-dialog-title" @close="clearUserDialog" @cancel="cancelUserDialog">
          <h2 id="user-dialog-title">{{ resetUser ? '重置密码' : '新增用户' }}</h2>
          <form v-if="resetUser" @submit.prevent="savePassword">
            <p class="muted">账号：{{ resetUser.username }}</p>
            <label>新密码<input v-model="replacementPassword" type="password" minlength="6" maxlength="256"
              autocomplete="new-password" autofocus :disabled="busy" required></label>
            <p v-if="error" role="alert">{{ error }}</p>
            <div class="form-actions">
              <button type="button" :disabled="busy" @click="userDialog?.close()">取消</button>
              <button class="primary" type="submit" :disabled="busy">保存新密码</button>
            </div>
          </form>
          <form v-else @submit.prevent="createUser">
            <label>新用户名<input v-model="newUsername" maxlength="64" autocomplete="off" autofocus :disabled="busy" required></label>
            <label>初始密码<input v-model="newPassword" type="password" minlength="6" maxlength="256" autocomplete="new-password" :disabled="busy" required></label>
            <label>账号角色<select v-model="newRole" :disabled="busy" aria-describedby="user-role-description">
              <option v-for="(label,key) in roleNames" :key="key" :value="key">{{ label }}</option>
            </select></label>
            <p id="user-role-description" class="muted">{{ roleDescriptions[newRole] }}</p>
            <p v-if="error" role="alert">{{ error }}</p>
            <div class="form-actions">
              <button type="button" :disabled="busy" @click="userDialog?.close()">取消</button>
              <button class="primary" type="submit" :disabled="busy || !newUsername.trim()">新增用户</button>
            </div>
          </form>
        </dialog>
      </div>
    <p v-if="busy" role="status">正在处理…</p>
    <p v-if="error && !userDialogOpen && !showUpload" role="alert">{{ error }}</p>
    </main>
  </div>
</template>

<style src="./theme.css"></style>

<style scoped>
.workspace { min-height: 100vh; display: grid; grid-template-columns: 214px minmax(0, 1fr); }
.sidebar { position: sticky; top: 0; height: 100dvh; display: flex; flex-direction: column; gap: 2rem; padding: 28px 18px; background: var(--color-sidebar); color: var(--color-sidebar-text); }
.brand { display: flex; gap: .65rem; align-items: center; font-weight: 700; }
.brand-mark { background: var(--color-accent); color: var(--color-sidebar); border-radius: var(--radius-control); padding: .45rem; }
.sidebar nav { display: grid; gap: .5rem; }
.sidebar nav button { text-align: left; color: var(--color-sidebar-text); background: transparent; border-color: transparent; }
.content { padding: 26px clamp(16px, 3vw, 40px) 40px; max-width: 1600px; width: 100%; }
.details { display: grid; grid-template-columns: minmax(6rem,auto) 1fr; gap: .55rem 1rem; }
.details dd { margin: 0; overflow-wrap: anywhere; }
.login-screen { min-height: 100vh; display: grid; grid-template-columns: minmax(0,1fr) minmax(0,1fr); align-items: center; gap: 2rem; max-width: 1050px; margin: auto; padding: 24px; }
.login-intro { background: var(--color-sidebar); color: var(--color-sidebar-text); border-radius: 16px; padding: clamp(24px,5vw,55px); }
.login-intro h1 { margin: 2rem 0 .75rem; }
.login-intro p { color: var(--color-sidebar-muted); }
.login-card { margin: 0; }
.login-card input { width: 100%; }
.login-card a { display: block; margin-top: 1rem; }
@media(max-width: 690px) {
  .workspace, .login-screen { grid-template-columns: 1fr; }
  .sidebar { gap: .75rem; padding: 16px; }
  .sidebar nav { display: flex; flex-wrap: wrap; }
  .login-screen { align-content: center; }
}

.sidebar nav button { display: flex; align-items: center; gap: .7rem; padding: .75rem; }
.sidebar nav button:hover { background: var(--color-sidebar-hover); }
.sidebar nav button[aria-current] { color: var(--color-sidebar-text); background: var(--color-sidebar-selected); }
.nav-icon { width: 1.2rem; color: var(--color-accent); text-align: center; }
.content { min-width: 0; padding-top: 2rem; }
.topbar { margin-bottom: 1.6rem; padding-bottom: 1.15rem; border-bottom: 1px solid var(--color-border); }
.account { display: flex; align-items: center; justify-content: space-between; gap: .5rem; padding-top: .9rem; margin-top: auto; border-top: 1px solid var(--color-muted); font-size: .875rem; }
.account-identity { display: grid; gap: .3rem; min-width: 0; overflow-wrap: anywhere; }
.account-identity small { color: var(--color-sidebar-muted); }
.account button { flex: none; padding: .4rem .6rem; border-color: var(--color-muted); background: transparent; color: var(--color-sidebar-text); }
.account button:not(:disabled):hover { background: var(--color-sidebar-selected); }
.pair-form, .terminal-meta, .terminal-actions, .preview-caption {
  display: flex; align-items: center; gap: .75rem; flex-wrap: wrap;
}
.pair-form { align-items: end; margin: var(--space-4) 0; }
.pair-form input { margin-bottom: 0; }
.back-button { margin-bottom: .75rem; }
.terminal-heading { padding-bottom: var(--space-4); border-bottom: 1px solid var(--color-border); }
.terminal-identity { min-width: 0; overflow-wrap: anywhere; }
.terminal-meta { margin-top: var(--space-1); }
.terminal-playback {
  display: grid; grid-template-columns: minmax(0, 2fr) minmax(0, 1fr);
  gap: var(--space-4); margin-top: var(--space-4); align-items: start;
}
.terminal-preview, .terminal-history {
  min-width: 0; padding: var(--space-4); border: 1px solid var(--color-border);
  border-radius: var(--radius-control); background: var(--color-surface);
}
.preview-toolbar { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-3); }
.terminal-rotation {
  display: flex; align-items: center; flex-wrap: wrap; gap: var(--space-2);
}
.terminal-rotation label { display: flex; align-items: center; gap: var(--space-2); }
.terminal-rotation select { width: auto; margin: 0; }
.preview-facts {
  display: grid; grid-template-columns: repeat(auto-fit, minmax(min(7.5rem, 100%), 1fr));
  flex: 1 1 30rem; min-width: 0; gap: var(--space-3); margin: 0; font-size: var(--text-small);
}
.preview-facts dt { color: var(--color-muted); }
.preview-facts dd { margin: var(--space-1) 0 0; font-weight: 600; overflow-wrap: anywhere; }
.terminal-diagnostics { margin-top: var(--space-3); padding-top: var(--space-2); border-top: 1px solid var(--color-border); font-size: var(--text-small); }
.terminal-diagnostics summary { cursor: pointer; }
.terminal-diagnostics .details { grid-template-columns: minmax(7rem, auto) minmax(0, 1fr); margin-bottom: 0; }
.preview-stage {
  position: relative; display: grid; place-items: center; padding: var(--space-3);
  margin-top: var(--space-3); border-radius: var(--radius-control);
  background: var(--color-subtle); height: clamp(14rem, 52vh, 34rem);
  container-type: size;
}
.preview-screen {
  position: relative; container-type: size; overflow: hidden;
  width: min(100%, calc(100cqh * var(--preview-aspect))); aspect-ratio: var(--preview-aspect);
  border-radius: var(--radius-control); background: #0e1922;
}
.preview-screen[aria-busy="true"] { visibility: hidden; }
.preview-media {
  position: absolute; top: 50%; left: 50%; width: 100%; height: 100%; object-fit: contain;
  transform: translate(-50%, -50%) rotate(var(--preview-rotation));
}
.preview-screen.quarter-turn .preview-media { width: 100cqh; height: 100cqw; }
.preview-media.is-loading { opacity: 0; pointer-events: none; }
.preview-message { position: absolute; inset: 0; display: grid; place-items: center; margin: 0; padding: var(--space-3); color: var(--color-muted); text-align: center; }
.preview-caption { justify-content: space-between; margin-top: var(--space-3); font-size: var(--text-small); overflow-wrap: anywhere; }
.preview-issue { margin: var(--space-2) 0 0; font-size: var(--text-small); color: var(--color-muted); }
.terminal-history h3 { margin: 0; font-size: var(--text-body); }
.terminal-events-table { margin-top: var(--space-3); max-height: clamp(16rem, 52vh, 34rem); overflow: auto; font-size: var(--text-small); }
.terminal-events-table td { white-space: normal; overflow-wrap: anywhere; }
@media (max-width: 1100px) {
  .terminal-playback { grid-template-columns: minmax(0, 1fr); }
}
.terminal-events-table thead th { position: sticky; top: 0; }
.terminal-events-table .empty-state { text-align: center; }
.compose-save, .publish-fields, .batch-actions { display: flex; align-items: center; gap: .75rem; flex-wrap: wrap; }
.queue-title small { color: var(--color-muted); font-size: .82rem; }
.batch-hours { display: flex; align-items: center; gap: var(--space-2); }
.batch-hours input { width: 5.25rem; margin: 0; }
.queue-title { display: grid; gap: .2rem; min-width: 0; overflow-wrap: anywhere; }
.create-program-form { display: flex; align-items: end; flex-wrap: wrap; gap: .75rem; }
.create-program-form input { margin-bottom: 0; }
.program-settings { min-width: 0; margin: 1rem 0; padding: .65rem .9rem .8rem; border: 1px solid var(--color-border); border-radius: var(--radius-control); background: var(--color-subtle); }
.program-settings legend { padding: 0 .3rem; font-size: .9rem; font-weight: 600; }
.program-settings-fields { display: flex; align-items: end; flex-wrap: wrap; gap: .65rem 1.2rem; font-size: .875rem; }
.validity-field input { margin-bottom: 0; }
.compose-loop { display: flex; align-items: center; padding: .55rem 0; gap: .35rem; }
.compose-loop input { accent-color: var(--color-primary); }
.queue { border: 1px solid var(--color-border); border-radius: var(--radius-control); overflow: hidden; }
.queue-heading { padding: .75rem 1rem; background: var(--color-subtle); }
.queue-list { margin: 0; padding: 0; list-style: none; }
.queue-row { display: grid; grid-template-columns: auto minmax(0, 1fr) auto auto; gap: .8rem; align-items: center; padding: .7rem 1rem; border-top: 1px solid var(--color-border); }
.queue-index { display: grid; place-items: center; min-width: 1.65rem; height: 1.65rem; border-radius: 6px; background: var(--color-subtle); color: var(--color-muted); font: 600 .8rem system-ui; }
.queue-actions, .queue-duration { display: flex; gap: .35rem; align-items: center; }
.queue-actions button { padding: .35rem .5rem; }
.queue-duration input { width: 4.65rem; margin: 0; }
.queue-empty { display: grid; place-items: center; gap: .6rem; padding: 2.25rem 1rem; text-align: center; color: var(--color-muted); }
.batch-picker { padding: .85rem 1rem; background: var(--color-subtle); border-top: 1px solid var(--color-border); }
.batch-picker h4 { margin: 0 0 .55rem; font-size: .9rem; }
.checklist { list-style: none; margin: 0; padding: 0; }
.checklist { max-height: 17rem; overflow: auto; border: 1px solid var(--color-border); border-radius: var(--radius-control); background: var(--color-surface); }
.checklist li + li { border-top: 1px solid var(--color-border); }
.checklist label { display: grid; grid-template-columns: auto minmax(0, 1fr) minmax(0, auto); gap: .65rem; align-items: center; padding: .65rem .75rem; overflow-wrap: anywhere; }
.checklist input { accent-color: var(--color-primary); }
.checklist small { color: var(--color-muted); }
.checklist label:has(input:disabled) { background: var(--color-subtle); color: var(--color-muted); }
.batch-actions { justify-content: flex-end; margin-top: .65rem; }
.target-picker { margin-top: .75rem; border: 1px solid var(--color-border); border-radius: var(--radius-control); }
.assigned-list { margin: var(--space-3) 0; }
.assigned-list table { table-layout: fixed; }
.assigned-list thead th:first-child { width: 44%; }
.assigned-list thead th:last-child { width: 17%; }
.assigned-list .assigned-empty { padding: 1rem .75rem; text-align: center; color: var(--color-muted); }
.assigned-list button { padding: .3rem .5rem; }
.queue p[role=alert] { padding: 0 1rem; }
.publish-fields { align-items: end; margin-top: .9rem; }
.publish-note, .publish-result { margin: .75rem 0 0; }
.publish-result { color: var(--color-primary); font-weight: 600; }
.users-heading { margin-bottom: 1rem; }
.users-heading h2 { margin-bottom: .15rem; }
.user-identity, .user-actions { display: flex; align-items: center; gap: .5rem; }
.user-initial { display: grid; place-items: center; flex: none; width: 2rem; height: 2rem; border-radius: var(--radius-control); background: var(--color-positive-bg); color: var(--color-primary); }
.user-identity small { display: block; margin-top: .2rem; color: var(--color-muted); font-weight: 400; }
.user-actions { flex-wrap: wrap; }
.user-actions button { padding: .35rem .55rem; }
.assets-heading { margin-bottom: var(--space-4); }
.asset-actions { display: flex; align-items: center; flex-wrap: wrap; gap: var(--space-2); }
.load-more { margin-top: var(--space-3); }
@media(max-width: 540px) {
  .user-initial { display: none; }
  .user-actions { gap: .28rem; }
  .user-actions button { padding: .3rem; }
  .assigned-list thead th:first-child { width: 37%; }
  .assigned-list thead th:last-child { width: 20%; }
  .assigned-list button { padding: .25rem .35rem; }
  .checklist label { grid-template-columns: auto minmax(0, 1fr); }
  .checklist small { grid-column: 2; }
  .queue-row { grid-template-columns: auto minmax(0, 1fr); }
  .queue-duration, .queue-row > .compose-muted { grid-column: 2; }
  .queue-actions { grid-column: 2; }
}
@media(max-width: 900px) {
}
@media(max-width: 690px) {
  .workspace { grid-template-columns: minmax(0, 1fr); }
  .sidebar { position: static; height: auto; }
}
</style>
