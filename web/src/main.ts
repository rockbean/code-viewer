import { createApp } from 'vue'
import App from './App.vue'
import './styles.css'
import { initAuth } from './auth'

initAuth()
createApp(App).mount('#app')
