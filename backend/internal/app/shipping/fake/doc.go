// Package fake holds the in-memory ports of app/shipping for use case tests
// and for the port contract suites (test/contract/shippingports): the
// repositories (Store), the Melhor Envio Provider, the Vault, the OAuth state
// store, the per-store budget and the staff access read. Each behaves like
// its real adapter where a use case can tell: it refuses calls outside a fake
// transaction, keeps stores apart, lets only the scopes the database lets
// reach a table, checks versions, undoes a failed transaction's writes, and
// never lets a token near an error text.
package fake
