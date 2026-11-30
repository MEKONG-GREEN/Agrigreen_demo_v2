import 'dart:convert';

import 'package:agrigreen_mobile/data/auth/oidc_client.dart';
import 'package:flutter_test/flutter_test.dart';

/// JWT không ký (chỉ payload) cho kiểm claim `aud`.
String jwt(Map<String, dynamic> claims) {
  String part(Object o) =>
      base64Url.encode(utf8.encode(jsonEncode(o))).replaceAll('=', '');
  return '${part({'alg': 'RS256'})}.${part(claims)}.sig';
}

void main() {
  // #333 (D-44): app hiện trường MKG kiểm token mang audience riêng của api-internal.
  group('accessTokenHasAudience', () {
    const internal = 'agrigreen-api-internal';

    test('aud là chuỗi hoặc mảng có audience → đúng', () {
      expect(accessTokenHasAudience(jwt({'aud': internal}), internal), isTrue);
      expect(
        accessTokenHasAudience(
          jwt({
            'aud': ['account', internal],
          }),
          internal,
        ),
        isTrue,
      );
    });

    test('token của client lõi (aud agrigreen-api) → sai', () {
      expect(
        accessTokenHasAudience(jwt({'aud': 'agrigreen-api'}), internal),
        isFalse,
      );
      expect(
        accessTokenHasAudience(
          jwt({
            'aud': ['agrigreen-api', 'account'],
          }),
          internal,
        ),
        isFalse,
      );
      expect(accessTokenHasAudience(jwt({'sub': 'x'}), internal), isFalse);
    });

    test('token hỏng → sai, không ném lỗi', () {
      expect(accessTokenHasAudience('khong-phai-jwt', internal), isFalse);
      expect(accessTokenHasAudience('a.%%%.c', internal), isFalse);
      expect(
        accessTokenHasAudience(
          'a.${base64Url.encode(utf8.encode('[1]'))}.c',
          internal,
        ),
        isFalse,
      );
    });
  });
}
