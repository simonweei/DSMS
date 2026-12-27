import { createApp } from 'vue'
import App from './App.vue'
import Player from './Player.vue'

const view = new URLSearchParams(location.search).get('view')
createApp(view === 'player' ? Player : App).mount('#app')
