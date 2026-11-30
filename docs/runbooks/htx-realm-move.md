# Chuyển tài khoản HTX sang realm `htx` (#323, ADR-0061 bổ sung 30/11)

Người dùng App HTX (`coop_manager`, `farmer`) chuyển từ realm `agrigreen` sang realm `htx` (`deploy/compose/keycloak/htx-realm.json`). Công cụ: `scripts/htx-realm-move/htx-realm-move.sh` (sh, curl, jq).

**Không chạy `apply` hay `rollback` trên môi trường thật khi người dùng chưa xác nhận.** Hai bước này đòi `AG_HTX_MOVE_CONFIRM=yes`.

## Giữ gì

- **`sub` giữ nguyên.** Id người dùng Keycloak là `sub` của token. `partialImport` giữ id có sẵn trong bản export. Dữ liệu nền tảng gắn `sub` giữ nguyên, không phải sửa DB: `pf_accounts.account`, liên kết nông dân, sổ, vết kiểm toán.
- **Mật khẩu và TOTP giữ nguyên.** Đầu vào là bản `kc.sh export`, có băm mật khẩu và credential OTP.
- **Thuộc tính giữ nguyên:** `tenant_id`, `org_ref`, `phone_number`. Realm `htx` khai các thuộc tính này trong hồ sơ người dùng nên token có cùng claim.
- **Vai:** chỉ giữ `coop_manager`/`farmer`. Realm `htx` tự gán vai mặc định `default-roles-htx`.

Id người dùng là khóa chính trên toàn instance Keycloak, nên một tài khoản không có mặt ở hai realm cùng lúc. Vì vậy `apply` **xóa ở `agrigreen` rồi nhập vào `htx`**. Phiên đang mở ở realm cũ mất, người dùng đăng nhập lại qua realm `htx`. `rollback` làm ngược lại từ `backup.json`, là bản gốc trích từ export.

## Ai không được chuyển

`plan` không chuyển các tài khoản sau mà ghi vào `conflicts.json` kèm lý do:

- tài khoản có thêm vai ngoài hệ HTX, vd `kn_officer`;
- tài khoản có vai client;
- tài khoản thuộc nhóm;
- tài khoản liên kết IdP ngoài.

Các tài khoản này xử lý tay: tách thành hai tài khoản, hoặc giữ ở `agrigreen`. Service account không bao giờ được chuyển.

## Điều kiện trước khi chạy thật

