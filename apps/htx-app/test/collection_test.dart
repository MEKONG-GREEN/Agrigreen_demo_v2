import 'package:agrigreen_htx/domain/collection.dart';
import 'package:agrigreen_mobile/core/ids.dart';
import 'package:agrigreen_mobile/data/actions/action_queue.dart';
import 'package:agrigreen_mobile/data/sync/sync_api.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'support/test_env.dart';

const _pair = '01920000-0000-7000-8000-00000000d001';
const _sched = '01920000-0000-7000-8000-00000000c401';
const _stmt1 = '01920000-0000-7000-8000-00000000c501';
const _stmt2 = '01920000-0000-7000-8000-00000000c502';
const _conf2 = '01920000-0000-7000-8000-00000000c602';
const _path = '/v1/bilateral/confirmations';

/// Sổ song phương giả của một cặp (MKG ↔ HTX) theo `GET
/// /v1/bilateral/pairs/{id}/records`: máy chủ ghi thêm bản ghi
/// `htx_roll_confirmation` khi nhận `POST /v1/bilateral/confirmations`.
class _Ledger {
  _Ledger() {
    Map<String, Object?> sched(int rev, String status) => {
      'schedule_ref': _sched,
      'htx_ref': coopRef,
      'commune_code': '31117',
      'window_from': '2026-10-01',
      'window_to': '2026-10-05',
      'status': status,
      'revision': rev,
    };
    add('collection_schedule', 'a', sched(1, 'planned'));
    add('collection_schedule', 'a', sched(3, 'in_progress'));
    add('roll_count_statement', 'a', _statement(_stmt1, plotRef, 1, 120));
    // Lô T2: HTX đã xác nhận bản 1, MKG sửa thành bản 2.
    add('roll_count_statement', 'a', _statement(_stmt2, plot2Ref, 1, 90));
    add('htx_roll_confirmation', 'b', {
      'confirmation_ref': _conf2,
      'statement_ref': _stmt2,
      'statement_revision': 1,
      'htx_ref': coopRef,
      'plot_ref': plot2Ref,
      'mkg_rolls': 90,
      'outcome': 'confirmed',
      'htx_rolls': null,
      'reason': null,
      'responded_at': '2026-09-29T05:00:00Z',
      'supersedes_confirmation_ref': null,
    });
    add('roll_count_statement', 'a', _statement(_stmt2, plot2Ref, 2, 88));
  }

  final records = <Map<String, Object?>>[];
  bool offline = false;

  static Map<String, Object?> _statement(
    String ref,
    String plot,
    int rev,
    int n,
  ) => {
    'statement_ref': ref,
    'schedule_ref': _sched,
    'htx_ref': coopRef,
    'plot_ref': plot,
    'season_ref': null,
    'collected_on': '2026-09-29',
    'rolls': n,
    'revision': rev,
  };

  void add(String contract, String side, Map<String, Object?> record) {
    final n = records.length + 1;
    records.add({
      'id': '01920000-0000-7000-8000-0000000e${n.toString().padLeft(4, '0')}',
      'pair_id': _pair,
      'seq': n,
      'contract': '$contract.v1',
      'author_side': side,
      'record': record,
      'recorded_at': '2026-09-29T${n.toString().padLeft(2, '0')}:00:00Z',
    });
  }

  void install(TestEnv env) {
    final base = env.server.onGet!;
    env.server.onGet = (path, query) async {
      if (!path.startsWith('/v1/bilateral/')) return base(path, query);
      if (offline) throw NetworkException('offline');
      if (path == '/v1/bilateral/pairs') {
        return {
          'items': [
            {
              'pair_id': _pair,
              'htx_ref': coopRef,
              'counterparty_tenant_id': '0199c8a0-0000-7000-8000-00000000a330',
              'active': true,
              'since': '2026-09-01T00:00:00Z',
              'terminated_at': null,
            },
          ],
        };
      }
      expect(path, '/v1/bilateral/pairs/$_pair/records');
      final after = int.parse(query!['after']!);
      final items = [
        for (final r in records)
          if ((r['seq']! as int) > after) r,
      ];
      return {
        'items': items,
        'next_after': items.isEmpty ? after : items.last['seq'],
      };
    };
    env.server.onPost = (path, body) async {
      if (path != _path) return null;
      add('htx_roll_confirmation', 'b', body!);
      return records.last;
    };
  }
}

