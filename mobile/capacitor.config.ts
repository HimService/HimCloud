import type { CapacitorConfig } from '@capacitor/cli'

// Capacitor 原生行動端封裝設定（支援 Android / iOS）
const config: CapacitorConfig = {
  appId: 'com.mycloud.mobile',
  appName: 'MyCloud',
  webDir: 'dist',
  server: {
    // 允許本機自架或內網開發環境連線；正式上線建議使用 HTTPS
    androidScheme: 'https',
    cleartext: true,
  },
  plugins: {
    CapacitorHttp: {
      // 啟用原生 HTTP 通道，徹底避免跨網域 CORS 限制並保留完整 Header
      enabled: true,
    },
  },
}

export default config
