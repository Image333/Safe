import 'dart:convert';

import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:safeg/core/storage/auth_storage.dart';

String _jwtExpiringAt(DateTime expiry) {
  String encode(Map<String, Object> json) =>
      base64Url.encode(utf8.encode(jsonEncode(json))).replaceAll('=', '');
  final exp = expiry.millisecondsSinceEpoch ~/ 1000;
  return '${encode({'alg': 'HS256'})}.${encode({'exp': exp})}.signature';
}

void main() {
  setUp(() => FlutterSecureStorage.setMockInitialValues({}));

  test('un token non expiré est considéré comme connecté', () async {
    final storage = AuthStorage();
    await storage.saveToken(
      _jwtExpiringAt(DateTime.now().add(const Duration(hours: 1))),
    );

    expect(await storage.hasToken(), isTrue);
  });

  test('un token expiré déconnecte et efface la session', () async {
    final storage = AuthStorage();
    await storage.saveToken(
      _jwtExpiringAt(DateTime.now().subtract(const Duration(minutes: 1))),
    );
    await storage.saveEmail('a@b.fr');

    expect(await storage.hasToken(), isFalse);
    expect(await storage.getToken(), isNull);
    expect(await storage.getEmail(), isNull);
  });
}
