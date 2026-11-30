import 'package:agrigreen_htx/application/claim_service.dart';
import 'package:agrigreen_mobile/data/sync/sync_api.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'support/test_env.dart';

Map<String, Object?> _state({
  bool claimed = false,
  List<Map<String, Object?>> grants = const [],
}) => {
  'anchor': {
    'anchor_id': '01920000-0000-7000-8000-000000031801',
    'anchor_key': '1800318002',
    'mst': '1800318002',
    'temporary': false,
    'status': claimed ? 'claimed' : 'provisional',
    'created_by': 'kn',
    'org_ref': coopRef,
    'agreement_ref': null,
    'confirmation_status': claimed ? 'confirmed' : 'unconfirmed',
    'confirmation_label': claimed ? 'Đã xác nhận' : 'Chưa xác nhận',
    'claimed_at': null,
  },
  'agreement': {
    'offered': !claimed,
    'grantee_label': 'App Khuyến nông',
    'purpose_code': 'khuyen-nong',
    'template': [
      {'field_group': 'profile', 'group': 1, 'default': true, 'label': 'Hồ sơ'},
      {
        'field_group': 'production',
        'group': 2,
        'default': true,
        'label': 'Sản xuất',
      },
      {
        'field_group': 'representative',
        'group': 3,
        'default': false,
        'label': 'Đại diện',
      },
      {'field_group': 'plots', 'group': 3, 'default': false, 'label': 'Thửa'},
    ],
  },
  'grants': grants,
};

Map<String, Object?> _grant({bool revoked = false}) => {
  'grant_id': 'g-318',
  'status': revoked ? 'revoked' : 'active',
  'field_groups': ['profile', 'production', 'plots'],
  'agreement_ref': 'TTCS-KN/1800318002/20261001',
  'purpose_code': 'khuyen-nong',
  'valid_from': '2026-10-01T03:00:00Z',
  'valid_to': '2031-10-01T03:00:00Z',
  'approved_at': '2026-10-01T03:00:00Z',
  'revoked_at': revoked ? '2026-10-02T03:00:00Z' : null,
  'revoke_reason': revoked ? 'HTX dừng chia sẻ với KN' : null,
};

