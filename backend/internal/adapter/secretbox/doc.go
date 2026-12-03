// Package secretbox seals small secrets at rest with AES-256-GCM from the
// standard library: a store's Asaas key (ADR 0039 section 11) and, in
// milestone 9, the Melhor Envio tokens (ADR 0038), each use with a key of
// its own. It implements app/charge.KeyVault, but it knows nothing of
// payments, so any context's port can take it.
//
// What it guarantees:
//   - A ciphertext is nonce || sealed, with a fresh random nonce each time,
//     and the id of the key that sealed it is bound into the authentication,
//     so changing a stored key id makes Open fail instead of trying keys.
//   - Keys come from configuration as a map of key id to 32 bytes, with one
//     current id that seals. Open uses the key the caller names, so a key
//     that was rotated out still opens what it sealed until it is removed.
//   - A tampered, truncated or foreign ciphertext, and an unknown key id,
//     are an error and never partial plaintext.
//   - It never prints a key: Box's String and GoString show the key ids
//     only, and no error text carries key bytes or plaintext.
package secretbox
