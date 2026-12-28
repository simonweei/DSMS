<script setup lang="ts">
import { ref, watch } from 'vue'
import Icon from './Icon.vue'

const props = defineProps<{ item: { digest: string; mime: string } }>()
const unavailable = ref(false)
// A manual refresh returns a fresh object, including for previously failed covers.
watch(() => props.item, () => { unavailable.value = false })
</script>

<template>
  <span class="thumb" aria-hidden="true">
    <img v-if="!unavailable" :src="'/api/v1/assets/' + item.digest + '/thumbnail'" alt=""
      loading="lazy" decoding="async" @error="unavailable = true">
    <Icon v-else :name="item.mime === 'video/mp4' ? 'player' : 'assets'" />
  </span>
</template>

<style scoped>
.thumb {
  display: grid; place-items: center; flex: none; width: 60px; aspect-ratio: 1.55; border-radius: 6px;
  background: #e9edfc; color: #626ed0; overflow: hidden;
}
.thumb img { width: 100%; height: 100%; min-height: 0; object-fit: cover; }
</style>
