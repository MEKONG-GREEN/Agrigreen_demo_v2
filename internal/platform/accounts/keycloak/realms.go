package keycloak

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/accounts/port"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/authz"
)

// RealmDirectory là phần chung của Client và Memory mà Realms cần ở mỗi realm.
type RealmDirectory interface {
	port.Directory
	port.ActionLinks
	port.PasswordSetter
	port.ProfileUpdater
	port.OTPAdmin
	port.SessionReader
	CountUsers(ctx context.Context, q port.Query) (int, error)
}

// Realms là Directory trên hai realm của cùng một instance Keycloak (#335, ADR-0061 bổ sung 30/11):
// HTX (realm htx) giữ tài khoản người dùng hệ HTX, Main (realm agrigreen) giữ tài khoản KN, MKG, quản trị lõi.
//
//   - Tạo: tài khoản chỉ có vai trong authz.HTXRealmRoles (NewUser.Roles) vào HTX, còn lại vào Main. Quy tắc này
//     trùng với bước plan của scripts/htx-realm-move.
//   - Thao tác theo id: id người dùng là duy nhất trên cả instance (htx-realm-move xóa ở realm cũ rồi mới nhập vào
//     realm mới), nên tài khoản chỉ ở một realm. Mỗi lần gọi đều tra realm HTX trước, không có thì dùng Main. Không
//     đệm kết quả tra, vì htx-realm-move có thể chuyển hoặc quay lui bất cứ lúc nào. Phải tra trước chứ không chờ
//     404: attack-detection và /events của realm khác trả kết quả rỗng chứ không 404. Realm HTX lỗi (sập, quá
//     hạn — khác ErrUserNotFound) thì tra realm chính: có thì dùng realm chính (id duy nhất trên instance nên không
//     nhầm tài khoản), không có thì trả lỗi gốc của realm HTX chứ không trả "không có người dùng" (#336).
//   - Tìm: kết quả HTX rồi tới Main. First/Max phân trang liền mạch qua hai realm.
type Realms struct {
	Main, HTX RealmDirectory
}

var (
	_ port.Directory      = (*Realms)(nil)
	_ port.ActionLinks    = (*Realms)(nil)
	_ port.PasswordSetter = (*Realms)(nil)
	_ port.ProfileUpdater = (*Realms)(nil)
	_ port.OTPAdmin       = (*Realms)(nil)
	_ port.SessionReader  = (*Realms)(nil)
)

// htxAccount: tài khoản có vai và mọi vai đều thuộc realm htx.
func htxAccount(roles []string) bool {
	return len(roles) > 0 && !slices.ContainsFunc(roles, func(r string) bool { return !slices.Contains(authz.HTXRealmRoles, r) })
}

// of trả realm đang giữ người dùng id.
func (r *Realms) of(ctx context.Context, id uuid.UUID) (RealmDirectory, error) {
	_, err := r.HTX.GetUser(ctx, id)
	switch {
	case err == nil:
		return r.HTX, nil
	case errors.Is(err, port.ErrUserNotFound):
		return r.Main, nil
	}
	if _, merr := r.Main.GetUser(ctx, id); merr == nil {
		return r.Main, nil
	}
	return nil, err
}

// CreateUser tạo ở realm htx khi NewUser.Roles chỉ gồm vai HTX, còn lại ở realm chính.
func (r *Realms) CreateUser(ctx context.Context, nu port.NewUser) (uuid.UUID, error) {
	if htxAccount(nu.Roles) {
		return r.HTX.CreateUser(ctx, nu)
	}
	return r.Main.CreateUser(ctx, nu)
}

// GetUser đọc ở realm htx, không có thì ở realm chính. Realm htx lỗi → người dùng ở realm chính nếu có, không thì
// lỗi gốc của realm htx.
func (r *Realms) GetUser(ctx context.Context, id uuid.UUID) (port.User, error) {
	u, err := r.HTX.GetUser(ctx, id)
	switch {
	case err == nil:
		return u, nil
	case errors.Is(err, port.ErrUserNotFound):
		return r.Main.GetUser(ctx, id)
	}
	if mu, merr := r.Main.GetUser(ctx, id); merr == nil {
		return mu, nil
	}
	return port.User{}, err
}

// FindUsers nối kết quả realm htx rồi realm chính. Vị trí First đếm liền qua hai realm: hết người ở realm htx thì
// tiếp tục ở realm chính sau đúng số người khớp q của realm htx (đếm bằng CountUsers khi trang không còn ai ở htx).
func (r *Realms) FindUsers(ctx context.Context, q port.Query) ([]port.User, error) {
	n := q.Max
	if n <= 0 {
		n = 100
	}
	hq := q
	hq.Max = n
	out, err := r.HTX.FindUsers(ctx, hq)
	if err != nil || len(out) >= n {
		return out, err
	}
	htxTotal := q.First + len(out)
	if len(out) == 0 && q.First > 0 {
		if htxTotal, err = r.HTX.CountUsers(ctx, q); err != nil {
			return nil, err
		}
	}
	mq := q
	mq.First, mq.Max = max(q.First-htxTotal, 0), n-len(out)
	rest, err := r.Main.FindUsers(ctx, mq)
	if err != nil {
		return nil, err
	}
	return append(out, rest...), nil
}

// DeleteUser thực hiện port.Directory.
func (r *Realms) DeleteUser(ctx context.Context, id uuid.UUID) error {
	d, err := r.of(ctx, id)
	if err != nil {
		return err
	}
	return d.DeleteUser(ctx, id)
}

