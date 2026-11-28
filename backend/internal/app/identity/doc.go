// Package identity holds the staff session use cases: sign-up, login,
// refresh, store switch and logout; password reset; and joining a store by
// invitation. It also exports Directory, the read-only user queries the
// tenancy context reaches through adapter/inproc.
//
// Rules it enforces:
//   - Every session-starting call returns the same AuthResult, with every
//     membership read in a scope of the user alone (ADR 0010).
//   - Refresh tokens rotate under their family's lock, with the 2-minute
//     retry window and reuse detection of ADR 0013. Only a refused token is
//     shared.ErrUnauthenticated; a store or dependency failure is returned
//     as it is, so the API answers 5xx and the apps stay signed in.
//   - argon2id runs outside every transaction. The transaction that creates
//     a session re-reads the password hash FOR SHARE and refuses when it
//     changed, so a password reset never misses a login in flight.
//   - Password reset never tells whether an account exists, counts wrong
//     codes atomically, and revokes every family of the account (ADR 0011).
//   - Accepting an invitation needs the account's password, or creates the
//     account; the link alone never logs anyone in.
//
// ClientService adds client sign-in (ADR 0033): an emailed code or Google,
// client sessions on refresh families of the client audience, and the
// client's own account. Its rules:
//   - Asking for a code reads no account and answers alike for every valid
//     email; the account is created on the first right code, once.
//   - Wrong codes count per code (5), per email and client IP (10 a day) and
//     per email from any IP (50 a day), so one IP can't lock the owner out.
//   - A Google email links to an existing account without a code only when
//     Google vouches for it; otherwise a code and a single-use googleLink,
//     bound to the Google account and the email, finish the linking.
//   - Every refresh, rotation and logout names its audience and checks the
//     family's before any write: a client token never moves a staff
//     session, and the reverse.
package identity
