const shell = 'signage-player-shell-v3'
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
  if (event.request.mode === 'navigate' && url.origin === base.origin &&
      url.pathname.startsWith(base.pathname) && url.searchParams.get('view') === 'player') {
    event.respondWith((async () => {
      try {
        const response = await fetch(event.request)
        if (response.ok) {
          try { await saveShell(response.clone()) } catch { /* keep the last complete shell */ }
        }
        return response
      }
      catch { return (await caches.match(index, { cacheName: shell })) || Response.error() }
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
