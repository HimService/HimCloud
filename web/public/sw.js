// MyCloud PWA Service Worker：僅快取靜態殼層，絕不快取 /api/ 或 /node/ 敏感資料。
const CACHE_NAME = 'mycloud-shell-v1'
const SHELL_ASSETS = ['/', '/manifest.webmanifest']

self.addEventListener('install', (event) => {
  event.waitUntil(
    caches.open(CACHE_NAME).then((cache) => cache.addAll(SHELL_ASSETS)).then(() => self.skipWaiting()),
  )
})

self.addEventListener('activate', (event) => {
  event.waitUntil(
    caches.keys().then((keys) =>
      Promise.all(keys.filter((k) => k !== CACHE_NAME).map((k) => caches.delete(k))),
    ).then(() => self.clients.claim()),
  )
})

self.addEventListener('fetch', (event) => {
  const url = new URL(event.request.url)
  if (event.request.method !== 'GET') return
  if (url.pathname.startsWith('/api/') || url.pathname.startsWith('/node/') || url.pathname.startsWith('/ws/')) {
    return
  }
  event.respondWith(
    fetch(event.request).catch(() => caches.match(event.request)),
  )
})
