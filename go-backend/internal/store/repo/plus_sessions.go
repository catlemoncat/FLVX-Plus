package repo

import (
	"errors"
	"go-backend/internal/store/model"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Compare-and-update prevents a stale session or concurrent password/role
// change from authorizing revocation. The existing auth cutoff is also used
// by WebSocket validation; no database migration is required.
const plusRevokeSessionWhere = `id = ? AND created_time = ? AND status = 1 AND role_id = ? AND pwd = ? AND password_changed_at = ? AND password_changed_at < ?`

func (r *Repository) PlusRevokeSessions(user *User, issuedAt, now int64) (bool, error) {
	if r == nil || r.db == nil || user == nil || user.ID <= 0 || issuedAt <= 0 || now < issuedAt {
		return false, errors.New("invalid session revocation")
	}
	result := r.db.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)}).Model(&model.User{}).Where(plusRevokeSessionWhere, user.ID, user.CreatedTime, user.RoleID, user.Pwd, user.PasswordChangedAt, issuedAt).UpdateColumn("password_changed_at", now)
	return result.RowsAffected == 1, result.Error
}
