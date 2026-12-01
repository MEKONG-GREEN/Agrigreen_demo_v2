package keycloak

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/accounts/port"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/authz"
)

// newRealms: realm chính có mọi vai do module quản lý; realm htx chỉ có vai HTX (như htx-realm.json).
func newRealms() (*Realms, *Memory, *Memory) {
	main, htx := NewMemory(), NewMemory(append([]string{"offline_access"}, authz.HTXRealmRoles...)...)
	return &Realms{Main: main, HTX: htx}, main, htx
}

func has(m *Memory, id uuid.UUID) bool {
	_, err := m.GetUser(context.Background(), id)
	return err == nil
}

// #335: tài khoản chỉ có vai HTX tạo ở realm htx; tài khoản có vai khác (kể cả vai HTX kèm vai KN) ở realm chính.
func TestRealmsCreateByRoles_NDC335(t *testing.T) {
	ctx := context.Background()
	r, main, htx := newRealms()
	tid := uuid.New()
	for i, c := range []struct {
		roles []string
		htx   bool
	}{
		{[]string{port.RoleFarmer}, true},
		{[]string{"coop_manager"}, true},
		{[]string{"coop_manager", port.RoleFarmer}, true},
		{[]string{"kn_officer"}, false},
		{[]string{"coop_manager", "kn_officer"}, false},
		{nil, false},
	} {
		id, err := r.CreateUser(ctx, port.NewUser{Username: "u" + uuid.NewString(), TenantID: tid, Roles: c.roles})
		if err != nil {
			t.Fatal(err)
		}
		if has(htx, id) != c.htx || has(main, id) == c.htx {
			t.Errorf("ca %d vai %v: realm htx=%v chính=%v, mong htx=%v", i, c.roles, has(htx, id), has(main, id), c.htx)
		}
		if err := r.AddRealmRoles(ctx, id, c.roles); err != nil {
			t.Errorf("ca %d: gán vai %v: %v", i, c.roles, err)
		}
	}
}

// Thao tác theo id đi vào đúng realm giữ tài khoản; realm còn lại không bị đụng.
func TestRealmsRouteByID_NDC335(t *testing.T) {
	ctx := context.Background()
	r, main, htx := newRealms()
	tid := uuid.New()
	farmer := htx.Seed(port.NewUser{Username: "0912000001", TenantID: tid}, true, port.RoleFarmer)
	officer := main.Seed(port.NewUser{Username: "can-bo", Email: "cb@vi-du.vn", TenantID: tid}, true, "kn_officer")

	for _, id := range []uuid.UUID{farmer, officer} {
		if err := r.SetEnabled(ctx, id, false); err != nil {
			t.Fatal(err)
		}
		if u, err := r.GetUser(ctx, id); err != nil || u.Enabled {
			t.Fatalf("khóa %s: %+v %v", id, u.Enabled, err)
		}
	}
	if u, _ := htx.GetUser(ctx, farmer); u.Enabled {
		t.Error("khóa nông dân phải tắt tài khoản ở realm htx")
	}
	if u, _ := main.GetUser(ctx, officer); u.Enabled {
		t.Error("khóa cán bộ KN phải tắt tài khoản ở realm chính")
	}
	for _, id := range []uuid.UUID{farmer, officer} {
		if err := r.SetEnabled(ctx, id, true); err != nil {
			t.Fatal(err)
		}
	}
	if u, _ := htx.GetUser(ctx, farmer); !u.Enabled {
		t.Error("mở khóa nông dân phải bật tài khoản ở realm htx")
	}
	if roles, err := r.RealmRoles(ctx, farmer); err != nil || !slices.Equal(roles, []string{port.RoleFarmer}) {
		t.Errorf("vai nông dân: %v %v", roles, err)
	}
	// Vai ngoài hệ HTX không có trong realm htx: tài khoản không đổi realm.
	if err := r.AddRealmRoles(ctx, farmer, []string{"kn_officer"}); !errors.Is(err, port.ErrRoleNotFound) {
		t.Errorf("gán kn_officer cho tài khoản realm htx: %v, mong ErrRoleNotFound", err)
	}
	// Kích hoạt: liên kết và email hành động phát ở realm giữ tài khoản.
	grant := uuid.New()
	if _, err := r.ActionLink(ctx, farmer, grant, []string{port.ActionUpdatePassword}, time.Hour); err != nil {
		t.Fatal(err)
	}
	if l := htx.Links(); len(l) != 1 || l[0].UserID != farmer || l[0].GrantID != grant || len(main.Links()) != 0 {
		t.Errorf("liên kết kích hoạt: htx=%v chính=%v", l, main.Links())
	}
	if err := r.ExecuteActionsEmail(ctx, officer, []string{port.ActionUpdatePassword}, time.Hour); err != nil {
		t.Fatal(err)
	}
	if len(main.Sent()) != 1 || len(htx.Sent()) != 0 {
		t.Errorf("email hành động: chính=%d htx=%d", len(main.Sent()), len(htx.Sent()))
	}
	// Khóa do đăng nhập sai đọc ở đúng realm (realm khác không trả 404 mà trả "không khóa").
	htx.LockByBruteForce(farmer)
	if st, err := r.LoginLockStatus(ctx, farmer); err != nil || !st.Locked {
		t.Errorf("khóa đăng nhập sai của nông dân: %+v %v", st, err)
	}
	if err := r.Logout(ctx, farmer); err != nil || htx.Logouts(farmer) != 1 || main.Logouts(farmer) != 0 {
		t.Errorf("thu hồi phiên: %v htx=%d", err, htx.Logouts(farmer))
	}
	// Không có ở realm nào → ErrUserNotFound.
	if err := r.SetEnabled(ctx, uuid.New(), true); !errors.Is(err, port.ErrUserNotFound) {
		t.Errorf("người dùng không có: %v", err)
	}
}

