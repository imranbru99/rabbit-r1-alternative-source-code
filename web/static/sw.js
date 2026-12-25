// Keeps the page of the pocket app on the phone, so that it opens without a connection.
// Personal data never goes into this cache: addresses under /pocket/api and /pocket/media are not touched.
const store = 'thimble-@VERSION@', shell = ['/pocket/', '/pocket/manifest.webmanifest', '/static/pocket.css', '/static/pocket.js', '/static/icon.svg', '/static/icon-192.png'];
self.addEventListener('install', e => e.waitUntil(caches.open(store).then(c => c.addAll(shell.map(u => new Request(u, { cache: 'reload' })))).then(() => self.skipWaiting())));
self.addEventListener('activate', e => e.waitUntil(caches.keys().then(ks => Promise.all(ks.filter(k => k !== store).map(k => caches.delete(k)))).then(() => self.clients.claim())));
self.addEventListener('fetch', e => {
  const u = new URL(e.request.url);
  if (e.request.method !== 'GET' || u.origin !== location.origin || !shell.includes(u.pathname)) return;
  e.respondWith((async () => {
    const kept = await caches.match(u.pathname);
    try {
      const fresh = await fetch(u.pathname, { cache: 'no-cache', signal: kept ? AbortSignal.timeout(2500) : undefined });
      return fresh.ok || !kept ? fresh : kept;
    } catch (x) { if (kept) return kept; throw x; }
  })());
});
