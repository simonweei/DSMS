const shell = 'signage-player-shell-v4'
const base = new URL('./', self.location.href)
const index = base.href
const isAsset = url => url.origin === base.origin && url.pathname.startsWith(base.pathname + 'assets/')

async function saveShell(response) {
  const html = await response.clone().text()
  const assets = [...html.matchAll(/(?:src|href)="([^"]+)"/g)]
    .map(match => new URL(match[1], base)).filter(isAsset)
  if (!assets.length) throw new Error('Player shell has no application assets')
  const cache = await caches.open(shell)
  const missing = []
  for (const url of assets) if (!await cache.match(url.href)) missing.push(url.href)
  if (missing.length) await cache.addAll(missing)
  await cache.put(index, response)
}

self.addEventListener('install', event => event.waitUntil((async () => {
  const response = await fetch(index, { cache: 'reload' })
  if (!response.ok) throw new Error('Cannot cache player shell')
  await saveShell(response)
  await self.skipWaiting()
})()))

self.addEventListener('activate', event => event.waitUntil(self.clients.claim()))

self.addEventListener('fetch', event => {
  const url = new URL(event.request.url)
  if (event.request.mode === 'navigate' && url.origin === base.origin && url.pathname === base.pathname) {
    event.respondWith((async () => {
      const cached = await caches.match(index, { cacheName: shell }).catch(() => undefined)
      const controller = new AbortController()
      const timeout = cached && setTimeout(() => controller.abort(), 3000)
      try {
        const response = await fetch(event.request, { signal: controller.signal })
        if (response.status >= 500 && cached) return cached
        if (response.ok) {
          event.waitUntil(saveShell(response.clone()).catch(() => { /* keep the last complete shell */ }))
        }
        return response
      }
      catch { return cached || Response.error() }
      finally { clearTimeout(timeout) }
    })())
  } else if (event.request.method === 'GET' && isAsset(url)) {
    event.respondWith((async () => {
      const cache = await caches.open(shell)
      const cached = await cache.match(event.request)
      if (cached) return cached
      const response = await fetch(event.request)
      if (response.ok) await cache.put(event.request, response.clone())
      return response
    })())
  }
})
