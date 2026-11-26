import { createApp } from 'vue'
import { createPinia } from 'pinia'
import * as ElementPlusIconsVue from '@element-plus/icons-vue'
// Imperative services are imported in scripts, outside the template resolver.
import 'element-plus/es/components/message/style/css'
import 'element-plus/es/components/message-box/style/css'
import './styles/index.css'
import App from './App.vue'
import router from './router'
import { setupRouterGuard } from './router/guard'

const app = createApp(App)

// 菜单图标以字符串存储，全局注册后可通过 <component :is="name"> 渲染
for (const [name, component] of Object.entries(ElementPlusIconsVue)) {
  app.component(name, component)
}

app.use(createPinia())
// 必须在 app.use(router) 之前注册，首次导航才会经过守卫加载菜单
setupRouterGuard(router)
app.use(router)
app.mount('#app')
