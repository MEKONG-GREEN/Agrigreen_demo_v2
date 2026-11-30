# ADR-0061: Nền dùng chung cho App Khuyến nông, App HTX và các bên khác — định danh HTX theo MST, chia sẻ có cấp quyền, GIS chung

**Trạng thái:** Đã duyệt 29/11/2026 — người dùng: "Duyệt PA-A"; 4 câu mở đã quyết cùng ngày (mục "Người dùng đã quyết"); gói #315 NDC-ADR-0061. **Ngày:** 29/11/2026.
**Số ADR:** 0061 là số kế tiếp sau ADR-0060 trên `dev`; đã kiểm 29/11/2026 không nhánh `origin/*` nào dùng.
**Người quyết:** chủ sản phẩm (người dùng); Tech Lead xác nhận phần kỹ thuật.
**Thay một phần:** [ADR-0060](0060-kn-he-vat-ly-rieng-app-kn.md) (KN là hệ vật lý riêng) ở điểm "liên thông chỉ qua lớp tích hợp, chưa làm" — nay định nghĩa lớp đó. **Giữ nguyên và dùng lại:** [ADR-0052](0052-dong-so-huu-mkg-htx-neo-mst.md) (neo HTX theo MST, HTX tạm, nhận quyền), [ADR-0022](0022-public-api-ben-thu-ba.md)/[ADR-0023](0023-so-do-luong-su-dung-metering.md) (Public API, khóa API, sản phẩm dữ liệu, hạn mức, đo lường), `share_grant` (pf 000042), `pf/geo`, `pf/kref`.
**Căn cứ:** bản đề xuất đã duyệt (kn-handoff `ADR-DE-XUAT-0061-nen-dung-chung-20261129.md`).

## Bối cảnh

**Yêu cầu của người dùng (29/11/2026):**
1. App Khuyến nông và App HTX phục vụ hai nhóm người dùng khác nhau, là hai hệ riêng.
2. Có **một GIS dùng chung**.
3. Dữ liệu được phép dùng chung thì các hệ riêng **đưa xuống một nền DB dùng chung**.
4. Ví dụ: cán bộ KN lập một HTX trên hệ của mình, định danh bằng **mã số thuế (MST)**, để quản lý trước. Khi HTX đó vào App HTX và tạo tài khoản, hệ thống **đối chiếu MST**, ghép hai bản ghi và chia sẻ cho KN một số thông tin **đã thống nhất** mà App KN không có nguồn nhập.
5. Tương lai: bên khác (đơn vị nhà nước, doanh nghiệp, đối tác thương mại) cũng lên tài khoản và gọi các thông tin được phép, theo **cấp quyền** hoặc **quyền thương mại**.

**Hiện trạng đã kiểm (29/11):**
- Nền tảng `Agrigreen_demo_v2` (`dev` d2c58de7) **đã có gần đủ các khối** cho mô hình này:
  - **Neo HTX theo MST** (ADR-0052, `pf_coop.htx_anchor*`, migration `20261013091454`): HTX tạm do KN hoặc MKG lập, có MST hoặc mã tạm `TMP-…`; HTX thật **nhận quyền** khi MST đã xác minh và tài khoản HTX kích hoạt; trùng MST thì từ chối (409), không gộp ngầm.
  - **Cấp quyền chia sẻ** `share_grant` (pf 000042): sổ vòng đời đề xuất → duyệt → thu hồi, có `purpose_code`, `basis_ref` (căn cứ, ví dụ thỏa thuận HTX), bảng chiếu ở bên cấp và bên nhận; RLS nhánh `p_share`.
  - **GIS chung** `pf/geo`: ranh giới hành chính, thửa, ranh giới/vùng HTX, kho/Hub, đường, log GPS, lớp bản đồ gộp, chuẩn hóa cho TMS.
  - **Bên ngoài/thương mại:** `pf/apiclient` (khách hàng Public API, khóa API lưu băm, đăng ký sản phẩm dữ liệu + scope, gói hạn mức có phiên bản), `pf/metering` (sổ đo lường mỗi lời gọi, điểm kiểm soát xuất dữ liệu duy nhất, bảng kê theo tháng).
  - **Hợp đồng dữ liệu:** view `pf_*_pub` (danh mục `contracts/pubview`), sản phẩm dữ liệu `contracts/dataproduct`, feed tích hợp `contracts/integration`.
