import { createApp } from 'vue'
import {
  ElAlert, ElButton, ElConfigProvider, ElDialog, ElIcon, ElInput,
  ElMessage, ElMessageBox, ElTag,
} from 'element-plus'
import 'element-plus/dist/index.css'
import App from './App.vue'
import './style.css'

const app = createApp(App)
for (const component of [ElAlert, ElButton, ElConfigProvider, ElDialog, ElIcon, ElInput, ElTag]) {
  app.component(component.name!, component)
}
app.use(ElMessage)
app.use(ElMessageBox)
app.mount('#app')
