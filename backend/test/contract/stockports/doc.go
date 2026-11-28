// Package stockports holds the contract suite of app/order's StockReserver
// port (ADR 0032): the fake in app/order/fake runs it in make test, and the
// inproc adapter over app/inventory and Postgres runs it in make
// test-integration (step 6.11).
package stockports