- APP_KN_v1.0 (`mekong/dev` 1d2cb49, 28/11) là hệ riêng:
  - HTX ở `dom_coop.cooperative` (có `tenant_id` + RLS), khóa `UNIQUE (tenant_id, code)`; **chưa có cột MST**.
  - Có **thửa và hình học riêng** (`geometry(MultiPolygon, 4326)` trong `dom_coop`), tức một GIS thứ hai.
  - Có `k_ref`, `vault`, Access riêng, trùng tên nhưng khác cấu trúc với nền tảng (báo cáo 15/11).
- Phiên dev-team 29/11 kết luận: không để hai hệ **cùng ghi** một bảng; mỗi dữ liệu dùng chung có **một chủ ghi**; bên khác đọc qua hợp đồng có cấp quyền.

## Quyết định

Tách ba lớp. **Nền dùng chung** là phần cốt lõi của nền tảng (không phải module KN hay HTX). App KN và App HTX là **hệ nghiệp vụ riêng**, mỗi hệ một nhóm người dùng, DB/schema riêng. Các hệ chỉ trao đổi qua nền dùng chung.

```
  App Khuyến nông (APP_KN)        App HTX (htx-app, web /htx)        Bên khác (tương lai)
  người dùng KN, schema riêng      người dùng HTX, module HTX         đối tác, cơ quan, DN
            │  đẩy dữ liệu được phép     │  đẩy dữ liệu được phép           │
            │  đọc theo cấp quyền         │  đọc theo cấp quyền               │ Public API (khóa, hạn mức)
            ▼                             ▼                                   ▼
  ┌──────────────────────── NỀN DÙNG CHUNG (nền tảng) ─────────────────────────────┐
  │ Sổ định danh: neo HTX theo MST (htx_anchor), tổ chức, đơn vị hành chính (k_ref)│
  │ GIS chung: pf/geo (ranh giới, thửa, vùng HTX, lớp bản đồ)                       │
  │ Cấp quyền: share_grant (mục đích, căn cứ, phạm vi trường, hạn, thu hồi)         │
  │ Hợp đồng đọc: view _pub / sản phẩm dữ liệu / sự kiện; Public API + metering     │
  └─────────────────────────────────────────────────────────────────────────────────┘
```

### 1. Một chủ ghi cho mỗi loại dữ liệu
| Dữ liệu | Chủ ghi | Bên đọc |
|---|---|---|
| Định danh HTX (MST, tên pháp lý, xã) | Nền dùng chung — sổ neo `htx_anchor`; KN/MKG ghi lúc lập HTX tạm, HTX ghi lúc nhận quyền | Mọi hệ, theo cấp quyền |
| Hồ sơ HTX do HTX tự khai (các trường "đã thống nhất" trong ví dụ) | App HTX (module HTX trên nền tảng) | KN và bên khác qua `share_grant` |
| Dữ liệu quản lý của KN về HTX (phân loại, theo dõi, báo cáo KN) | App KN | Chỉ KN; chia sẻ ra ngoài khi có cấp quyền ngược lại |
| Ranh giới hành chính, thửa, vùng HTX, lớp bản đồ | GIS chung `pf/geo` | Mọi hệ, theo cấp quyền; thửa ở mức thửa là dữ liệu cá nhân gián tiếp, không công khai |
| Danh tính người dùng | Keycloak của nền tảng, realm riêng cho từng nhóm người dùng | Mỗi hệ tự giữ vai và phạm vi nghiệp vụ của mình |

Không hệ nào ghi thẳng vào bảng của hệ khác. "Đưa xuống nền dùng chung" nghĩa là **gọi API/sự kiện của nền dùng chung**, không phải INSERT vào bảng dùng chung từ binary khác.

### 2. Luồng HTX: KN lập trước, HTX nhận quyền sau (dùng lại ADR-0052)
1. Cán bộ KN lập HTX trên App KN, nhập MST (hoặc để trống, dùng mã tạm). App KN gọi nền dùng chung tạo **neo tạm** (`created_by_kind = kn`) và lưu `anchor_id` vào bản ghi HTX của mình.
   - Trùng MST → nền trả 409 kèm `existing_anchor_id`; App KN **gắn vào neo đã có**, không tạo mới.