void main() {
  test('RB-6 chiều mua (G3-2): quy tắc phản hồi giống máy chủ', () {
    String? v(String o, int? n, String r, {bool sup = false}) =>
        validateCollectionResponse(
          outcome: o,
          mkgRolls: 120,
          htxRolls: n,
          reason: r,
          superseding: sup,
        );
    expect(v('confirmed', null, ''), isNull);
    expect(v('disputed', null, 'Đếm lại thiếu cuộn'), msgDisputeRolls);
    expect(v('disputed', 120, 'Đếm lại thiếu cuộn'), msgDisputeSame);
    expect(v('disputed', 118, ''), msgReasonLength);
    expect(v('disputed', 118, 'gọi 0912345678 nhé'), msgNoPii);
    expect(v('disputed', 118, 'Đếm lại thiếu cuộn'), isNull);
    expect(v('confirmed', null, '', sup: true), msgSupersede);
  });

  test('#337: dựng lịch gom / bảng kê hiện hành từ bản ghi của cặp', () {
    final d = deriveCollection(_Ledger().records.reversed.toList());
    expect(d.schedules.single.revision, 3);
    expect(d.schedules.single.statusLabel, 'Đang gom');
    final byRef = {for (final s in d.statements) s.ref: s};
    expect(byRef[_stmt1]!.rolls, 120);
    expect(byRef[_stmt1]!.response, isNull);
    expect(byRef[_stmt2]!.revision, 2);
    expect(byRef[_stmt2]!.rolls, 88);
    expect(byRef[_stmt2]!.response!.revision, 1);
    expect(byRef[_stmt2]!.response!.confirmationRef, _conf2);
  });

  testWidgets(
    '#337 (G3-2): quản lý HTX xem lịch gom + bảng kê trên sổ song phương, '
    'tranh chấp khi mất mạng → "Đang chờ gửi" rồi tự gửi '
    'POST /v1/bilateral/confirmations (htx_roll_confirmation v1)',
    (tester) async {
      final env = TestEnv(roles: const ['coop_manager'])..seed();
      final ledger = _Ledger()..install(env);
      final s = await loginToHome(tester, env);
      await openTile(tester, 'Thu gom rơm MKG');
      await settle(tester);
      expect(find.text('2026-10-01 → 2026-10-05'), findsOneWidget);
      expect(find.textContaining('Đang gom'), findsOneWidget);
      expect(find.text('Lô T1 · 120 cuộn'), findsOneWidget);
      expect(find.textContaining('Chờ HTX xác nhận'), findsOneWidget);
      expect(find.text('Lô T2 · 88 cuộn'), findsOneWidget);
      expect(
        find.textContaining('MKG đã sửa — cần xác nhận lại'),
        findsOneWidget,
      );
      expect(find.textContaining('Ngoại tuyến'), findsNothing);

      // Mất mạng: đọc bản đệm, lệnh phản hồi nằm trong hàng đợi.
      ledger.offline = true;
      env.server.failNextActions = 100;
      await tapText(tester, 'Lô T1 · 120 cuộn');
      await tapText(tester, 'Tranh chấp — HTX đếm khác');
      await tester.enterText(
        find.byKey(const ValueKey('collection-rolls')),
        '120',
      );
      await tester.enterText(
        find.byKey(const ValueKey('collection-reason')),
        'Đếm lại tại ruộng thiếu hai cuộn',
      );
      await tapText(tester, 'Gửi tranh chấp');
      expect(find.text(msgDisputeSame), findsOneWidget);
      await tester.enterText(
        find.byKey(const ValueKey('collection-rolls')),
        '118',
      );
      await tapText(tester, 'Gửi tranh chấp');
      await settle(tester);

      final a = (await s.actions.ofKind(ApiActionKind.bilateralConfirmation))
          .single;
      expect(a.status, ApiActionStatus.pending);
      expect(a.path, _path);
      final ref = a.body!['confirmation_ref']! as String;
      expect(isUuidV7(ref), isTrue);
      expect(a.body, {
        'confirmation_ref': ref,
        'statement_ref': _stmt1,
        'statement_revision': 1,
        'htx_ref': coopRef,
        'plot_ref': plotRef,
        'mkg_rolls': 120,
        'outcome': 'disputed',
        'htx_rolls': 118,
        'reason': 'Đếm lại tại ruộng thiếu hai cuộn',
        'responded_at': env.clock.now().toUtc().toIso8601String(),
        'supersedes_confirmation_ref': null,
      });
      expect(find.textContaining('Ngoại tuyến'), findsOneWidget);
      expect(
        find.descendant(
          of: find.byKey(const ValueKey('stmt-$_stmt1')),
          matching: find.textContaining('Đang chờ gửi'),
        ),
        findsOneWidget,
      );

      // Có mạng lại: lệnh tự gửi, sổ có bản ghi phản hồi.
      ledger.offline = false;
      env.server.failNextActions = 0;
      await s.sync.syncOnce(force: true);
      expect((await s.actions.byId(a.id))!.status, ApiActionStatus.done);
      expect(env.server.actionEffects[_path], 1);
      expect(ledger.records.last['record'], a.body);
      final d = await s.collection.load();
      final st1 = d.statements.firstWhere((x) => x.ref == _stmt1);
      expect(st1.stateLabel, 'Đang tranh chấp (HTX đếm 118 cuộn)');
      expect(st1.localConfirmationRef, isNull);
      await finish(tester);
    },
  );

  testWidgets('#337: xác nhận bản sửa của MKG thay phản hồi cũ; máy chủ từ '
      'chối → hiện mã lỗi', (tester) async {
    final env = TestEnv(roles: const ['coop_manager'])..seed();
    _Ledger().install(env);
    final s = await loginToHome(tester, env);
    var d = await s.collection.load();
    final st2 = d.statements.firstWhere((x) => x.ref == _stmt2);
    expect(st2.answeredCurrent, isFalse);
    await s.collection.respond(st2, outcome: 'confirmed');
    final a = (await s.actions.ofKind(ApiActionKind.bilateralConfirmation))
        .single;
    expect(a.body!['statement_revision'], 2);
    expect(a.body!['mkg_rolls'], 88);
    expect(a.body!['supersedes_confirmation_ref'], _conf2);
    expect(a.body!['reason'], isNull);

    // Phản hồi lại cùng revision khi lệnh trước còn chờ: phải ghi lý do.
    d = await s.collection.load();
    final again = d.statements.firstWhere((x) => x.ref == _stmt2);
    expect(again.stateLabel, 'Đang chờ gửi');
    await expectLater(
      s.collection.respond(again, outcome: 'confirmed'),
      throwsA(isA<Object>().having((e) => '$e', 'message', msgSupersede)),
    );

    env.server.actionErrors[_path] = (
      422,
      'cooperative.bilateral_rolls_mismatch',
    );
    await s.sync.syncOnce(force: true);
    d = await s.collection.load();
    final rej = d.statements.firstWhere((x) => x.ref == _stmt2);
    expect(rej.rejected, 'cooperative.bilateral_rolls_mismatch');
    expect(rej.pendingOutcome, isNull);
    expect(rej.stateLabel, 'MKG đã sửa — cần xác nhận lại');
    await finish(tester);
  });
}
