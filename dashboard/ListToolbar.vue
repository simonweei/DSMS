<script setup lang="ts">
defineProps<{
  searchLabel: string
  filterLabel: string
  options: { value: string; label: string }[]
  count: number
  selected: number
  busy: boolean
  feedback?: { done: number; failures: string[] }
}>()
defineEmits<{ clear: [] }>()
const query = defineModel<string>('query', { required: true })
const filter = defineModel<string>('filter', { required: true })
</script>

<template>
  <div class="list-toolbar">
    <input v-model="query" type="search" :aria-label="searchLabel" :placeholder="searchLabel" maxlength="100" :disabled="busy">
    <select v-model="filter" :aria-label="filterLabel" :disabled="busy">
      <option v-for="item in options" :key="item.value" :value="item.value">{{ item.label }}</option>
    </select>
    <span class="muted list-count">当前显示 {{ count }} 项</span>
  </div>
  <div v-if="selected" class="list-batch">
    <strong>已选 {{ selected }} 项</strong>
    <slot />
    <button :disabled="busy" @click="$emit('clear')">取消选择</button>
  </div>
  <div v-if="feedback" class="list-feedback" :class="{ notice: !feedback.failures.length }" role="status">
    <strong>成功 {{ feedback.done }} 项<span v-if="feedback.failures.length">，失败 {{ feedback.failures.length }} 项</span></strong>
    <ul v-if="feedback.failures.length"><li v-for="(message, index) in feedback.failures" :key="index">{{ message }}</li></ul>
  </div>
</template>