// SetEnabled thực hiện port.Directory.
func (r *Realms) SetEnabled(ctx context.Context, id uuid.UUID, enabled bool) error {
	d, err := r.of(ctx, id)
	if err != nil {
		return err
	}
	return d.SetEnabled(ctx, id, enabled)
}

// SetOrgRef thực hiện port.Directory.
func (r *Realms) SetOrgRef(ctx context.Context, id uuid.UUID, org uuid.UUID) error {
	d, err := r.of(ctx, id)
	if err != nil {
		return err
	}
	return d.SetOrgRef(ctx, id, org)
}

// AddRequiredActions thực hiện port.Directory.
func (r *Realms) AddRequiredActions(ctx context.Context, id uuid.UUID, actions []string) error {
	d, err := r.of(ctx, id)
	if err != nil {
		return err
	}
	return d.AddRequiredActions(ctx, id, actions)
}

// RealmRoles thực hiện port.Directory.
func (r *Realms) RealmRoles(ctx context.Context, id uuid.UUID) ([]string, error) {
	d, err := r.of(ctx, id)
	if err != nil {
		return nil, err
	}
	return d.RealmRoles(ctx, id)
}

// AddRealmRoles thực hiện port.Directory. Vai không có ở realm của tài khoản (vd kn_officer cho tài khoản realm
// htx) → port.ErrRoleNotFound; tài khoản không đổi realm.
func (r *Realms) AddRealmRoles(ctx context.Context, id uuid.UUID, roles []string) error {
	d, err := r.of(ctx, id)
	if err != nil {
		return err
	}
	return d.AddRealmRoles(ctx, id, roles)
}

// RemoveRealmRoles thực hiện port.Directory.
func (r *Realms) RemoveRealmRoles(ctx context.Context, id uuid.UUID, roles []string) error {
	d, err := r.of(ctx, id)
	if err != nil {
		return err
	}
	return d.RemoveRealmRoles(ctx, id, roles)
}

// HasOTP thực hiện port.Directory.
func (r *Realms) HasOTP(ctx context.Context, id uuid.UUID) (bool, error) {
	d, err := r.of(ctx, id)
	if err != nil {
		return false, err
	}
	return d.HasOTP(ctx, id)
}

// ExecuteActionsEmail gửi bằng client hành động của realm giữ tài khoản.
func (r *Realms) ExecuteActionsEmail(ctx context.Context, id uuid.UUID, actions []string, lifespan time.Duration) error {
	d, err := r.of(ctx, id)
	if err != nil {
		return err
	}
	return d.ExecuteActionsEmail(ctx, id, actions, lifespan)
}

// Logout thực hiện port.Directory.
func (r *Realms) Logout(ctx context.Context, id uuid.UUID) error {
	d, err := r.of(ctx, id)
	if err != nil {
		return err
	}
	return d.Logout(ctx, id)
}

// BruteForceLocked thực hiện port.Directory.
func (r *Realms) BruteForceLocked(ctx context.Context, id uuid.UUID) (bool, error) {
	d, err := r.of(ctx, id)
	if err != nil {
		return false, err
	}
	return d.BruteForceLocked(ctx, id)
}

// LoginLockStatus thực hiện port.Directory.
func (r *Realms) LoginLockStatus(ctx context.Context, id uuid.UUID) (port.LoginLock, error) {
	d, err := r.of(ctx, id)
	if err != nil {
		return port.LoginLock{}, err
	}
	return d.LoginLockStatus(ctx, id)
}

// ClearBruteForce thực hiện port.Directory.
func (r *Realms) ClearBruteForce(ctx context.Context, id uuid.UUID) error {
	d, err := r.of(ctx, id)
	if err != nil {
		return err
	}
	return d.ClearBruteForce(ctx, id)
}

// ActionLink phát liên kết bằng phần mở rộng và client hành động của realm giữ tài khoản.
func (r *Realms) ActionLink(ctx context.Context, id, grantID uuid.UUID, actions []string, lifespan time.Duration) (string, error) {
	d, err := r.of(ctx, id)
	if err != nil {
		return "", err
	}
	return d.ActionLink(ctx, id, grantID, actions, lifespan)
}

// SetPassword thực hiện port.PasswordSetter.
func (r *Realms) SetPassword(ctx context.Context, id uuid.UUID, password string) error {
	d, err := r.of(ctx, id)
	if err != nil {
		return err
	}
	return d.SetPassword(ctx, id, password)
}

// UpdateProfile thực hiện port.ProfileUpdater.
func (r *Realms) UpdateProfile(ctx context.Context, id uuid.UUID, p port.ProfileUpdate) error {
	d, err := r.of(ctx, id)
	if err != nil {
		return err
	}
	return d.UpdateProfile(ctx, id, p)
}

// RemoveOTP thực hiện port.OTPAdmin.
func (r *Realms) RemoveOTP(ctx context.Context, id uuid.UUID) (int, error) {
	d, err := r.of(ctx, id)
	if err != nil {
		return 0, err
	}
	return d.RemoveOTP(ctx, id)
}

// UserSessions thực hiện port.SessionReader.
func (r *Realms) UserSessions(ctx context.Context, id uuid.UUID) ([]port.Session, error) {
	d, err := r.of(ctx, id)
	if err != nil {
		return nil, err
	}
	return d.UserSessions(ctx, id)
}

// LoginEvents thực hiện port.SessionReader.
func (r *Realms) LoginEvents(ctx context.Context, id uuid.UUID, max int) ([]port.LoginEvent, error) {
	d, err := r.of(ctx, id)
	if err != nil {
		return nil, err
	}
	return d.LoginEvents(ctx, id, max)
}
