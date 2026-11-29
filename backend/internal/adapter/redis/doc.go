// Package redis is the Redis adapter: the client, the tenant-scoped cache,
// the access token denylist, the rate limiter and the sign-in code send
// limit over it, and the one-time tokens of Google sign-in.
//
// Redis is never the source of truth for data. A Redis outage degrades
// cached reads to Postgres and lets limited requests through (ADR 0021);
// it never fails a request that Postgres alone can answer. The two
// exceptions fail closed on purpose: a denylist that can't be read answers
// 503 (ADR 0013), and a one-time token that can't be stored or taken
// refuses the Google sign-in, so a nonce never serves twice (ADR 0033).
package redis
