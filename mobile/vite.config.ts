import { fileURLToPath, URL } from 'node:url'
import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import tailwindcss from '@tailwindcss/vite'

// 行動端建置與開發伺服器設定（開發模式自動代理至本機 MyCloud Panel）
export default defineConfig({
  plugins: [vue(), tailwindcss()],
  resolve: {
    alias: {
      '@': fileURLToPath(new URL('./src', import.meta.url)),
    },
  },
  server: {
    port: 5175,
    proxy: {
      '/api': {
        target: process.env.VITE_MYCLOUD_PROXY_TARGET || 'http://127.0.0.1:8080',
        changeOrigin: true,
      },
      '/node': {
        target: process.env.VITE_MYCLOUD_PROXY_TARGET || 'http://127.0.0.1:8080',
        changeOrigin: true,
      },
    },
  },
})