void main() {
  test('#318: chuẩn hóa mã số thuế như máy chủ', () {
    expect(normalizeMst('1800 318-002'), '1800318002');
    expect(normalizeMst('1800318002001'), '1800318002-001');
    expect(normalizeMst('1800318002000'), isNull);
    expect(normalizeMst('12345'), isNull);
  });

  testWidgets(
    '#318: quản lý HTX nhận quyền theo MST, ký thỏa thuận (nhóm 1–2 chọn sẵn, '
    'nhóm 3 tích riêng), MST lệch → báo lỗi, thu hồi cấp quyền; mất mạng → '
    'thông báo',
    (tester) async {
      final env = TestEnv(roles: const ['coop_manager'])..seed();
      final base = env.server.onGet!;
      var st = _state();
      var offline = false;
      env.server.onGet = (path, q) async {
        if (offline) throw NetworkException('offline');
        if (path == '/v1/htx-claim') return st;
        return base(path, q);
      };
      var mismatch = true;
      env.server.onSend = (method, path, body) async {
        if (path == '/v1/htx-claim') {
          if (mismatch) {
            mismatch = false;
            throw ApiException(422, 'cooperative.htx_anchor_mst_mismatch');
          }
          st = _state(claimed: true, grants: [_grant()]);
          return {'replayed': false};
        }
        if (path == '/v1/htx-claim/grants/g-318/revoke') {
          st = _state(claimed: true, grants: [_grant(revoked: true)]);
          return _grant(revoked: true);
        }
        return null;
      };
      await loginToHome(tester, env);
      await openTile(tester, 'Nhận quyền & chia sẻ');
      expect(find.text('Mã neo 1800318002'), findsOneWidget);
      expect(find.textContaining('Chưa xác nhận'), findsOneWidget);

      // MST sai dạng: chặn tại máy, không gọi máy chủ.
      await tester.enterText(find.byKey(const ValueKey('claim-mst')), '12345');
      await tapOn(tester, find.byKey(const ValueKey('claim-submit')));
      expect(find.text(msgClaimMst), findsOneWidget);
      expect(env.server.sendCalls, isEmpty);

      // Chưa ký: nhóm khóa; nhóm 1–2 chọn sẵn.
      CheckboxListTile box(String g) => tester.widget<CheckboxListTile>(
        find.byKey(ValueKey('claim-group-$g')),
      );
      expect(box('profile').value, isTrue);
      expect(box('production').value, isTrue);
      expect(box('plots').value, isFalse);
      expect(box('plots').onChanged, isNull);

      await tester.drag(find.byType(ListView), const Offset(0, 3000));
      await settle(tester);
      await tester.enterText(
        find.byKey(const ValueKey('claim-mst')),
        '1800 318 002',
      );
      await tapOn(tester, find.byKey(const ValueKey('claim-sign')));
      await tapOn(tester, find.byKey(const ValueKey('claim-group-plots')));
      await tapText(tester, 'Nhận quyền và ký thỏa thuận');
      expect(
        find.text('Mã số thuế không khớp mã số thuế của HTX đã được lập.'),
        findsOneWidget,
      );
      await settle(tester, 80);

      await tapText(tester, 'Nhận quyền và ký thỏa thuận');
      final call = env.server.sendCalls.last;
      expect(call.$1, 'POST');
      expect(call.$2, '/v1/htx-claim');
      expect(call.$3, startsWith('htx-claim:'));
      expect(call.$4, {
        'mst': '1800318002',
        'agreement': {
          'accepted': true,
          'field_groups': ['profile', 'production', 'plots'],
        },
      });
      expect(env.server.sendCalls.first.$3, isNot(call.$3)); // khóa mới mỗi lần
      await settle(tester);
      expect(find.textContaining('Đã xác nhận'), findsOneWidget);
      expect(find.byKey(const ValueKey('claim-mst')), findsNothing);
      expect(find.text('TTCS-KN/1800318002/20261001'), findsOneWidget);
      expect(
        find.textContaining(
          'Hồ sơ HTX, Số liệu sản xuất tổng hợp, Danh sách thửa',
        ),
        findsOneWidget,
      );

      // Thu hồi: lý do ngắn → báo lỗi; đủ → đã thu hồi.
      await tapOn(tester, find.byKey(const ValueKey('revoke-g-318')));
      await tester.enterText(
        find.byKey(const ValueKey('revoke-reason')),
        'ngắn',
      );
      await tapOn(tester, find.widgetWithText(FilledButton, 'Thu hồi'));
      expect(find.text(msgRevokeReason), findsOneWidget);
      await settle(tester, 80);
      await tapOn(tester, find.byKey(const ValueKey('revoke-g-318')));
      await tester.enterText(
        find.byKey(const ValueKey('revoke-reason')),
        'HTX dừng chia sẻ với KN',
      );
      await tapOn(tester, find.widgetWithText(FilledButton, 'Thu hồi'));
      expect(env.server.sendCalls.last.$2, '/v1/htx-claim/grants/g-318/revoke');
      expect(env.server.sendCalls.last.$4, {
        'reason': 'HTX dừng chia sẻ với KN',
      });
      await settle(tester);
      expect(find.textContaining('Đã thu hồi'), findsWidgets);
      expect(find.byKey(const ValueKey('revoke-g-318')), findsNothing);

      // Mất mạng: màn báo cần mạng.
      offline = true;
      await tester.pageBack();
      await settle(tester);
      await openTile(tester, 'Nhận quyền & chia sẻ');
      expect(find.textContaining('Cần có mạng'), findsOneWidget);
      await finish(tester);
    },
  );
}