2. HTX tham gia App HTX, khai MST khi tạo tài khoản. Nền dùng chung đối chiếu MST → tìm thấy neo tạm → luồng **nhận quyền** của ADR-0052 (MST đã xác minh, một lần mỗi neo, bên thua 409).
3. Nền phát sự kiện `htx_anchor.claimed`. App KN nhận sự kiện: HTX chuyển trạng thái "Đã xác nhận".
4. Khi nhận quyền, HTX được hỏi và ký **thỏa thuận chia sẻ** (`agreement_ref`). Nền tạo `share_grant` từ HTX cho KN với `purpose_code = khuyen-nong`, `basis_ref = agreement_ref`, và **danh sách trường được chia sẻ** theo mẫu đã thống nhất.
5. App KN đọc các trường đó qua hợp đồng đọc (view `_pub`/API của nền), hiển thị dạng chỉ đọc kèm nguồn "do HTX khai". KN không sửa được các trường này.
6. HTX thu hồi cấp quyền → nền ngừng trả các trường đó cho KN ngay lần đọc kế tiếp; dữ liệu KN tự quản không bị ảnh hưởng.

### 3. GIS dùng chung
- `pf/geo` là GIS duy nhất cho ranh giới, thửa, vùng HTX và lớp bản đồ.
- Thửa của **HTX tạm** (chưa nhận quyền) do KN nhập **ở lại APP_KN** (quyết định 29/11). Khi HTX nhận quyền theo MST, APP_KN chuyển các thửa đó sang `pf/geo` một lần (gắn neo HTX, đối soát số thửa và diện tích trước–sau), rồi chỉ giữ tham chiếu và đọc hình học qua hợp đồng của `pf/geo`.
- Thửa của HTX đã nhận quyền: ghi và đọc ở `pf/geo`; App KN không giữ bản hình học thứ hai.
- Bản đồ của App KN và App HTX vẽ từ cùng lớp dữ liệu; phạm vi hiển thị do cấp quyền và vai quyết định.

### 4. Bên khác và quyền thương mại
- Bên ngoài lên tài khoản qua `pf/apiclient`: khóa API, sản phẩm dữ liệu + scope, gói hạn mức có phiên bản. Mọi lời gọi ghi sổ ở `pf/metering`, đây là điểm kiểm soát xuất dữ liệu duy nhất.
- Dữ liệu đồng sở hữu của HTX chỉ ra ngoài khi có **cả** cấp quyền của chủ dữ liệu (`share_grant` với căn cứ) **và** gói thương mại cho phép sản phẩm dữ liệu đó. Thiếu một trong hai → từ chối.
- Bên nhà nước (không thương mại) dùng cùng cơ chế, gói hạn mức miễn phí.

### 5. DB: chung cụm, tách schema, không cùng ghi
- App KN chạy trên **cùng cụm PostgreSQL** với nền tảng nhưng giữ schema riêng của mình.
- Các schema APP_KN trùng tên với nền tảng (`k_ref`, `vault`, và các vai DB trùng như `app_platform`) được **đổi tên bằng migration mới phía APP_KN** (ví dụ `kn_ref`, `kn_vault`). Không sửa migration đã áp dụng, không DROP.
- App KN chỉ đọc dữ liệu của nền qua view `_pub` bằng vai DB chỉ đọc riêng, hoặc qua API. Không có quyền ghi vào schema `pf_*`.
- Vault giữ riêng mỗi bên vì khác cách mã hóa. Dữ liệu cá nhân không đi qua nền dùng chung trừ khi hợp đồng ghi rõ và có cấp quyền.

## Các phương án đã xét

### PA-A: Nền dùng chung có chủ ghi rõ, chia sẻ qua cấp quyền (chọn)
| Tiêu chí | Đánh giá |
|---|---|
| Độ phức tạp | Trung bình — phần lõi đã có trên nền tảng; việc mới chủ yếu là bộ nối phía APP_KN |
| Chi phí | Thấp–trung bình: dùng lại `htx_anchor`, `share_grant`, `pf/geo`, `apiclient`, `metering` |
| Mở rộng | Tốt: thêm bên mới chỉ thêm tài khoản, cấp quyền, sản phẩm dữ liệu; không sửa App KN hay App HTX |
| Quen thuộc với nhóm | Cao: cùng mẫu sổ chỉ ghi thêm, RLS, view `_pub` đang dùng |

