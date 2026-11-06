// Marketplace browsing: the read traffic that makes up most of a day. Public pages without a token, the rest signed in.
//   docker run --rm -i --network host -v "$PWD/loadtest:/lt" -w /lt -e BASE_URL=... -e LOAD_PASSWORD=... grafana/k6 run browse.js
import { check, sleep } from 'k6'
import { signInPool, pick, get } from './lib.js'

export const options = {
  scenarios: {
    browse: { executor: 'ramping-vus', startVUs: 1, stages: JSON.parse(__ENV.STAGES || '[{"duration":"1m","target":20},{"duration":"3m","target":20},{"duration":"30s","target":0}]') },
  },
  thresholds: { http_req_failed: ['rate<0.01'], http_req_duration: ['p(95)<300'] },
  setupTimeout: '10m',
}

export function setup() { return signInPool() }

export default function (pool) {
  const s = pick(pool)
  const pages = [
    ['/api/produce/listings?limit=20', null],
    ['/api/supply/products?limit=20', s],
    ['/api/market-prices/?cropName=Tomato', null],
    ['/api/community/posts?limit=20', s],
    ['/api/programs', s],
  ]
  for (const [path, who] of pages) {
    const r = get(path, who)
    check(r, { [`${path.split('?')[0]} 200`]: (x) => x.status === 200 })
    sleep(1 + Math.random() * 2)
  }
}
