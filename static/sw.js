const CACHE_NAME = 'open-tdm-v3';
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

self.addEventListener('fetch', tournament => {
  // Only cache GET requests to our origin
  if (tournament.request.method !== 'GET' || !tournament.request.url.startsWith(self.location.origin)) {
    return;
  }
  
  // For static assets, do a cache-first approach
  if (tournament.request.url.includes('/static/') || tournament.request.url.includes('.jpeg') || tournament.request.url.includes('.ico')) {
    tournament.respondWith(
      caches.match(tournament.request).then(cachedResponse => {
        return cachedResponse || fetch(tournament.request).then(response => {
          if (!response || !response.ok) return response;
          const copy = response.clone();
          caches.open(CACHE_NAME).then(cache => cache.put(tournament.request, copy)).catch(() => {});
          return response;
        });
      })
    );
    return;
  }

  // For HTML pages (HTML/HTMX requests), do a network-first approach
  tournament.respondWith(
    fetch(tournament.request)
      .then(response => {
        // Optionally cache the HTML pages if you want offline support
        return response;
      })
      .catch(() => {
        return caches.match(tournament.request);
      })
  );
});

self.addEventListener('push', function(tournament) {
  let data = {};
  if (tournament.data) {
    try {
      data = tournament.data.json();
    } catch (e) {
      data = { title: 'New Notification', body: tournament.data.text() };
    }
  }

  const options = {
    body: data.body || 'A new tournament occurred',
    icon: '/open_tdm.jpeg',
    badge: '/open_tdm.jpeg',
    vibrate: [100, 50, 100],
    data: { url: data.url || '/' }
  };

  tournament.waitUntil(
    self.registration.showNotification(data.title || 'Open TDM', options)
  );
});

self.addEventListener('notificationclick', function(tournament) {
  tournament.notification.close();
  const url = tournament.notification.data.url;
  
  tournament.waitUntil(
    clients.matchAll({ type: 'window' }).then(windowClients => {
      // Check if there is already a window/tab open with the target URL
      for (var i = 0; i < windowClients.length; i++) {
        var client = windowClients[i];
        if (client.url === url && 'focus' in client) {
          return client.focus();
        }
      }
      // If not, open a new window
      if (clients.openWindow) {
        return clients.openWindow(url);
      }
    })
  );
});
