import { createApp } from 'vue'
import { createPinia } from 'pinia'
import './styles/theme.css'
import App from './App.vue'
import { vDraggableModal } from './directives/draggableModal'

const app = createApp(App)
app.directive('draggable-modal', vDraggableModal)
app.use(createPinia())
app.mount('#app')
