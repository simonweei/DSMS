import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import { fileURLToPath } from 'node:url'

const dashboard = fileURLToPath(new URL('.', import.meta.url))
export default defineConfig(({ mode }) => {
  const player = mode === 'player'
  const terminalVersion = process.env.SIGNAGE_TERMINAL_VERSION_CODE
  return {
    plugins: [vue()],
    root: player ? fileURLToPath(new URL('./player', import.meta.url)) : dashboard,
    base: player ? '/player/' : '/admin/',
    define: {'import.meta.env.VITE_TERMINAL_VERSION': JSON.stringify(terminalVersion ? `0.${terminalVersion}` : 'Web')},
    publicDir: player ? fileURLToPath(new URL('./public', import.meta.url)) : false,
    build: {outDir: fileURLToPath(new URL(player ? './dist/player' : './dist/admin', import.meta.url)), emptyOutDir: true},
    server: {
      fs: {allow: [dashboard]},
      proxy: player ? {'/api': 'http://127.0.0.1:8090'} : {
        '/api': 'http://127.0.0.1:8080',
        '/player': 'http://127.0.0.1:8080',
      },
    },
  }
})
