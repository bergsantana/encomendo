// k6: Compras for the store with 500 active orders (carga-compras), as its
// owner: "A comprar" at 5 requests per second and "Receber itens" ("A
// receber") at 3 per second, for 3 minutes (ADR 0034 "Test tooling", the
// check ADR 0031 asked for).
//
// The two together are 8 requests per second, 480 a minute: the owner's
// `admin-read` ceiling is 600 a minute (ADR 0034), so one signed-in owner
// can't be driven faster than 10 per second without a 429. The requests go
// through the admin host of nginx, as the web admin's do.
import http from 'k6/http';
import { check, fail } from 'k6';
import { Counter } from 'k6/metrics';

const BASE = __ENV.TARGET || 'http://web:8080';
const HOST = 'admin.localhost';
const EMAIL = 'carga@encomendo.localhost';
const PASSWORD = 'carga-local-senha-1'; // seed.sql's user; a local throwaway stack only

const rateLimited = new Counter('rate_limited_429');

// TO_RECEIVE_RATE=0 leaves "Receber itens" out, to measure "A comprar" alone
// at the 5 per second ADR 0031 asked about.
const receiveRate = Number(__ENV.TO_RECEIVE_RATE || 3);
const duration = __ENV.DURATION || '3m';

const scenarios = {
  to_buy: {
    executor: 'constant-arrival-rate',
    exec: 'toBuy',
    rate: 5,
    timeUnit: '1s',
    duration,
    preAllocatedVUs: 10,
    maxVUs: 50,
  },
};
if (receiveRate > 0) {
  scenarios.to_receive = {
    executor: 'constant-arrival-rate',
    exec: 'toReceive',
    rate: receiveRate,
    timeUnit: '1s',
    duration,
    preAllocatedVUs: 10,
    maxVUs: 50,
  };
}

export const options = {
  scenarios,
  thresholds: {
    'http_req_duration{endpoint:to-buy}': ['p(95)<500'],
    ...(receiveRate > 0 ? { 'http_req_duration{endpoint:to-receive}': ['p(95)<500'] } : {}),
    http_req_failed: ['rate<0.001'],
    rate_limited_429: ['count==0'],
  },
};

// setup signs the owner in once: the access token lives 15 minutes, longer
// than the run.
export function setup() {
  const res = http.post(`${BASE}/auth/login`, JSON.stringify({ email: EMAIL, password: PASSWORD }), {
    headers: { Host: HOST, 'Content-Type': 'application/json' },
  });
  if (res.status !== 200) fail(`login answered ${res.status}: did seed.sql run?`);
  return { token: res.json('accessToken') };
}

function get(path, data, shape) {
  const res = http.get(`${BASE}/api/v1/admin/purchasing/${path}`, {
    headers: { Host: HOST, Authorization: `Bearer ${data.token}` },
    tags: { endpoint: path },
  });
  if (res.status === 429) rateLimited.add(1);
  check(res, {
    'status is 200': (r) => r.status === 200,
    [`${path} answers what the seed holds`]: (r) => r.status === 200 && shape(r.json()),
  });
}

// The seed's 500 orders fit the 500-order read of "A comprar" exactly, so
// the answer must not say it was cut short.
export function toBuy(data) {
  get('to-buy', data, (body) => body.truncated !== true && body.suppliers.length > 0);
}

export function toReceive(data) {
  get('to-receive', data, (body) => body.groups.length > 0);
}
