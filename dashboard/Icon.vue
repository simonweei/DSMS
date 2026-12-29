<script setup lang="ts">
const paths = {
  devices: 'M4 4h16a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2ZM12 18v3m-4 0h8',
  assets: 'M5 3h14a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2ZM3 17l5-5 4 4 4-5 5 5M10 8a1.5 1.5 0 1 1-3 0 1.5 1.5 0 1 1 3 0Z',
  compose: 'M21.5 2.5 15 21l-4.1-7.9L3 9zM11 13 21 3',
  users: 'M16 21v-1a5 5 0 0 0-5-5H7a5 5 0 0 0-5 5v1M13 7a4 4 0 1 1-8 0 4 4 0 1 1 8 0ZM17 4a3.5 3.5 0 0 1 0 7m1 4a5 5 0 0 1 4 5v1',
  user: 'M20 21a7 7 0 0 0-7-7h-2a7 7 0 0 0-7 7M16 7a4 4 0 1 1-8 0 4 4 0 1 1 8 0Z',
  lock: 'M6 10h12a2 2 0 0 1 2 2v7a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2v-7a2 2 0 0 1 2-2Zm1 0V7a5 5 0 0 1 10 0v3m-5 4v3',
  eye: 'M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12Zm13 0a3 3 0 1 1-6 0 3 3 0 1 1 6 0Z',
  hidden: 'm3 3 18 18M9 5.5a9.5 9.5 0 0 1 3-.5c6.5 0 10 7 10 7s-.8 1.6-2.5 3.3M5 8a17 17 0 0 0-3 4s3.5 7 10 7q2.4 0 4.5-1.1M10 10a3 3 0 0 0 4 4',
  exit: 'M10 4H5a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h5m-1-8h12m-5-5 5 5-5 5',
  external: 'M13 4h7v7m0-7L10 14m-1-9H5a1 1 0 0 0-1 1v13a1 1 0 0 0 1 1h13a1 1 0 0 0 1-1v-4',
  player: 'M4 4h16a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2Zm6 4.5 5.5 3.5-5.5 3.5Z',
  plus: 'M5 12h14M12 5v14',
  upload: 'M12 16V3m-5 5 5-5 5 5M3 15v4a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-4',
  refresh: 'M21 4v6h-6m-12 10v-6h6M4 9a8.5 8.5 0 0 1 14-3l3 4M3 14l3 4a8.5 8.5 0 0 0 14-3',
  search: 'M17.5 10.5a7 7 0 1 1-14 0 7 7 0 1 1 14 0ZM16 16l5 5',
  down: 'm6 9 6 6 6-6',
  next: 'm9 6 6 6-6 6',
  back: 'M20 12H4m7-7-7 7 7 7',
  arrow: 'M4 12h16m-7-7 7 7-7 7',
  close: 'M6 6l12 12M6 18 18 6',
  sidebar: 'M5 4h14a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2Zm4 0v16',
  online: 'M2 12h4l4-9 4 18 4-9h4',
  offline: 'M2 8q1-.9 2.4-1.6M9 4.8Q16 3 22 8M5.5 12q1.6-1.5 3.6-2m4.5-.3q2.7.3 4.9 2.3M9 16q3-2.5 6 0m-3 4h.01M2 2l20 20',
  pair: 'M3 3h7v7H3zM14 3h7v7h-7zM3 14h7v7H3zM14 14h3v3h-3zm7 0v3m0 4h-4m-3-1v1',
  clock: 'M21 12a9 9 0 1 1-18 0 9 9 0 1 1 18 0ZM12 7v5l3 2',
  loop: 'M4 11V8a2 2 0 0 1 2-2h14m-3-3 3 3-3 3m3 4v3a2 2 0 0 1-2 2H4m3-3-3 3 3 3',
  check: 'm4 12 5 5L20 6',
  copy: 'M10 8h9a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2h-9a2 2 0 0 1-2-2v-9a2 2 0 0 1 2-2ZM4 16q-1 0-1-2V5a2 2 0 0 1 2-2h9q2 0 2 1',
  trash: 'M3 6h18M9 6V3h6v3m-10 0 1 14q0 1 1 1h10q1 0 1-1l1-14M10 10v7m4-7v7',
  grid: 'M3 3h7v7H3zM14 3h7v7h-7zM3 14h7v7H3zM14 14h7v7h-7z',
  list: 'M4 6h.1M8 6h12M4 12h.1M8 12h12M4 18h.1M8 18h12',
  operations: 'M6 3h12a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2Zm2 5h8m-8 4h8m-8 4h5',
}
defineProps<{ name: keyof typeof paths }>()
</script>

<template>
  <svg class="icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"
    stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
    <path :d="paths[name]" />
  </svg>
</template>
