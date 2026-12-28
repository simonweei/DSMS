<script setup lang="ts">
import Icon from './Icon.vue'
defineProps<{ icon: 'devices' | 'assets' | 'compose' | 'users' | 'search' | 'player'; title: string; hint?: string }>()
</script>

<template>
  <div class="empty">
    <span class="symbol"><Icon :name="icon" /></span>
    <strong>{{ title }}</strong>
    <span v-if="hint">{{ hint }}</span>
    <slot />
  </div>
</template>

<style scoped>
.empty { display: grid; place-items: center; text-align: center; gap: 7px; color: var(--color-muted); padding: clamp(32px, 7vh, 80px) 15px; }
.symbol { display: grid; place-items: center; position: relative; width: 72px; height: 58px; margin-bottom: 14px; }
.symbol::before, .symbol::after { content: ''; position: absolute; inset: 0; border-radius: 15px; background: #e9ebff; transform: rotate(-12deg); }
.symbol::after { transform: none; background: linear-gradient(#fafbff,#f1f3ff); border: 1px solid #d5dbff; box-shadow: 0 5px 16px #414eac12; }
.icon { z-index: 1; width: 31px; height: 31px; color: #6465e9; stroke-width: 1.6; }
strong { font-size: 16px; color: var(--color-text); font-weight: 600; }
</style>