// #336: realm htx lỗi (khác không có người dùng) không kéo theo lỗi tài khoản realm chính; người dùng không ở realm
// chính nhận lỗi gốc của realm htx, không phải ErrUserNotFound.
func TestRealmsHTXDownFallsBackToMain_NDC336(t *testing.T) {
	ctx := context.Background()
	r, main, htx := newRealms()
	tid := uuid.New()
	farmer := htx.Seed(port.NewUser{Username: "0912000002", TenantID: tid}, true, port.RoleFarmer)
	officer := main.Seed(port.NewUser{Username: "can-bo-2", Email: "cb2@vi-du.vn", TenantID: tid}, true, "kn_officer")
	htx.Fail("GetUser", port.ErrUnavailable)

	if u, err := r.GetUser(ctx, officer); err != nil || u.ID != officer {
		t.Fatalf("đọc cán bộ realm chính khi realm htx lỗi: %+v %v", u.ID, err)
	}
	if err := r.SetEnabled(ctx, officer, false); err != nil {
		t.Fatalf("khóa cán bộ realm chính khi realm htx lỗi: %v", err)
	}
	if u, _ := main.GetUser(ctx, officer); u.Enabled {
		t.Error("khóa cán bộ phải tắt tài khoản ở realm chính")
	}
	if roles, err := r.RealmRoles(ctx, officer); err != nil || !slices.Equal(roles, []string{"kn_officer"}) {
		t.Errorf("vai cán bộ khi realm htx lỗi: %v %v", roles, err)
	}
	for _, id := range []uuid.UUID{farmer, uuid.New()} {
		if _, err := r.GetUser(ctx, id); !errors.Is(err, port.ErrUnavailable) || errors.Is(err, port.ErrUserNotFound) {
			t.Errorf("đọc %s khi realm htx lỗi: %v, mong lỗi gốc ErrUnavailable", id, err)
		}
		if err := r.SetEnabled(ctx, id, false); !errors.Is(err, port.ErrUnavailable) || errors.Is(err, port.ErrUserNotFound) {
			t.Errorf("khóa %s khi realm htx lỗi: %v, mong lỗi gốc ErrUnavailable", id, err)
		}
	}
	htx.Fail("GetUser", nil)
	if u, _ := htx.GetUser(ctx, farmer); !u.Enabled {
		t.Error("realm htx lỗi thì không được đổi tài khoản realm htx")
	}
}

