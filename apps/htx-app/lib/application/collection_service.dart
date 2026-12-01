import 'dart:convert';

import 'package:agrigreen_mobile/core/clock.dart';
import 'package:agrigreen_mobile/core/ids.dart';
import 'package:agrigreen_mobile/data/actions/action_queue.dart';
import 'package:agrigreen_mobile/data/db/local_db.dart';
import 'package:agrigreen_mobile/data/reference/reference_repository.dart';
import 'package:agrigreen_mobile/data/sync/sync_api.dart';

import '../domain/collection.dart';

class CollectionError implements Exception {
  CollectionError(this.message);
  final String message;
  @override
  String toString() => message;
}

/// Bảng kê số cuộn hiện hành trên sổ song phương + lệnh phản hồi đang chờ gửi
/// / bị từ chối trên máy (nếu có).
class CollectionStatement {
  const CollectionStatement({
    required this.statement,
    required this.plotCode,
    this.pendingOutcome,
    this.localConfirmationRef,
    this.rejected,
  });
  final BilateralStatement statement;
  final String plotCode;

  /// Phản hồi đang chờ gửi (ngoại tuyến) cho revision này.
  final String? pendingOutcome;

  /// `confirmation_ref` của phản hồi trên máy chưa thấy trên sổ — phản hồi
  /// tiếp theo thay phản hồi này.
  final String? localConfirmationRef;

  /// Mã lỗi khi máy chủ từ chối phản hồi gần nhất (vd bảng kê đã có bản sửa).
  final String? rejected;

  String get ref => statement.ref;
  int get rolls => statement.rolls;
  int get revision => statement.revision;
  String get collectedOn => statement.collectedOn;
  BilateralResponse? get response => statement.response;

  /// Đã có phản hồi (trên sổ hoặc đang chờ gửi) cho đúng revision đang xem.
  bool get answeredCurrent =>
      pendingOutcome != null || response?.revision == revision;

  String get stateLabel {
    if (pendingOutcome != null) return 'Đang chờ gửi';
    final r = response;
    if (r == null) return 'Chờ HTX xác nhận';
    if (r.revision != revision) return 'MKG đã sửa — cần xác nhận lại';
    return r.outcome == 'confirmed'
        ? 'Đã xác nhận'
        : 'Đang tranh chấp (HTX đếm ${r.htxRolls ?? '?'} cuộn)';
  }
}

/// Dữ liệu màn thu gom: lịch gom, bảng kê của mọi cặp song phương của HTX.
class CollectionData {
  const CollectionData({
    required this.pairs,
    required this.schedules,
    required this.statements,
    required this.fetchedAt,
    this.stale = false,
  });

  /// Số cặp song phương đang hiệu lực.
  final int pairs;
  final List<BilateralSchedule> schedules;
  final List<CollectionStatement> statements;
  final DateTime fetchedAt;

  /// Bản đệm (mất mạng).
  final bool stale;
}

/// Thu gom rơm MKG cho quản lý HTX (G3-2) trên sổ song phương ở lõi (#337):
/// đọc `GET /v1/bilateral/pairs` và `GET /v1/bilateral/pairs/{id}/records`
/// khi có mạng (đệm bản gần nhất, mất mạng dùng bản đệm); phản hồi là lệnh
/// `POST /v1/bilateral/confirmations` xếp hàng
/// ([ApiActionKind.bilateralConfirmation]) nên gửi được khi mất mạng. Máy chủ
/// từ chối nếu revision / số cuộn không khớp sổ (`cooperative.bilateral_*`).
class CollectionService {
  CollectionService({
    required SyncApi api,
    required LocalDb db,
    required ActionQueue actions,
    required ReferenceRepository refs,
    required Clock clock,
    required IdGenerator ids,
  }) : _api = api,
       _db = db,
       _actions = actions,
       _refs = refs,
       _clock = clock,
       _ids = ids;

  final SyncApi _api;
  final LocalDb _db;
  final ActionQueue _actions;
  final ReferenceRepository _refs;
  final Clock _clock;
  final IdGenerator _ids;

  static const _cacheKey = 'htx.bilateral_collection';
  static const _pageLimit = 1000;

