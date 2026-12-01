/// Thu gom rơm MKG phía HTX (G3-2, RB-6 chiều mua) trên SỔ SONG PHƯƠNG ở lõi
/// (NDC-MKG-VALVE-BILATERAL #330/#337, ADR-0034): lịch gom
/// (`collection_schedule`) và bảng kê số cuộn (`roll_count_statement`) MKG ghi
/// vào cặp song phương của HTX; quản lý HTX xác nhận hoặc tranh chấp bằng bản
/// ghi `htx_roll_confirmation`. Sổ chỉ ghi thêm: bản sửa của MKG là revision
/// lớn hơn, phản hồi sau thay phản hồi trước. Quy tắc giống web
/// (`apps/web-ops/src/htx/collection.ts`); máy chủ vẫn kiểm lại.
library;

const scheduleStatusLabels = <String, String>{
  'planned': 'Dự kiến',
  'confirmed': 'Đã chốt',
  'in_progress': 'Đang gom',
  'completed': 'Đã gom xong',
  'cancelled': 'Đã hủy',
};

const msgDisputeRolls = 'Tranh chấp cần nhập số cuộn HTX đếm được (≥ 0).';
const msgDisputeSame = 'Số cuộn HTX bằng số MKG — hãy chọn Xác nhận.';
const msgReasonLength = 'Lý do cần từ 10 đến 500 ký tự.';
const msgSupersede =
    'Đã có phản hồi cho bảng kê này — ghi lý do thay đổi (10–500 ký tự).';
const msgNoPii = 'Lý do không được chứa số điện thoại hoặc số CCCD.';

final _piiDigits = RegExp(r'(?:\+?84|0)?\d(?:[\s.\-]?\d){8,11}');

/// null = hợp lệ. [superseding] = đã có phản hồi cho cùng revision.
String? validateCollectionResponse({
  required String outcome,
  required int mkgRolls,
  required int? htxRolls,
  required String reason,
  required bool superseding,
}) {
  final r = reason.trim();
  if (r.isNotEmpty && _piiDigits.hasMatch(r)) return msgNoPii;
  if (r.isNotEmpty && (r.length < 10 || r.length > 500)) return msgReasonLength;
  if (outcome == 'disputed') {
    if (htxRolls == null || htxRolls < 0) return msgDisputeRolls;
    if (htxRolls == mkgRolls) return msgDisputeSame;
    if (r.isEmpty) return msgReasonLength;
  }
  if (superseding && r.isEmpty) return msgSupersede;
  return null;
}

/// Lịch gom hiện hành (revision lớn nhất) của một `schedule_ref`.
class BilateralSchedule {
  const BilateralSchedule({
    required this.ref,
    required this.communeCode,
    required this.windowFrom,
    required this.windowTo,
    required this.status,
    required this.revision,
    required this.recordedAt,
  });
  final String ref;
  final String communeCode;
  final String windowFrom;
  final String windowTo;
  final String status;
  final int revision;
  final String recordedAt;
  String get statusLabel => scheduleStatusLabels[status] ?? status;
}

/// Phản hồi mới nhất của HTX cho một bảng kê (`htx_roll_confirmation`).
class BilateralResponse {
  const BilateralResponse({
    required this.confirmationRef,
    required this.revision,
    required this.outcome,
    this.htxRolls,
  });
  final String confirmationRef;

  /// `statement_revision` được phản hồi.
  final int revision;
  final String outcome; // confirmed | disputed
  final int? htxRolls;
}

/// Bảng kê hiện hành (revision lớn nhất) của một `statement_ref` + phản hồi
/// mới nhất của HTX trên sổ.
class BilateralStatement {
  const BilateralStatement({
    required this.ref,
    required this.htxRef,
    required this.plotRef,
    required this.collectedOn,
    required this.rolls,
    required this.revision,
    required this.recordedAt,
    this.response,
  });
  final String ref;
  final String htxRef;
  final String plotRef;
  final String collectedOn;
  final int rolls;
  final int revision;
  final String recordedAt;
  final BilateralResponse? response;
}

String _str(Map<String, Object?> r, String k) =>
    r[k] is String ? r[k]! as String : '';
int _num(Map<String, Object?> r, String k) => (r[k] as num?)?.toInt() ?? 0;

/// Dựng lịch gom và bảng kê hiện hành từ bản ghi của các cặp
/// (`GET /v1/bilateral/pairs/{id}/records` → `items`), mới nhất trước.
({List<BilateralSchedule> schedules, List<BilateralStatement> statements})
deriveCollection(List<Map<String, Object?>> records) {
  final sorted = [...records]
    ..sort((a, b) => _num(a, 'seq').compareTo(_num(b, 'seq')));
  final schedules = <String, BilateralSchedule>{};
  final statements = <String, BilateralStatement>{};
  final responses = <String, BilateralResponse>{};
  for (final r in sorted) {
    final x = ((r['record'] as Map?) ?? const {}).cast<String, Object?>();
    final at = _str(r, 'recorded_at');
    final rev = _num(x, 'revision');
    switch (_str(r, 'contract').replaceFirst(RegExp(r'\.v\d+$'), '')) {
      case 'collection_schedule':
        final ref = _str(x, 'schedule_ref');
        if (rev >= (schedules[ref]?.revision ?? 0)) {
          schedules[ref] = BilateralSchedule(
            ref: ref,
            communeCode: _str(x, 'commune_code'),
            windowFrom: _str(x, 'window_from'),
            windowTo: _str(x, 'window_to'),
            status: _str(x, 'status'),
            revision: rev,
            recordedAt: at,
          );
        }
      case 'roll_count_statement':
        final ref = _str(x, 'statement_ref');
        if (rev >= (statements[ref]?.revision ?? 0)) {
          statements[ref] = BilateralStatement(
            ref: ref,
            htxRef: _str(x, 'htx_ref'),
            plotRef: _str(x, 'plot_ref'),
            collectedOn: _str(x, 'collected_on'),
            rolls: _num(x, 'rolls'),
            revision: rev,
            recordedAt: at,
          );
        }
      case 'htx_roll_confirmation':
        responses[_str(x, 'statement_ref')] = BilateralResponse(
          confirmationRef: _str(x, 'confirmation_ref'),
          revision: _num(x, 'statement_revision'),
          outcome: x['outcome'] == 'disputed' ? 'disputed' : 'confirmed',
          htxRolls: (x['htx_rolls'] as num?)?.toInt(),
        );
    }
  }
  int recent(String a, String b) => b.compareTo(a);
  return (
    schedules: schedules.values.toList()
      ..sort((a, b) => recent(a.recordedAt, b.recordedAt)),
    statements: [
      for (final s in statements.values)
        BilateralStatement(
          ref: s.ref,
          htxRef: s.htxRef,
          plotRef: s.plotRef,
          collectedOn: s.collectedOn,
          rolls: s.rolls,
          revision: s.revision,
          recordedAt: s.recordedAt,
          response: responses[s.ref],
        ),
    ]..sort((a, b) => recent(a.recordedAt, b.recordedAt)),
  );
}
