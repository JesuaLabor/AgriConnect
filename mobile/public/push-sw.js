// Notifications on the phone (Web Push). Imported by the generated service worker. A push carries one generic line ("You have a new
// message.") and one of three fixed pages: nothing in it names a person, a message or an amount, and the page is checked here again.
const PAGES = ['/messages', '/produce/orders', '/supply/orders'];

self.addEventListener('push', (event) => {
  let data = {};
  try { data = event.data ? event.data.json() : {}; } catch (e) { data = {}; }
  const title = typeof data.title === 'string' && data.title ? data.title.slice(0, 60) : 'AgriConnect';
  const body = typeof data.body === 'string' ? data.body.slice(0, 120) : '';
  const url = PAGES.includes(data.url) ? data.url : '/dashboard';
  // A browser requires every push to show a notification.
  event.waitUntil(self.registration.showNotification(title, {
    body,
    tag: typeof data.tag === 'string' ? data.tag.slice(0, 30) : 'agriconnect',
    icon: '/icons/icon-192.png',
    badge: '/icons/icon-192.png',
    data: { url },
  }));
});

self.addEventListener('notificationclick', (event) => {
  event.notification.close();
  const url = (event.notification.data && event.notification.data.url) || '/dashboard';
  event.waitUntil(self.clients.matchAll({ type: 'window', includeUncontrolled: true }).then((list) => {
    for (const client of list) {
      if ('focus' in client) {
        if ('navigate' in client) client.navigate(url);
        return client.focus();
      }
    }
    return self.clients.openWindow(url);
  }));
});
