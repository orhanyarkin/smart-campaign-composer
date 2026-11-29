// Geist, self-hosted (FR-UI-01, D-11). Its stylesheet declares each subset with a
// unicode-range, so a Turkish page downloads latin and latin-ext only.
import '@fontsource-variable/geist/wght.css'
import './styles/tokens.css'
import './styles/base.css'
import { createApp } from 'vue'
import App from './App.vue'
import { router } from './router'

createApp(App).use(router).mount('#app')
