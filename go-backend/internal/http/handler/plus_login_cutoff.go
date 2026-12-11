package handler

import "time"

// plusCutoffGrace bounds how long a login may wait for the account's revocation
// cutoff (password_changed_at) to fall behind the wall clock. Password changes,
// TOTP changes, recovery resets and "revoke all sessions" all stamp the cutoff
// with time.Now(), and every JWT is only accepted while iat_ms > cutoff. A login
// that lands in the same millisecond as one of those writes (or on a clock with
// coarse resolution) would otherwise either be refused with a misleading TOTP
// error or mint a token the middleware immediately treats as revoked. Anything
// further ahead than the grace is clock skew or a restored backup and still
// fails closed.
const plusCutoffGrace = 500 * time.Millisecond

// plusLoginIssueTime returns the earliest token issuance time strictly after
// cutoffMs, waiting for the wall clock to reach it when the gap is within
// plusCutoffGrace. ok is false when the cutoff lies further in the future.
//
// now is a lower bound taken by the caller before the password check. bcrypt
// takes hundreds of milliseconds, and another session may have moved the
// cutoff meanwhile, so the comparison is made against the current clock: a
// stale now would wrongly report "account state changed" for an ordinary
// login that merely took long to verify.
func plusLoginIssueTime(now time.Time, cutoffMs int64) (issueAt time.Time, ok bool) {
	if current := time.Now(); current.After(now) {
		now = current
	}
	if now.UnixMilli() > cutoffMs {
		return now, true
	}
	earliest := time.UnixMilli(cutoffMs + 1)
	if earliest.Sub(now) > plusCutoffGrace {
		return now, false
	}
	for time.Now().Before(earliest) {
		time.Sleep(time.Millisecond)
	}
	return earliest, true
}
