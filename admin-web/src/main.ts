import { createApp } from 'vue'
import { createPinia } from 'pinia'
import App from './App.vue'
import router from './router'
import './styles.css'
import { useSession } from '@/stores/session'

const pinia = createPinia()
const app = createApp(App)
app.use(pinia)
app.use(router)

window.addEventListener('auth:logout', () => {
  useSession(pinia).clear()
  if (router.currentRoute.value.name !== 'login') {
    router.push({ name: 'login' })
  }
})

app.mount('#app')
