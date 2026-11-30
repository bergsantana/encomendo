// k6: store page reads at 100 requests per second for 5 minutes, spread over
// the 50 stores of seed.sql (docs/operations/load-test.md, ADR 0034 "Test
// tooling").
//
// Every request is one of the four public reads a visitor makes, sent to the
// web container's nginx with the store's host (carga-001.localhost ...), the
// way a browser reaches it. Each request carries an X-Forwarded-For with an
// address from a public range. The local stack trusts its private-range
// proxies (ADR 0021), so the API takes that address as the client and the
// per-IP `store-page` limit (600 per 10 minutes) stays on and is measured. A
// pool of 5000 addresses keeps each one well under it: 30000 requests, about
// 6 per address.
import http from 'k6/http';
import { check } from 'k6';
import { Counter } from 'k6/metrics';

const BASE = __ENV.TARGET || 'http://web:8080';
const STORES = 50;
const KITS = 6;

const rateLimited = new Counter('rate_limited_429');

export const options = {
  scenarios: {
    store_reads: {
      executor: 'constant-arrival-rate',
      rate: 100,
      timeUnit: '1s',
      duration: __ENV.DURATION || '5m',
      preAllocatedVUs: 100,
      maxVUs: 400,
    },
  },
  thresholds: {
    http_req_duration: ['p(95)<300'],
    http_req_failed: ['rate<0.001'],
    rate_limited_429: ['count==0'],
  },
};

// kitId is seed.sql's uid(4, store, kit): kind 4, then the store and the kit
// as 6 hex digits each.
function kitId(store, kit) {
  const hex = (n, w) => n.toString(16).padStart(w, '0');
  return `01a20ada-0004-7000-8000-${hex(store, 6)}${hex(kit, 6)}`;
}

// Public IPv4 blocks of Brazilian carriers and clouds, never a private,
// loopback or link-local range.
const BLOCKS = [[177, 12], [179, 98], [187, 34], [189, 40], [200, 17], [201, 76], [138, 59], [191, 252]];

function clientAddress() {
  const [a, b] = BLOCKS[Math.floor(Math.random() * BLOCKS.length)];
  const pool = Math.floor(Math.random() * 625); // 8 x 625 = 5000 addresses
  return `${a}.${b}.${1 + Math.floor(pool / 25)}.${1 + (pool % 25) * 10}`;
}

function pick() {
  const r = Math.random();
  if (r < 0.6) return ['page', '/api/v1/store/page'];
  if (r < 0.85) return ['catalog', '/api/v1/store/catalog'];
  if (r < 0.95) return ['kit', null];
  return ['head', '/api/v1/store/head'];
}

export default function () {
  const store = 1 + Math.floor(Math.random() * STORES);
  const [name, path] = pick();
  const url = BASE + (path || `/api/v1/store/kits/${kitId(store, 1 + Math.floor(Math.random() * KITS))}`);
  const res = http.get(url, {
    headers: {
      Host: `carga-${String(store).padStart(3, '0')}.localhost`,
      'X-Forwarded-For': clientAddress(),
    },
    tags: { read: name },
  });
  if (res.status === 429) rateLimited.add(1);
  check(res, { 'status is 200': (r) => r.status === 200 });
}