**Ưu:** một chủ ghi, không phá RLS; khớp ví dụ của người dùng; HTX kiểm soát được dữ liệu của mình; thương mại có sổ đo lường sẵn.
**Nhược:** App KN phải gọi qua mạng cho dữ liệu chung (độ trễ, xử lý khi nền không sẵn sàng); cần bộ nối và hàng đợi sự kiện.

### PA-B: Hai hệ cùng ghi vào một bảng dùng chung
| Tiêu chí | Đánh giá |
|---|---|
| Độ phức tạp | Thấp lúc đầu, rất cao về sau |
| Mở rộng | Kém |

**Ưu:** nhanh lúc đầu. **Nhược:** hai bên ghi đè nhau; `k_ref` hai bên khác cột và khác RLS; không rõ ai sai khi dữ liệu lệch; thêm bên thứ ba làm vấn đề nặng thêm. Dev-team 29/11 bác.

### PA-C: Hai hệ gọi trực tiếp nhau (điểm–điểm)
**Ưu:** không cần nền ở giữa. **Nhược:** mỗi cặp hệ một hợp đồng riêng (N² khi thêm bên); không có chỗ chung cho cấp quyền, đo lường thương mại, GIS chung.

### PA-D: Gộp APP_KN vào repo nền tảng thay `internal/kn`
**Ưu:** một mã nguồn. **Nhược:** viết lại phần lõi APP_KN (module Go, xác thực, migration runner), vài tuần; đứng UAT; không cần cho mục tiêu của người dùng.

## Đánh đổi chính
- **Độc lập của từng hệ ↔ nhất quán dữ liệu chung:** chọn độc lập về người dùng và nghiệp vụ, nhất quán ở định danh HTX và GIS. Chấp nhận dữ liệu chung đến App KN chậm vài giây qua sự kiện.
- **Tốc độ làm ↔ kiểm soát chia sẻ:** cấp quyền theo trường và căn cứ tốn công hơn chia sẻ cả bản ghi, nhưng là điều kiện để mở cho bên thương mại sau này.

## Hệ quả
- **Dễ hơn:** thêm bên mới; HTX đổi tài khoản không mất dữ liệu (dữ liệu neo vào MST, không vào tài khoản); một bản đồ chung.
- **Khó hơn:** App KN phải xử lý khi nền dùng chung không sẵn sàng (hàng đợi gửi lại, trạng thái "chờ đồng bộ"); cần kiểm thử liên hệ thống.
- **Phải xem lại:** danh mục trường chia sẻ khi BRD hoặc thỏa thuận đổi; gộp hai neo cùng một HTX (ADR-0052 để mở); tách tài khoản KN khỏi tenant lưu ký.

## Người dùng đã quyết (29/11/2026)
1. **Danh mục trường HTX chia sẻ cho KN:** Claude lập bản nháp từ hồ sơ HTX hiện có trên nền tảng và BRD 2.0; người dùng duyệt trước khi code.
2. **Thửa KN nhập cho HTX tạm:** giữ ở APP_KN tới khi HTX nhận quyền, khi đó chuyển sang `pf/geo` (mục 3).
3. **Dữ liệu UAT trên server APP_KN:** giữ và chuyển — migration/ETL tiến, đối soát số bản ghi từng bảng trước–sau, không DROP.
4. **Kiểm thử liên hệ thống:** bật lại test DB thật **chỉ cho phần nối** KN ↔ nền (neo MST, cấp quyền, chuyển thửa); phần còn lại của APP_KN giữ quy định 19/11.

