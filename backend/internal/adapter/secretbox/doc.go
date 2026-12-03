// Package secretbox seals small secrets at rest with AES-256-GCM from the
// standard library: a store's Asaas key (ADR 0039 section 11) and, in
// milestone 9, the Melhor Envio tokens (ADR 0038), each use with a key of
// its own. It implements app/charge.KeyVault, but it knows nothing of
// payments, so any context's port can take it.
//
// What it guarantees:
//   - A ciphertext is nonce || sealed, with a fresh random nonce each time.
//     The id of the key that sealed it and a bind chosen by the caller are
//     authenticated with it, so changing a stored key id makes Open fail
//     instead of trying keys, and a ciphertext copied to another owner's
//     row (another store's account) fails to open with that owner's bind.
//     Each context chooses its own bind: charge uses the tenant id bytes
//     followed by the payment account id bytes; milestone 9 will bind its
//     Melhor Envio tokens to its own owner.
//   - Keys come from configuration as a map of key id to 32 bytes, with one
//     current id that seals. Open uses the key the caller names, so a key
//     that was rotated out still opens what it sealed until it is removed.
//   - A tampered, truncated or foreign ciphertext, and an unknown key id,
//     are an error and never partial plaintext.
//   - It never prints a key: Box's String and GoString show the key ids
//     only, and no error text carries key bytes or plaintext.
package secretbox
