<script setup lang="ts">
defineProps<{ label: string; checked: boolean; mixed?: boolean; disabled?: boolean }>()
defineEmits<{ change: [checked: boolean] }>()
</script>

<template>
  <input type="checkbox" :aria-label="label" :checked="checked" :disabled="disabled" :indeterminate.prop="Boolean(mixed)"
    @change="$emit('change', ($event.target as HTMLInputElement).checked)">
</template>