## Việc cần làm (sau khi duyệt)
0. [x] Lập bản nháp danh mục trường HTX chia sẻ cho KN, trình duyệt (phụ lục A, duyệt 29/11).
1. [x] Gộp ADR này vào `docs/adr` nền tảng (số kế tiếp, kiểm trùng), cập nhật trạng thái ADR-0060 (gói #315).
2. [ ] Nền tảng: mở API tạo neo tạm và đối chiếu MST cho tài khoản dịch vụ của App KN (hiện `POST /v1/htx-anchors` là Admin API, MFA); phát sự kiện `htx_anchor.claimed` ra lớp tích hợp.
3. [ ] Nền tảng: thêm danh mục trường chia sẻ vào `share_grant` (phạm vi theo trường) và hợp đồng đọc hồ sơ HTX cho bên nhận.
4. [ ] Nền tảng: luồng nhận quyền trên App HTX hỏi và ghi thỏa thuận chia sẻ, tạo `share_grant` cho KN.
5. [ ] APP_KN: migration mới đổi tên schema/vai trùng (`k_ref`, `vault`…); thêm cột `mst`, `anchor_id` cho `dom_coop.cooperative`; bộ nối gọi nền (tạo neo, nhận sự kiện, đọc trường chia sẻ) có hàng đợi gửi lại.
6. [ ] APP_KN: khi nhận sự kiện `htx_anchor.claimed`, chuyển thửa của HTX đó sang `pf/geo` (một lần, có đối soát); thửa HTX đã nhận quyền ghi/đọc qua `pf/geo`.
7. [ ] Danh tính: realm Keycloak cho nhóm người dùng KN trên cùng instance; App KN giữ Access cho ngữ cảnh KN.
8. [ ] Kiểm thử nghiệm thu: KN lập HTX tạm → HTX nhận quyền theo MST → KN thấy trường chia sẻ → HTX thu hồi → KN hết thấy; trùng MST; HTX nhận quyền khi App KN tắt rồi bật lại.

## Phụ lục A — Danh mục trường HTX chia sẻ cho KN (người dùng duyệt 29/11)

Nguồn: hồ sơ HTX và các hợp đồng view `pf_cooperative_pub.*` đang có trên `dev` nền tảng (29/11), đối chiếu với trường App KN đã tự nhập (`dom_coop.cooperative`: tên, địa chỉ, năm thành lập, sản phẩm chính, diện tích khai báo, người đại diện). Chỉ liệt kê dữ liệu nền tảng **đã có**; không thêm trường mới.

**Nhóm 0 — Định danh (luôn có, không cần cấp quyền, vì KN là bên lập neo):** MST chuẩn hóa; mã neo; xã; trạng thái "Chưa xác nhận / Đã xác nhận" và thời điểm nhận quyền (`confirmations.claimed_at`).

**Nhóm 1 — Hồ sơ HTX (đề xuất MẶC ĐỊNH chia sẻ khi HTX ký thỏa thuận):**

| Trường | Nguồn trên nền tảng | KN đang có? | Ghi chú |
|---|---|---|---|
| Địa chỉ trụ sở | `pf_coop.cooperative.head_office` | Có (tự nhập) | Hiện cả hai, ghi rõ "do HTX khai" |
| Ngày thành lập | `established_on` | Có năm (tự nhập) | Như trên |
| Diện tích đăng ký hành chính (ha) | `area_ha` | Có diện tích khai báo | Như trên |
| Vị trí trụ sở (điểm) | `location` | Không | Để vẽ HTX trên bản đồ chung |
| Số nông hộ là xã viên đang hoạt động | `cooperatives.member_households` | Không | Chỉ số đếm, không danh sách |

**Nhóm 2 — Số liệu sản xuất tổng hợp theo HTX (đề xuất MẶC ĐỊNH chia sẻ, chỉ tổng hợp, không theo hộ):**

| Trường | Nguồn | Ghi chú |
|---|---|---|
| Số thửa và tổng diện tích thửa đang dùng | `plots` (status ≠ retired, tổng `area_ha`) | Không hình học, không tên, không hộ |
| Vụ đang mở: mã vụ, năm, giống, diện tích, ngày gieo, ngày thu dự kiến | `seasons` (gộp theo HTX × vụ × giống) | Bỏ `household_ref`, `plot_ref` |
| Sản lượng dự kiến / thực tế (kg) theo vụ | `seasons.expected_kg`, `actual_kg` (tổng theo HTX × vụ) | |
| Tiến độ quy trình (bước SOP đã làm / tổng) theo vụ | `seasons.sop_steps_done`, `sop_steps` | |

**Nhóm 3 — Chỉ chia sẻ khi HTX tích chọn riêng từng mục (dữ liệu cá nhân hoặc chi tiết):**
- Người đại diện (họ tên, SĐT): ở kho định danh (vault), chỉ trả khi HTX đồng ý mục này.
- Số liệu theo thửa hoặc theo hộ (danh sách thửa có hình học, nhật ký theo hộ): dữ liệu cá nhân gián tiếp; chỉ cho mục đích được ghi trong thỏa thuận.

**Không chia sẻ:** sổ chi tiết nhật ký canh tác từng lần, tài chính nội bộ HTX, tài khoản và vai người dùng HTX.

**Quy tắc hiển thị bên KN:** trường nhóm 1–3 là chỉ đọc, gắn nhãn nguồn "do HTX khai" và thời điểm cập nhật; nếu khác giá trị KN tự nhập thì hiện cả hai, không ghi đè dữ liệu KN. Thu hồi cấp quyền → ẩn ngay nhóm 1–3, giữ nhóm 0.

## Gói đã mở (29/11/2026, người dùng: "Duyệt, mở gói")

| Gói | Repo | Issue | Phụ thuộc | Trạng thái |
|---|---|---|---|---|
| NDC-ADR-0061 | nền tảng | #315 | — | gộp `dev` (tài liệu này) |
| NDC-ANCHOR-SERVICE | nền tảng | #316 | — | st:ready |
| NDC-SHARE-FIELD-SCOPE | nền tảng | #317 | — | st:ready |
| NDC-KN-IDENTITY | nền tảng | #320 | — | st:ready |
| NDC-HTX-CLAIM-AGREEMENT | nền tảng | #318 | #317 | st:blocked |
| NDC-GEO-PLOT-IMPORT | nền tảng | #319 | #316 | st:blocked |
| NDC-KN-SCHEMA-RENAME | APP_KN | APP_KN_v1.0#189 | — | st:ready |
| NDC-KN-COOP-ANCHOR | APP_KN | APP_KN_v1.0#190 | #316, #317, APP_KN #189 | st:blocked |
| NDC-KN-PLOT-TRANSFER | APP_KN | APP_KN_v1.0#191 | #319, APP_KN #190 | st:blocked |
| NDC-KN-UAT-ETL | APP_KN | APP_KN_v1.0#192 | APP_KN #189, #190 | st:blocked |

Gói `st:blocked` chuyển `st:ready` khi gói phụ thuộc đã gộp `dev`.

## Bổ sung 30/11/2026 — App HTX, MKG và CGH cũng là hệ riêng (người dùng duyệt 30/11)

**Quyết định của người dùng (30/11):** App HTX là hệ nghiệp vụ riêng, **tách logic trong repo nền tảng** (schema riêng, chỉ trao đổi với lõi qua hợp đồng; có thể tách binary sau), người dùng HTX ở **realm `htx`**. **MKG** (`internal/mkg/*`, `pf/cropcycle`, `pf/simulation`, `web-internal`, `mkg-field-app`) là hệ riêng như HTX. **CGH** (`pf/mechanization`) là hệ thứ tư riêng. `pf/waterway` và `pf/mrv` là module của lõi chung.

**Mô hình:** lõi chung gồm sổ định danh (tổ chức, neo HTX theo MST, đơn vị hành chính), lớp hình học dùng chung trong `pf/geo`, cấp quyền `share_grant`, Public API + đo lường và các năng lực dùng chung (`notify`, `forms`, `workflow`, `export`, `evidence`, `sync`, `waterway`, `mrv`…). App KN, App HTX, MKG và CGH là các hệ nghiệp vụ ngang nhau, chỉ trao đổi qua lõi (hợp đồng `_pub`, sự kiện, cổng do lõi khai báo và hệ cài đặt). Lõi không đọc bảng hay view của hệ; cổng `tools/sysboundary` chặn cạnh mới lõi → hệ và hệ → hệ.

**Sửa các mục trên:**
- Mục 1, "Định danh HTX": chủ ghi là **lõi** — sổ neo chuyển từ `pf_coop` sang `pf_party` (migration chỉ thêm, chép một lần có đếm, bảng cũ chỉ đọc). App KN, App HTX và MKG gọi lõi để lập neo tạm / nhận quyền.
- Mục 1, "Hồ sơ HTX do HTX tự khai": chủ ghi là **hệ HTX**; phần dùng chung HTX công bố qua view `_pub` của mình và cài đặt cổng do lõi khai báo; lõi gác bằng `share_grant`.
- Mục 3, GIS: thửa gốc HTX thuộc hệ HTX (`pf_coop`, từ W3.3); thửa KN của HTX tạm ở APP_KN. Lõi có **lớp hình học dùng chung** trong `pf/geo` nhận hình học các hệ đẩy xuống khi được phép (KN khi HTX đã nhận quyền; HTX khi chia sẻ).
- Danh tính: mỗi hệ một realm — `kn`, `htx`; MKG và quản trị lõi ở `agrigreen`.
