const CACHE_NAME = 'open-tdm-v4';
// Only files that exist at fixed URLs. Stylesheets and scripts carry a ?v= hash
// that changes with the file, so they are cached the first time they are fetched.
const ASSETS_TO_CACHE = [
  '/static/fonts/outfit.css',
  '/open_tdm.jpeg',
  '/favicon.ico',
  '/static/manifest.json'
];

self.addEventListener('install', event => {
  event.waitUntil(
    caches.open(CACHE_NAME)
      // One missing file must not fail the whole install, as cache.addAll would.
      .then(cache => Promise.allSettled(ASSETS_TO_CACHE.map(url => cache.add(url))))
      .then(() => self.skipWaiting())
  );
});

self.addEventListener('activate', event => {
  event.waitUntil(
    caches.keys()
      .then(keys => Promise.all(
        keys.filter(key => key !== CACHE_NAME).map(key => caches.delete(key))
      ))
      .then(() => self.clients.claim())
  );
});

const STATIC_RE = /^\/(static\/|favicon\.ico$|open_tdm\.jpeg$)/;

function cachePut(request, response) {
  if (!response || !response.ok) return;
  const copy = response.clone();
  caches.open(CACHE_NAME).then(cache => cache.put(request, copy)).catch(() => {});
}

self.addEventListener('fetch', event => {
  const url = new URL(event.request.url);
  // Only cache GET requests to our origin
  if (event.request.method !== 'GET' || url.origin !== self.location.origin) {
    return;
  }

  if (STATIC_RE.test(url.pathname)) {
    // Versioned (?v=hash) files never change: cache-first.
    // Unversioned files: stale-while-revalidate so edits still reach users.
    const versioned = url.searchParams.has('v');
    event.respondWith(
      caches.match(event.request).then(cached => {
        if (cached && versioned) return cached;
        const network = fetch(event.request).then(response => {
          cachePut(event.request, response);
          return response;
        });
        return cached || network;
      }).catch(() => Response.error())
    );
    return;
  }

  // HTML pages (HTML/HTMX requests): network-first, cached copy when offline.
  event.respondWith(
    fetch(event.request).catch(() =>
      caches.match(event.request).then(cached => cached || Response.error())
    )
  );
});

// Title and body come from the server payload (already localized).
self.addEventListener('push', function(event) {
  let data = {};
  if (event.data) {
    try {
      data = event.data.json();
    } catch (e) {
      data = { body: event.data.text() };
    }
  }

  const options = {
    body: data.body || '',
    icon: '/open_tdm.jpeg',
    badge: '/open_tdm.jpeg',
    vibrate: [100, 50, 100],
    data: { url: data.url || '/' }
  };

  event.waitUntil(
    self.registration.showNotification(data.title || 'Open TDM', options)
  );
});

self.addEventListener('notificationclick', function(event) {
  event.notification.close();
  const target = new URL(event.notification.data.url, self.location.origin).href;

  event.waitUntil(
    clients.matchAll({ type: 'window' }).then(windowClients => {
      // Reuse a window/tab that is already on the target URL
      for (const client of windowClients) {
        if (client.url === target && 'focus' in client) {
          return client.focus();
        }
      }
      if (clients.openWindow) {
        return clients.openWindow(target);
      }
    })
  );
});
