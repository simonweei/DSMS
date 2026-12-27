import { computed, reactive, ref, watch } from 'vue'

export function useList<T, Key extends string | number>(
  source: () => T[],
  keyOf: (row: T) => Key,
  matches: (row: T, query: string, filter: string) => boolean,
  canSelect: (row: T) => boolean,
) {
  const query = ref('')
  const filter = ref('')
  const checked = ref(new Set<Key>())
  const rows = computed(() => source().filter(row => matches(row, query.value.trim().toLowerCase(), filter.value)))
  const eligible = computed(() => rows.value.filter(canSelect))
  const selected = computed(() => eligible.value.filter(row => checked.value.has(keyOf(row))))
  const all = computed(() => eligible.value.length > 0 && selected.value.length === eligible.value.length)

  function clear() { checked.value.clear() }
  function toggle(key: Key, on: boolean) {
    if (on) checked.value.add(key)
    else checked.value.delete(key)
  }
  function toggleAll(on: boolean) {
    clear()
    if (on) eligible.value.forEach(row => checked.value.add(keyOf(row)))
  }
  function reset() {
    query.value = ''
    filter.value = ''
    clear()
  }

  watch([query, filter], clear, { flush: 'sync' })
  return reactive({ query, filter, rows, selected, eligible, all, checked, toggle, toggleAll, clear, reset })
}
