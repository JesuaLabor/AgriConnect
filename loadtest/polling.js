// What phones and open tabs do all day without anyone touching them: the bell, the unread badges and the chat list on a timer.
// This is the load Phase 2 (server-sent events) is meant to remove, so keep this script to compare before and after.
import { check, sleep } from 'k6'
import { signInPool, pick, get } from './lib.js'

export const options = {
  scenarios: {
    idle_clients: { executor: 'constant-vus', vus: parseInt(__ENV.VUS || '50', 10), duration: __ENV.DURATION || '4m' },
  },
  thresholds: { http_req_failed: ['rate<0.01'], http_req_duration: ['p(95)<300'] },
  setupTimeout: '10m',
}

export function setup() { return signInPool() }

export default function (pool) {
  const s = pick(pool)
  // a client that opened the app a moment ago, then idles: 15 s bell, 30 s unread, 15 s conversations (same as the apps)
  for (let t = 0; t < 4; t++) {
    check(get('/api/notifications/unread-count', s), { unread: (r) => r.status === 200 })
    check(get('/api/chat/unread-count', s), { chatUnread: (r) => r.status === 200 })
    check(get('/api/chat/conversations', s), { conversations: (r) => r.status === 200 })
    sleep(15)
  }
}