1. Bản có realm `htx` đã triển khai: realm đã nhập, `AG_OIDC_HTX_ISSUER` đặt cho api-platform và identity-vault.
2. pf/accounts quản lý tài khoản `coop_manager`/`farmer` ở realm `htx` (#335): api-platform và worker có `AG_KC_HTX_*` (mục "pf/accounts với realm htx" bên dưới). Thiếu bước này thì tạo, khóa, kích hoạt tài khoản HTX sau khi chuyển vẫn đi vào realm `agrigreen`.
3. App HTX và web `/htx` có bản build trỏ issuer realm `htx`:
   - htx-app: client `agrigreen-htx-app`, cùng tên với client cũ;
   - web: `NEXT_PUBLIC_OIDC_ISSUER=https://auth.<domain>/realms/htx`, `NEXT_PUBLIC_OIDC_CLIENT_ID=htx-web`, và `AG_HTX_WEB_PUBLIC_URL` cho Keycloak.
4. Người dùng xác nhận thời điểm. Báo trước cho HTX vì phiên đăng nhập cũ sẽ mất.

## pf/accounts với realm htx (#335)

pf/accounts dùng hai tài khoản dịch vụ Keycloak Admin REST trên cùng instance (`keycloak.Realms`):

- realm `htx`: tạo, khóa, mở, kích hoạt tài khoản chỉ có vai `coop_manager`/`farmer`;
- realm `agrigreen`: mọi tài khoản khác.

Thao tác theo id tra realm `htx` trước, không có thì dùng `agrigreen`. Vì vậy trước, trong và sau khi chuyển, pf/accounts luôn thao tác đúng nơi tài khoản đang ở. Tìm kiếm, danh sách và kiểm trùng phủ cả hai realm. Thêm vai ngoài hệ HTX cho tài khoản realm `htx` bị từ chối (`accounts.role_not_grantable`). Đổi realm chỉ qua công cụ này.

Biến môi trường của api-platform và worker, ngoài `AG_KC_*` sẵn có:

| Biến | Giá trị Compose | Ghi chú |
|---|---|---|
| `AG_KC_HTX_REALM` | `htx` | Không đặt thì dùng một realm như cũ. |
| `AG_KC_HTX_CLIENT_ID` | `agrigreen-htx-accounts` | Client dịch vụ của realm `htx`, có `manage-users`, `view-users`, `query-users`, `view-events`. |
| `AG_KC_HTX_CLIENT_SECRET` | từ `.env` | `scripts/gen-dev-secrets` sinh. Keycloak đọc cùng biến khi nhập realm. |
| `AG_KC_HTX_ACTIONS_CLIENT_ID` | `htx-web` | Client của email hành động và liên kết kích hoạt. |
| `AG_KC_HTX_ACTIONS_REDIRECT_URI`, `AG_KC_HTX_ACTION_LINK_URL` | không đặt | Tương ứng với `AG_KC_ACTIONS_REDIRECT_URI`, `AG_KC_ACTION_LINK_URL` của realm `htx`. |

Realm chỉ được nhập khi chưa có. Nếu realm `htx` đã nhập trước #335, phải thêm client `agrigreen-htx-accounts` trước khi đặt `AG_KC_HTX_*`. Nếu không, pf/accounts trả 503 vì không lấy được token realm `htx`. Cách thêm:

1. Chạy `scripts/gen-dev-secrets` để sinh `AG_KC_HTX_CLIENT_SECRET`.
2. Dùng `partialImport` vào realm `htx`, với client và service account lấy từ `deploy/compose/keycloak/htx-realm.json`. Thay `${AG_KC_HTX_CLIENT_SECRET}` bằng giá trị trong `.env`. Không ghi giá trị này vào tệp nào được commit.

CI kiểm với Keycloak thật ở job `compose-smoke`, bước "pf/accounts quản lý tài khoản HTX ở realm htx". Admin API liệt kê, đọc, khóa và mở tài khoản ở cả hai realm, và ghi đúng realm.

## Các bước

```sh
# 1) Xuất realm nguồn có người dùng. Keycloak dùng PostgreSQL; chạy trong cửa sổ bảo trì. Bản export chứa băm mật khẩu: giữ kín.
docker compose ... run --rm keycloak export --realm agrigreen --users realm_file --file /tmp/agrigreen-export.json

# 2) Lập kế hoạch: không ghi gì vào Keycloak. Đọc lại số lượng và conflicts.json.
sh scripts/htx-realm-move/htx-realm-move.sh plan ./htx-move agrigreen-export.json

# 3) Chuyển, sau khi người dùng xác nhận. KC_TOKEN là token quản trị có manage-users, manage-realm ở cả hai realm.
#    Token admin-cli của realm master chỉ sống 60 giây; danh sách dài thì dùng client quản trị có hạn token dài hơn.
export KC_URL=https://auth.<domain> KC_TOKEN=...
AG_HTX_MOVE_CONFIRM=yes sh scripts/htx-realm-move/htx-realm-move.sh apply ./htx-move

# 4) Đối chiếu, chạy lại được bất cứ lúc nào: realm htx có đủ id, tên, vai; realm agrigreen không còn.
sh scripts/htx-realm-move/htx-realm-move.sh verify ./htx-move

# Quay lui: xóa ở realm htx, nhập lại bản gốc vào realm agrigreen, cùng id và mật khẩu.
AG_HTX_MOVE_CONFIRM=yes sh scripts/htx-realm-move/htx-realm-move.sh rollback ./htx-move
```

`apply` dừng trong hai trường hợp:

- realm `htx` đã có một id nào trong manifest;
- realm `agrigreen` không khớp manifest. Khi đó export lại rồi `plan` lại.

Nếu `apply` hỏng giữa chừng, chạy `rollback`. Lệnh này chạy lại được: bỏ qua người đã có ở `agrigreen`, chấp nhận người đã vắng ở `htx`.

Mã thoát khác 0 nghĩa là số lượng không khớp, hoặc bước ghi bị chặn. Xong việc thì xóa thư mục kế hoạch và bản export.

## Diễn tập

CI chạy diễn tập mỗi lần, ở job `compose-smoke`, bước "Realm htx". Keycloak thật, dữ liệu mẫu ở dạng bản export:

- Dữ liệu mẫu: 3 quản lý HTX, 4 nông dân, 2 người có thêm vai KN, 1 cán bộ KN.
- `plan` cho ra 7 người chuyển và 2 người ở `conflicts.json`.
- Chạy `apply` khi chưa có `AG_HTX_MOVE_CONFIRM` thì bị chặn.
- Sau `apply` và `verify`, kết quả khớp 7/7:
  - đăng nhập realm `agrigreen` hỏng;
  - đăng nhập realm `htx` bằng mật khẩu cũ thành công, cùng `sub`;
  - `GET /v1/me` trả đúng `actor_ref` và chỉ vai `farmer`;
  - API ngoài nhóm HTX trả 403, Admin API trả 401.
- Sau `rollback`, tài khoản về `agrigreen` với cùng `sub`; realm `htx` không còn tài khoản nào.

Diễn tập trên Keycloak dev, không đụng môi trường thật.
