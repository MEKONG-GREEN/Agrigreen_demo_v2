#!/bin/sh
# Chuyển tài khoản HTX (vai coop_manager, farmer) từ realm agrigreen sang realm htx — ADR-0061 bổ sung 30/11, #323.
# Hướng dẫn và điều kiện chạy: docs/runbooks/htx-realm-move.md. KHÔNG chạy apply/rollback trên môi trường thật khi
# người dùng chưa xác nhận.
#
# Giữ nguyên id người dùng Keycloak (= sub của token) nên mọi dữ liệu nền tảng gắn sub (pf_accounts, sổ, vết kiểm toán)
# không đổi; mật khẩu (băm) và TOTP đi theo vì đầu vào là bản `kc.sh export` của realm nguồn. Id người dùng là khóa
# chính toàn instance Keycloak, nên một tài khoản không thể có mặt ở hai realm cùng lúc: apply XÓA ở realm nguồn rồi
# nhập vào realm đích (partialImport giữ id); rollback làm ngược lại từ backup.json.
#
#   htx-realm-move.sh plan     <thư mục> <tệp export>...  lọc người chỉ có vai HTX → import.json, backup.json,
#                                                         manifest.json, conflicts.json (người không chuyển, lý do)
#   htx-realm-move.sh apply    <thư mục>                  xóa ở realm nguồn, nhập vào realm đích, rồi verify
#   htx-realm-move.sh verify   <thư mục>                  đối chiếu id, tên, vai ở realm đích; không còn ở realm nguồn
#   htx-realm-move.sh rollback <thư mục>                  xóa ở realm đích, nhập lại bản gốc (backup.json) vào realm nguồn
#
# Biến: KC_URL (vd https://auth.example), KC_TOKEN (token quản trị: manage-users và manage-realm ở cả hai realm —
# không nhận qua tham số để không lọt vào lịch sử lệnh), SRC_REALM (mặc định agrigreen), DST_REALM (mặc định htx).
# Bước ghi (apply, rollback) cần AG_HTX_MOVE_CONFIRM=yes. Thư mục kế hoạch chứa băm mật khẩu: giữ kín, xóa sau khi xong.
# Cần: curl, jq. Mã thoát: 0 xong; 1 lỗi hoặc số lượng không khớp.
set -eu
umask 077

SRC_REALM=${SRC_REALM:-agrigreen}
DST_REALM=${DST_REALM:-htx}
# Vai chuyển sang realm htx; vai mặc định của realm nguồn bỏ đi, realm đích tự gán vai mặc định của nó.
HTX_ROLES='["coop_manager","farmer"]'

die() { echo "htx-realm-move: $*" >&2; exit 1; }

need_kc() {
  [ -n "${KC_URL:-}" ] || die "thiếu KC_URL"
  [ -n "${KC_TOKEN:-}" ] || die "thiếu KC_TOKEN"
}

need_confirm() {
  [ "${AG_HTX_MOVE_CONFIRM:-}" = yes ] || die "bước $1 ghi vào Keycloak: đặt AG_HTX_MOVE_CONFIRM=yes sau khi người dùng đã xác nhận"
}