// Tìm: realm htx rồi realm chính, First/Max liền mạch qua hai realm (kể cả trang bắt đầu sau hết người ở htx).
func TestRealmsFindPagesAcrossRealms_NDC335(t *testing.T) {
	ctx := context.Background()
	r, main, htx := newRealms()
	tid := uuid.New()
	var want []uuid.UUID
	for i := range 3 {
		want = append(want, htx.Seed(port.NewUser{Username: "h" + string(rune('a'+i)), TenantID: tid}, true, "coop_manager"))
	}
	for i := range 4 {
		want = append(want, main.Seed(port.NewUser{Username: "m" + string(rune('a'+i)), TenantID: tid}, true, "kn_officer"))
	}
	main.Seed(port.NewUser{Username: "khac", TenantID: uuid.New()}, true, "kn_officer")
	attrs := map[string]string{port.AttrTenantID: tid.String()}
	for _, size := range []int{1, 2, 3, 5, 100} {
		var got []uuid.UUID
		for off := 0; ; {
			page, err := r.FindUsers(ctx, port.Query{Attributes: attrs, First: off, Max: size})
			if err != nil {
				t.Fatal(err)
			}
			for _, u := range page {
				got = append(got, u.ID)
			}
			off += len(page)
			if len(page) < size {
				break
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("trang %d: %d người, mong %d theo thứ tự htx rồi chính", size, len(got), len(want))
		}
	}
	if page, _ := r.FindUsers(ctx, port.Query{Attributes: attrs, First: 5, Max: 10}); len(page) != 2 || page[0].ID != want[5] {
		t.Errorf("First=5 (đã qua hết realm htx): %d người", len(page))
	}
	// Kiểm trùng tên đăng nhập phủ cả hai realm.
	for _, name := range []string{"ha", "ma"} {
		if found, _ := r.FindUsers(ctx, port.Query{Username: name, Max: 1}); len(found) != 1 {
			t.Errorf("tìm %s: %d", name, len(found))
		}
	}
}

func TestHTXConfigFromEnv_NDC335(t *testing.T) {
	main := Config{BaseURL: "http://keycloak:8080", Realm: "agrigreen", Timeout: 5 * time.Second, LockoutWait: time.Minute}
	t.Setenv("AG_KC_HTX_REALM", "")
	if _, ok, err := HTXConfigFromEnv(main); ok || err != nil {
		t.Fatalf("không đặt → một realm: %v %v", ok, err)
	}
	t.Setenv("AG_KC_HTX_REALM", "htx")
	t.Setenv("AG_KC_HTX_CLIENT_ID", "agrigreen-htx-accounts")
	t.Setenv("AG_KC_HTX_CLIENT_SECRET", "")
	if _, _, err := HTXConfigFromEnv(main); err == nil {
		t.Fatal("thiếu secret phải lỗi")
	}
	t.Setenv("AG_KC_HTX_CLIENT_SECRET", "x")
	t.Setenv("AG_KC_HTX_ACTIONS_CLIENT_ID", "htx-web")
	t.Setenv("AG_KC_HTX_ACTION_LINK_URL", "http://keycloak:8080/realms/htx/action-links")
	cfg, ok, err := HTXConfigFromEnv(main)
	if !ok || err != nil || cfg.BaseURL != main.BaseURL || cfg.Realm != "htx" || cfg.ActionsClientID != "htx-web" ||
		cfg.ActionLinkURL == "" || cfg.Timeout != main.Timeout || cfg.LockoutWait != main.LockoutWait {
		t.Fatalf("cấu hình realm htx: %v %v %+v", ok, err, cfg.Realm)
	}
	t.Setenv("AG_KC_HTX_REALM", "agrigreen")
	if _, _, err := HTXConfigFromEnv(main); err == nil {
		t.Fatal("realm htx trùng realm chính phải lỗi")
	}
}
