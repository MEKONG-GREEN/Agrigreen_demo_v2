import 'package:agrigreen_mobile/core/ids.dart';
import 'package:agrigreen_mobile/data/sync/sync_api.dart';

/// Một mục của mẫu thỏa thuận chia sẻ (ADR-0061 phụ lục A): nhóm 1–2 chọn sẵn,
/// nhóm 3 HTX tích riêng.
class ClaimTemplateItem {
  const ClaimTemplateItem({
    required this.fieldGroup,
    required this.group,
    required this.isDefault,
    required this.label,
  });
  final String fieldGroup;
  final int group;
  final bool isDefault;
  final String label;

  static ClaimTemplateItem fromJson(Map<String, Object?> j) =>
      ClaimTemplateItem(
        fieldGroup: '${j['field_group']}',
        group: (j['group'] as num?)?.toInt() ?? 0,
        isDefault: j['default'] == true,
        label: '${j['label'] ?? ''}',
      );
}

/// Một cấp quyền hồ sơ HTX của Nút (đang chia sẻ hoặc đã thu hồi).
class ClaimGrant {
  const ClaimGrant({
    required this.grantId,
    required this.status,
    required this.fieldGroups,
    required this.agreementRef,
    required this.validTo,
    this.revokeReason,
  });
  final String grantId;
  final String status; // proposed | active | revoked
  final List<String> fieldGroups;
  final String agreementRef;
  final String validTo;
  final String? revokeReason;

  bool get active => status == 'active';

  static ClaimGrant fromJson(Map<String, Object?> j) => ClaimGrant(
    grantId: '${j['grant_id']}',
    status: '${j['status']}',
    fieldGroups: [
      for (final g in (j['field_groups'] as List?) ?? const []) '$g',
    ],
    agreementRef: '${j['agreement_ref'] ?? ''}',
    validTo: '${j['valid_to'] ?? ''}',
    revokeReason: j['revoke_reason'] as String?,
  );
}

/// Màn nhận quyền của quản lý HTX (`GET /v1/htx-claim`).
class ClaimState {
  const ClaimState({
    required this.anchorKey,
    required this.createdBy,
    required this.claimed,
    required this.confirmationLabel,
    required this.offered,
    required this.granteeLabel,
    required this.template,
    required this.grants,
  });
  final String anchorKey;
  final String createdBy; // kn | mkg
  final bool claimed;
  final String confirmationLabel;

  /// Còn hỏi ký thỏa thuận (bên lập neo có bên nhận, neo chưa nhận quyền).
  final bool offered;
  final String? granteeLabel;
  final List<ClaimTemplateItem> template;
  final List<ClaimGrant> grants;

  static ClaimState fromJson(Map<String, Object?> j) {
    final a = (j['anchor'] as Map).cast<String, Object?>();
    final g = (j['agreement'] as Map).cast<String, Object?>();
    return ClaimState(
      anchorKey: '${a['anchor_key']}',
      createdBy: '${a['created_by']}',
      claimed: a['status'] == 'claimed',
      confirmationLabel: '${a['confirmation_label']}',
      offered: g['offered'] == true,
      granteeLabel: g['grantee_label'] as String?,
      template: [
        for (final t in (g['template'] as List?) ?? const [])
          if (t is Map) ClaimTemplateItem.fromJson(t.cast<String, Object?>()),
      ],
      grants: [
        for (final x in (j['grants'] as List?) ?? const [])
          if (x is Map) ClaimGrant.fromJson(x.cast<String, Object?>()),
      ],
    );
  }
}

/// Nhãn nhóm dữ liệu chia sẻ.
const claimGroupLabels = {
  'profile': 'Hồ sơ HTX',
  'production': 'Số liệu sản xuất tổng hợp',
  'representative': 'Người đại diện',
  'plots': 'Danh sách thửa',
};

const msgClaimMst = 'Mã số thuế gồm 10 chữ số (hoặc 10 + 3 số chi nhánh).';
const msgClaimGroups = 'Chọn ít nhất một nhóm dữ liệu để chia sẻ.';
const msgRevokeReason = 'Lý do thu hồi 10–500 ký tự.';