# kc <method> <đường dẫn sau /admin/realms/> [tệp thân] — in thân phản hồi; HTTP >= 400 → lỗi.
kc() {
  out=$(mktemp)
  if [ $# -ge 3 ]; then
    code=$(curl -sS -o "$out" -w '%{http_code}' -X "$1" -H "Authorization: Bearer $KC_TOKEN" \
      -H 'Content-Type: application/json' --data-binary "@$3" "$KC_URL/admin/realms/$2")
  else
    code=$(curl -sS -o "$out" -w '%{http_code}' -X "$1" -H "Authorization: Bearer $KC_TOKEN" "$KC_URL/admin/realms/$2")
  fi
  if [ "$code" -ge 400 ]; then
    echo "htx-realm-move: $1 $2 → HTTP $code" >&2
    head -c 500 "$out" >&2; echo >&2
    rm -f "$out"; return 1
  fi
  cat "$out"; rm -f "$out"
}

# kc_status <method> <đường dẫn> — chỉ in mã HTTP.
kc_status() {
  curl -sS -o /dev/null -w '%{http_code}' -X "$1" -H "Authorization: Bearer $KC_TOKEN" "$KC_URL/admin/realms/$2"
}

summary() {
  jq -r --argjson h "$HTX_ROLES" '"tổng \(length)" + ([$h[] as $r | " \($r) \([.[] | select(.roles | index($r))] | length)"] | join(","))' "$1"
}

plan() {
  [ $# -ge 2 ] || die "plan <thư mục> <tệp export>..."
  dir=$1; shift
  mkdir -p "$dir"
  # Tệp của `kc.sh export` (realm hoặc tệp users riêng) đều có .users. Chỉ người dùng thường có ít nhất một vai HTX.
  jq -s --argjson h "$HTX_ROLES" --arg src "default-roles-$SRC_REALM" --arg dst "default-roles-$DST_REALM" '
    [.[] | .users // [] | .[] | select(.serviceAccountClientId == null) | select(any(.realmRoles[]?; IN($h[])))]
    | map(
        ((.realmRoles // []) - $h - [$src, "offline_access"]) as $other
        | ([(.clientRoles // {}) | del(.account) | to_entries[] | select(.value | length > 0) | .key]) as $clients
        | {user: ., reason: (
            if ($other | length) > 0 then "có vai khác: \($other | join(","))"
            elif ($clients | length) > 0 then "có vai client: \($clients | join(","))"
            elif ((.groups // []) | length) > 0 then "thuộc nhóm: \(.groups | join(","))"
            elif ((.federatedIdentities // []) | length) > 0 then "có liên kết IdP ngoài"
            else null end)}) as $all
    | [$all[] | select(.reason == null) | .user] as $move
    | {
        import: {ifResourceExists: "FAIL", users: [$move[]
          | {id, username, email, emailVerified, firstName, lastName, enabled, createdTimestamp, attributes,
             credentials: [.credentials[]? | del(.id)], requiredActions, totp,
             realmRoles: ([.realmRoles[] | select(IN($h[]))] + [$dst])}
          | with_entries(select(.value != null))]},
        backup: {ifResourceExists: "SKIP", users: $move},
        manifest: [$move[] | {id, username, roles: [.realmRoles[] | select(IN($h[]))]}],
        conflicts: [$all[] | select(.reason != null) | {id: .user.id, username: .user.username, reason}]
      }' "$@" > "$dir/plan.tmp"
  for k in import backup manifest conflicts; do jq ".$k" "$dir/plan.tmp" > "$dir/$k.json"; done
  rm -f "$dir/plan.tmp"
  [ "$(jq '.users | length' "$dir/import.json")" = "$(jq length "$dir/manifest.json")" ] || die "import.json và manifest.json lệch số"
  [ "$(jq '[.users[].id] | unique | length' "$dir/import.json")" = "$(jq length "$dir/manifest.json")" ] || die "id thiếu hoặc trùng trong tệp export"
  echo "plan: chuyển $(summary "$dir/manifest.json"); không chuyển (xử lý tay) $(jq length "$dir/conflicts.json") — xem $dir/conflicts.json"
}

# count_in <realm> <thư mục>: số id trong manifest đang có ở realm.
count_in() {
  c=0
  for id in $(jq -r '.[].id' "$2/manifest.json"); do
    case $(kc_status GET "$1/users/$id") in
      200) c=$((c + 1)) ;;
      404) ;;
      *) die "không đọc được $id ở $1" ;;
    esac
  done
  echo "$c"
}

verify() {
  need_kc
  dir=$1
  n=$(jq length "$dir/manifest.json")
  ok=0
  for row in $(jq -c '.[] | {id, username, roles}' "$dir/manifest.json"); do
    id=$(echo "$row" | jq -r .id)
    u=$(kc GET "$DST_REALM/users/$id") || { echo "thiếu ở $DST_REALM: $id" >&2; continue; }
    if [ "$(echo "$u" | jq -r .username)" != "$(echo "$row" | jq -r .username)" ]; then
      echo "tên đăng nhập lệch: $id" >&2; continue
    fi
    got=$(kc GET "$DST_REALM/users/$id/role-mappings/realm" | jq -c '[.[].name]')
    if [ "$(jq -n --argjson g "$got" --argjson w "$(echo "$row" | jq -c .roles)" '($w - $g) | length')" != 0 ]; then
      echo "vai lệch: $id có $got" >&2; continue
    fi
    ok=$((ok + 1))
  done
  left=$(count_in "$SRC_REALM" "$dir")
  echo "verify: $DST_REALM khớp $ok/$n ($(summary "$dir/manifest.json")); còn ở $SRC_REALM $left"
  [ "$ok" = "$n" ] && [ "$left" = 0 ] || exit 1
}

apply() {
  need_kc; need_confirm apply
  dir=$1
  [ "$(count_in "$DST_REALM" "$dir")" = 0 ] || die "đã có tài khoản của manifest ở $DST_REALM — chạy verify hoặc rollback trước"
  [ "$(count_in "$SRC_REALM" "$dir")" = "$(jq length "$dir/manifest.json")" ] || die "manifest lệch với $SRC_REALM — export lại rồi plan lại"
  for id in $(jq -r '.[].id' "$dir/manifest.json"); do
    [ "$(kc_status DELETE "$SRC_REALM/users/$id")" = 204 ] || die "không xóa được $id ở $SRC_REALM — chạy rollback"
  done
  res=$(kc POST "$DST_REALM/partialImport" "$dir/import.json") || die "nhập vào $DST_REALM hỏng — chạy rollback"
  added=$(echo "$res" | jq '.added')
  echo "apply: đã xóa ở $SRC_REALM và nhập vào $DST_REALM $added tài khoản"
  [ "$added" = "$(jq length "$dir/manifest.json")" ] || die "số đã nhập ($added) khác manifest — chạy rollback"
  verify "$dir"
}

rollback() {
  need_kc; need_confirm rollback
  dir=$1
  for id in $(jq -r '.[].id' "$dir/manifest.json"); do
    case $(kc_status DELETE "$DST_REALM/users/$id") in
      204|404) ;;
      *) die "không xóa được $id ở $DST_REALM" ;;
    esac
  done
  kc POST "$SRC_REALM/partialImport" "$dir/backup.json" > /dev/null
  back=$(count_in "$SRC_REALM" "$dir")
  left=$(count_in "$DST_REALM" "$dir")
  echo "rollback: $SRC_REALM có lại $back/$(jq length "$dir/manifest.json"); còn ở $DST_REALM $left"
  [ "$back" = "$(jq length "$dir/manifest.json")" ] && [ "$left" = 0 ] || exit 1
}

cmd=${1:-}
[ $# -ge 2 ] || die "cách dùng: $0 plan|apply|verify|rollback <thư mục> [tệp export...]"
shift
case $cmd in
  plan) plan "$@" ;;
  apply) apply "$1" ;;
  verify) verify "$1" ;;
  rollback) rollback "$1" ;;
  *) die "lệnh không biết: $cmd" ;;
esac
