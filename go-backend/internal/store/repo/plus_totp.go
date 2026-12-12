package repo

import (
	"errors"
	"go-backend/internal/store/model"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// All mutations compare the authenticated snapshot, including the last used
// counter. SQL logging is disabled because comparisons include credentials.
const plusTOTPWhere = `id = ? AND created_time = ? AND status = 1 AND role_id = ? AND pwd = ? AND password_changed_at = ? AND plus_totp_secret = ? AND plus_totp_step = ? AND plus_recovery_codes = ?`

func (r *Repository) plusTOTPUpdate(u *User, values map[string]interface{}) (bool, error) {
	if r == nil || r.db == nil || u == nil || u.ID <= 0 {
		return false, errors.New("invalid TOTP account")
	}
	q := r.db.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)}).Model(&model.User{}).Where(plusTOTPWhere, u.ID, u.CreatedTime, u.RoleID, u.Pwd, u.PasswordChangedAt, u.PlusTOTPSecret, u.PlusTOTPStep, u.PlusRecoveryCodes).Updates(values)
	return q.RowsAffected == 1, q.Error
}
func (r *Repository) PlusConsumeTOTP(u *User, step int64) (bool, error) {
	if u == nil || u.PlusTOTPSecret == "" || step <= u.PlusTOTPStep {
		return false, errors.New("invalid counter")
	}
	return r.plusTOTPUpdate(u, map[string]interface{}{"plus_totp_step": step})
}
func (r *Repository) PlusSetTOTP(u *User, secret string, step, now int64, recovery string) (bool, error) {
	if u == nil || now <= u.PasswordChangedAt || (secret != "" && (u.PlusTOTPSecret != "" || step <= 0)) || (secret == "" && (u.PlusTOTPSecret == "" || step <= u.PlusTOTPStep)) {
		return false, errors.New("invalid TOTP change")
	}
	if secret == "" {
		step = 0
		recovery = ""
	}
	return r.plusTOTPUpdate(u, map[string]interface{}{"plus_totp_secret": secret, "plus_totp_step": step, "password_changed_at": now, "plus_recovery_codes": recovery})
}
func (r *Repository) PlusRehashLogin(u *User, hash string, now int64) (bool, error) {
	if u == nil || u.PlusTOTPSecret != "" || now <= u.PasswordChangedAt {
		return false, errors.New("invalid rehash")
	}
	return r.plusTOTPUpdate(u, map[string]interface{}{"pwd": hash, "password_changed_at": now})
}

// The exact snapshot comparison prevents parallel consumption and rotation.
func (r *Repository) PlusConsumeRecovery(u *User, remaining string) (bool, error) {
	if u == nil || u.PlusTOTPSecret == "" || u.PlusRecoveryCodes == "" || remaining == u.PlusRecoveryCodes {
		return false, errors.New("invalid recovery change")
	}
	return r.plusTOTPUpdate(u, map[string]interface{}{"plus_recovery_codes": remaining})
}
func (r *Repository) PlusResetRecovery(u *User, now int64) (bool, error) {
	if u == nil || u.PlusTOTPSecret == "" || u.PlusRecoveryCodes == "" || now <= u.PasswordChangedAt {
		return false, errors.New("invalid recovery reset")
	}
	return r.plusTOTPUpdate(u, map[string]interface{}{"plus_totp_secret": "", "plus_totp_step": 0, "plus_recovery_codes": "", "password_changed_at": now})
}
func (r *Repository) PlusRotateRecovery(u *User, step, now int64, recovery string) (bool, error) {
	if u == nil || u.PlusTOTPSecret == "" || step <= u.PlusTOTPStep || now <= u.PasswordChangedAt || recovery == "" {
		return false, errors.New("invalid recovery rotation")
	}
	return r.plusTOTPUpdate(u, map[string]interface{}{"plus_totp_step": step, "plus_recovery_codes": recovery, "password_changed_at": now})
}

// ReplaceLegacyPasswordHash swaps an unsalted MD5 password hash for a bcrypt
// one and changes nothing else, so sessions stay valid and TOTP state is not
// touched. The update is conditional on the old hash still being in place.
// ReplaceLegacyPasswordHash swaps an unsalted MD5 password for a bcrypt hash,
// but only if the stored hash is still the one the caller verified against
// (compare-and-set), so a concurrent password change is never overwritten.
// changedAt > 0 also moves the session cutoff, logging out tokens issued before
// the upgrade; the TOTP login path passes 0 because bumping the cutoff there
// would race the TOTP step counter.
func (r *Repository) ReplaceLegacyPasswordHash(u *User, hash string, changedAt int64) (bool, error) {
	if r == nil || r.db == nil || u == nil || u.ID <= 0 || hash == "" || hash == u.Pwd {
		return false, errors.New("invalid rehash")
	}
	updates := map[string]interface{}{"pwd": hash}
	if changedAt > 0 {
		updates["password_changed_at"] = changedAt
	}
	q := r.db.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)}).Model(&model.User{}).
		Where("id = ? AND pwd = ?", u.ID, u.Pwd).Updates(updates)
	return q.RowsAffected == 1, q.Error
}
