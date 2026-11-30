import 'package:agrigreen_htx/application/claim_service.dart';
import 'package:agrigreen_mobile/core/ids.dart';
import 'package:agrigreen_mobile/data/sync/sync_api.dart';
import 'package:flutter_test/flutter_test.dart';

import '../integration_test/support/mock_api_server.dart';

/// #318 qua HTTP thật (HttpSyncApi ↔ máy chủ giả trong tiến trình): nhận quyền
/// gửi đúng thân + Idempotency-Key, MST lệch → thông báo, thu hồi; mất mạng →
/// "cần có mạng".
void main() {
  test('#318: nhận quyền + ký thỏa thuận + thu hồi qua HTTP', () async {
    final server = await MockApiServer.start();
    addTearDown(server.close);
    server.htxClaim = htxClaimSeed();
    final svc = ClaimService(
      api: HttpSyncApi(
        baseUrl: server.baseUrl,
        accessToken: () async => 'token',
        timeout: const Duration(seconds: 5),
      ),
      ids: UuidV7Generator(),
    );

    var st = await svc.load();
    expect(st.offered, isTrue);
    expect(st.claimed, isFalse);
    expect(st.template.where((t) => t.isDefault).map((t) => t.fieldGroup), [
      'profile',
      'production',
    ]);

    await expectLater(
      svc.claim(mst: '1800318009', sign: true, groups: ['profile']),
      throwsA(
        isA<ClaimException>().having(
          (e) => e.message,
          'message',
          contains('không khớp'),
        ),
      ),
    );
    await svc.claim(
      mst: '1800 318 002',
      sign: true,
      groups: ['profile', 'production', 'plots'],
    );
    final (path, idem, body) = server.htxClaimCalls.last;
    expect(path, '/v1/htx-claim');
    expect(idem, startsWith('htx-claim:'));
    expect(body, {
      'mst': '1800318002',
      'agreement': {
        'accepted': true,
        'field_groups': ['profile', 'production', 'plots'],
      },
    });

    st = await svc.load();
    expect(st.claimed, isTrue);
    expect(st.offered, isFalse);
    final g = st.grants.single;
    expect(g.active, isTrue);
    expect(g.agreementRef, 'TTCS-KN/1800318002/20261130');

    await svc.revoke(g.grantId, 'HTX dừng chia sẻ với KN');
    expect(server.htxClaimCalls.last.$1, '/v1/htx-claim/grants/g-1/revoke');
    st = await svc.load();
    expect(st.grants.single.active, isFalse);
    expect(st.grants.single.revokeReason, 'HTX dừng chia sẻ với KN');

    server.offline = true;
    await expectLater(
      svc.load(),
      throwsA(
        isA<ClaimException>().having(
          (e) => e.message,
          'message',
          contains('Cần có mạng'),
        ),
      ),
    );
  });
}