  Future<CollectionData> load() async {
    Map<String, Object?>? fresh;
    try {
      fresh = await _fetch();
      await _db.setMeta(_cacheKey, jsonEncode(fresh));
    } on NetworkException {
      // dùng bản đệm
    } on ApiException catch (e) {
      if (e is DeviceRevokedException || e is UnauthenticatedException) {
        rethrow;
      }
      if (!e.retriable) {
        throw CollectionError(switch (e.code) {
          'cooperative.bilateral_not_htx' => 'Chỉ quản lý HTX (đơn vị công tác là HTX có hồ sơ) xem được thu gom.',
          _ => 'Không tải được lịch gom và bảng kê (${e.code}).',
        });
      }
    }
    final Map<String, Object?> m;
    if (fresh != null) {
      m = fresh;
    } else {
      final c = await _db.getMeta(_cacheKey);
      if (c == null) {
        throw CollectionError(
          'Cần có mạng để tải lịch gom và bảng kê lần đầu.',
        );
      }
      m = (jsonDecode(c) as Map).cast<String, Object?>();
    }
    final records = [
      for (final r in (m['records'] as List?) ?? const [])
        if (r is Map) r.cast<String, Object?>(),
    ];
    final d = deriveCollection(records);
    return CollectionData(
      pairs: (m['pairs'] as num?)?.toInt() ?? 0,
      schedules: d.schedules,
      statements: await _overlay(d.statements, records),
      fetchedAt: DateTime.fromMillisecondsSinceEpoch(m['at']! as int),
      stale: fresh == null,
    );
  }

  Future<Map<String, Object?>> _fetch() async {
    final pairs = await _api.getJson('/v1/bilateral/pairs');
    var active = 0;
    final records = <Object?>[];
    for (final p in (pairs['items'] as List?) ?? const []) {
      if (p is! Map) continue;
      if (p['active'] == true) active++;
      var after = 0;
      for (var page = 0; page < 100; page++) {
        final j = await _api.getJson(
          '/v1/bilateral/pairs/${p['pair_id']}/records',
          query: {'after': '$after', 'limit': '$_pageLimit'},
        );
        final items = (j['items'] as List?) ?? const [];
        records.addAll(items);
        after = (j['next_after'] as num?)?.toInt() ?? after;
        if (items.length < _pageLimit) break;
      }
    }
    return {
      'at': _clock.now().millisecondsSinceEpoch,
      'pairs': active,
      'records': records,
    };
  }

  /// Gắn mã lô (thửa đã đồng bộ) và lệnh phản hồi trên máy vào bảng kê.
  Future<List<CollectionStatement>> _overlay(
    List<BilateralStatement> statements,
    List<Map<String, Object?>> records,
  ) async {
    final plots = {
      for (final p in await _refs.list(RefEntity.plot))
        p.id: '${p.data['code'] ?? ''}',
    };
    final onLedger = {
      for (final r in records)
        if (r['record'] case final Map<Object?, Object?> x)
          x['confirmation_ref'],
    };
    final local = <String, ApiAction>{};
    for (final a in await _actions.ofKind(
      ApiActionKind.bilateralConfirmation,
    )) {
      // Theo seq: lệnh sau thay lệnh trước.
      if (a.body?['statement_ref'] case final String ref) local[ref] = a;
    }
    return [
      for (final s in statements)
        _withLocal(s, plots[s.plotRef] ?? '', local[s.ref], onLedger),
    ];
  }

  static CollectionStatement _withLocal(
    BilateralStatement s,
    String plotCode,
    ApiAction? a,
    Set<Object?> onLedger,
  ) {
    if (a == null) return CollectionStatement(statement: s, plotCode: plotCode);
    final b = a.body ?? const {};
    final sameRev = (b['statement_revision'] as num?)?.toInt() == s.revision;
    final failed = a.status == ApiActionStatus.failed;
    return CollectionStatement(
      statement: s,
      plotCode: plotCode,
      pendingOutcome: a.status == ApiActionStatus.pending && sameRev
          ? '${b['outcome']}'
          : null,
      localConfirmationRef: !failed && !onLedger.contains(b['confirmation_ref'])
          ? b['confirmation_ref'] as String?
          : null,
      rejected: failed && a.lastError != ActionQueue.supersededCode
          ? a.lastError
          : null,
    );
  }

  /// Xếp phản hồi vào hàng đợi (gửi ngay nếu có mạng, tự gửi khi có mạng lại):
  /// một bản ghi `htx_roll_confirmation` v1 cho revision đang xem.
  Future<ApiAction> respond(
    CollectionStatement s, {
    required String outcome,
    int? htxRolls,
    String reason = '',
  }) async {
    final err = validateCollectionResponse(
      outcome: outcome,
      mkgRolls: s.rolls,
      htxRolls: htxRolls,
      reason: reason,
      superseding: s.answeredCurrent,
    );
    if (err != null) throw CollectionError(err);
    final r = reason.trim();
    return _actions.enqueue(
      ApiActionKind.bilateralConfirmation,
      body: {
        'confirmation_ref': _ids.newId(),
        'statement_ref': s.ref,
        'statement_revision': s.revision,
        'htx_ref': s.statement.htxRef,
        'plot_ref': s.statement.plotRef,
        'mkg_rolls': s.rolls,
        'outcome': outcome,
        'htx_rolls': outcome == 'disputed' ? htxRolls : null,
        'reason': r.isEmpty ? null : r,
        'responded_at': _clock.now().toUtc().toIso8601String(),
        'supersedes_confirmation_ref':
            s.localConfirmationRef ?? s.response?.confirmationRef,
      },
    );
  }
}
