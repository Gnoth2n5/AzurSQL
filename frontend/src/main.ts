import { createApp } from 'vue'
import { createPinia } from 'pinia'
import './styles/theme.css'
import App from './App.vue'
import { vDraggableModal } from './directives/draggableModal'
import { installGlobalErrorLogging } from './utils/clientLog'

const app = createApp(App)
installGlobalErrorLogging(app)
app.directive('draggable-modal', vDraggableModal)
app.use(createPinia())
app.mount('#app')
