<script setup lang="ts">
import Icon from './Icon.vue'

defineProps<{
  title: string
  titleId: string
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
    <h2 :id="titleId">{{ title }}<span class="list-count" aria-live="polite" :aria-label="'当前显示 ' + count + ' 项'">{{ count }}</span></h2>
    <div class="search-field">
      <Icon name="search" />
      <input v-model="query" type="search" :aria-label="searchLabel" :title="searchLabel" :placeholder="searchLabel" maxlength="100" :disabled="busy">
    </div>
    <select v-model="filter" :aria-label="filterLabel" :disabled="busy">
      <option v-for="item in options" :key="item.value" :value="item.value">{{ item.label }}</option>
    </select>
    <slot name="tools" />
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
