// Shared helpers for the k6 scripts. Sign-in is limited to 20 a minute per address (AuthRatePerMinute), so setup() signs in a
// small pool of accounts slowly and every virtual user reuses one of the tokens. Run the API under test with JWT_ACCESS_MINUTES=120
// (the limit is 15 in production, so a staging copy needs it set) or the tokens expire during a long run.
import http from 'k6/http'
import { sleep } from 'k6'
import { SharedArray } from 'k6/data'

export const BASE = __ENV.BASE_URL || 'http://localhost:8080'
const PASSWORD = __ENV.LOAD_PASSWORD // printed once by backend/cmd/loadseed
const POOL = parseInt(__ENV.TOKEN_POOL || '30', 10)

const accounts = new SharedArray('accounts', () =>
  open('./accounts.csv').trim().split('\n').slice(1).map((l) => {
    const [email, role, id] = l.split(',')
    return { email, role, id }
  }))

export function signInPool() {
  if (!PASSWORD) throw new Error('set LOAD_PASSWORD to the password loadseed printed')
  const pool = []
  for (let i = 0; i < Math.min(POOL, accounts.length); i++) {
    const a = accounts[i]
    const res = http.post(`${BASE}/api/auth/login`, JSON.stringify({ email: a.email, password: PASSWORD }), { headers: { 'Content-Type': 'application/json' } })
    if (res.status === 200) pool.push({ token: res.json('token'), role: a.role, id: a.id })
    sleep(3.2) // stays under 20 sign-ins a minute
  }
  if (pool.length === 0) throw new Error('no account could sign in')
  return pool
}

export function pick(pool) {
  return pool[Math.floor(Math.random() * pool.length)]
}

export function get(path, s, tag) {
  return http.get(`${BASE}${path}`, { headers: s ? { Authorization: `Bearer ${s.token}` } : {}, tags: { name: tag || path } })
}