/// Chuẩn hóa MST như máy chủ (bỏ khoảng trắng, gạch); null = sai dạng.
String? normalizeMst(String raw) {
  final s = raw.replaceAll(RegExp(r'[\s\-]'), '');
  if (!RegExp(r'^\d+$').hasMatch(s)) return null;
  if (s.length == 10) return s;
  if (s.length == 13 && s.substring(10) != '000') {
    return '${s.substring(0, 10)}-${s.substring(10)}';
  }
  return null;
}

class ClaimException implements Exception {
  ClaimException(this.message);
  final String message;
  @override
  String toString() => message;
}

/// HTX tự nhận quyền neo HTX tạm theo mã số thuế ở sổ định danh của lõi và ký
/// thỏa thuận chia sẻ dữ liệu (#318, ADR-0061 mục 2 bước 2, 4, 6); xem và thu
/// hồi cấp quyền. Cần mạng (không xếp hàng ngoại tuyến): nhận quyền là thao tác
/// một lần, kết quả hiện ngay.
class ClaimService {
  ClaimService({required SyncApi api, required IdGenerator ids})
    : _api = api,
      _ids = ids;

  final SyncApi _api;
  final IdGenerator _ids;

  Future<ClaimState> load() async =>
      ClaimState.fromJson(await _guard(() => _api.getJson('/v1/htx-claim')));

  /// Nhận quyền; [sign] = ký thỏa thuận với các nhóm [groups].
  Future<void> claim({
    required String mst,
    required bool sign,
    required List<String> groups,
  }) async {
    final m = normalizeMst(mst);
    if (m == null) throw ClaimException(msgClaimMst);
    if (sign && groups.isEmpty) throw ClaimException(msgClaimGroups);
    await _guard(
      () => _api.sendJson(
        method: 'POST',
        path: '/v1/htx-claim',
        idempotencyKey: 'htx-claim:${_ids.newId()}',
        body: {
          'mst': m,
          'agreement': {
            'accepted': sign,
            'field_groups': sign ? groups : <String>[],
          },
        },
      ),
    );
  }

  Future<void> revoke(String grantId, String reason) async {
    final r = reason.trim();
    if (r.runes.length < 10 || r.runes.length > 500) {
      throw ClaimException(msgRevokeReason);
    }
    await _guard(
      () => _api.sendJson(
        method: 'POST',
        path: '/v1/htx-claim/grants/$grantId/revoke',
        idempotencyKey: 'htx-claim-revoke:${_ids.newId()}',
        body: {'reason': r},
      ),
    );
  }

  static Future<Map<String, Object?>> _guard(
    Future<Map<String, Object?>> Function() f,
  ) async {
    try {
      return await f();
    } on NetworkException {
      throw ClaimException(
        'Cần có mạng để nhận quyền và quản lý chia sẻ dữ liệu.',
      );
    } on ApiException catch (e) {
      throw ClaimException(switch (e.code) {
        'cooperative.htx_anchor_not_found' =>
          'HTX của bạn chưa có neo định danh theo mã số thuế.',
        'cooperative.htx_anchor_mst_mismatch' =>
          'Mã số thuế không khớp mã số thuế của HTX đã được lập.',
        'cooperative.htx_anchor_mst_malformed' => msgClaimMst,
        'cooperative.htx_anchor_already_claimed' =>
          'HTX đã được nhận quyền bởi tài khoản khác.',
        'cooperative.htx_anchor_agreement_not_offered' =>
          'HTX này không có thỏa thuận chia sẻ — nhận quyền không ký.',
        'cooperative.htx_anchor_agreement_unavailable' => 'Chưa ký được thỏa thuận lúc này — thử lại sau hoặc nhận quyền không ký.',
        'party.share_grant_not_found' => 'Không tìm thấy cấp quyền chia sẻ.',
        _ => 'Không thực hiện được (${e.code}).',
      });
    }
  }
}
