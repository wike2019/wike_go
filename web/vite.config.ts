import { existsSync, readdirSync } from 'node:fs'
import { join } from 'node:path'
import { fileURLToPath, URL } from 'node:url'
import vue from '@vitejs/plugin-vue'
import Components from 'unplugin-vue-components/vite'
import { ElementPlusResolver } from 'unplugin-vue-components/resolvers'
import { defineConfig } from 'vite'

// 按需引入会在进入新页面时才发现组件样式。Vite 因此重新预构建，
// 正在加载的动态模块会收到 504 Outdated Optimize Dep，登录后跳转直接失败。
function elementPlusStyleDeps(): string[] {
  const componentsDir = fileURLToPath(new URL('./node_modules/element-plus/es/components', import.meta.url))
  return readdirSync(componentsDir, { withFileTypes: true })
    .filter((entry) => entry.isDirectory() && existsSync(join(componentsDir, entry.name, 'style/css.mjs')))
    .map((entry) => `element-plus/es/components/${entry.name}/style/css`)
}

// https://vite.dev/config/
export default defineConfig({
  plugins: [vue(), Components({ resolvers: [ElementPlusResolver()], dts: false })],
  resolve: {
    alias: {
      '@': fileURLToPath(new URL('./src', import.meta.url)),
    },
  },
  optimizeDeps: {
    include: ['element-plus/es', '@element-plus/icons-vue', ...elementPlusStyleDeps()],
  },
  server: {
    host: '0.0.0.0',
    port: 1555,
    allowedHosts: ['demo2.ng2-oa.com'],
    proxy: {
      '/api': {
        target: 'http://127.0.0.1:8888',
        changeOrigin: true,
        ws: true,
      },
    },
  },
})
