import 'dart:convert';

import 'package:flutter_secure_storage/flutter_secure_storage.dart';

/// Service de stockage sécurisé pour les données d'authentification
class AuthStorage {
  static const _tokenKey = 'auth_token';
  static const _userIdKey = 'user_id';
  static const _emailKey = 'user_email';

  final FlutterSecureStorage _storage;

  AuthStorage({FlutterSecureStorage? storage})
      : _storage = storage ?? const FlutterSecureStorage();

  /// Sauvegarde le token JWT
  Future<void> saveToken(String token) async {
    await _storage.write(key: _tokenKey, value: token);
  }

  /// Récupère le token JWT
  Future<String?> getToken() async {
    return await _storage.read(key: _tokenKey);
  }

  /// Sauvegarde l'ID utilisateur
  Future<void> saveUserId(int userId) async {
    await _storage.write(key: _userIdKey, value: userId.toString());
  }

  /// Récupère l'ID utilisateur
  Future<int?> getUserId() async {
    final value = await _storage.read(key: _userIdKey);
    return value != null ? int.tryParse(value) : null;
  }

  /// Sauvegarde l'email utilisateur
  Future<void> saveEmail(String email) async {
    await _storage.write(key: _emailKey, value: email);
  }

  /// Récupère l'email utilisateur
  Future<String?> getEmail() async {
    return await _storage.read(key: _emailKey);
  }

  /// Vérifie si l'utilisateur est authentifié avec un token encore valide
  Future<bool> hasToken() async {
    final token = await getToken();
    if (token == null || token.isEmpty) return false;
    if (_isExpired(token)) {
      await clear();
      return false;
    }
    return true;
  }

  /// Lit le champ `exp` du JWT (le backend le fait expirer après 24 h).
  bool _isExpired(String token) {
    try {
      final parts = token.split('.');
      if (parts.length != 3) return false;
      final payload = jsonDecode(
        utf8.decode(base64Url.decode(base64Url.normalize(parts[1]))),
      );
      final exp = payload is Map ? payload['exp'] : null;
      if (exp is! num) return false;
      final expiry = DateTime.fromMillisecondsSinceEpoch(exp.toInt() * 1000);
      return DateTime.now().isAfter(expiry);
    } catch (_) {
      return false;
    }
  }

  /// Supprime toutes les données d'authentification
  Future<void> clear() async {
    await Future.wait([
      _storage.delete(key: _tokenKey),
      _storage.delete(key: _userIdKey),
      _storage.delete(key: _emailKey),
    ]);
  }

  /// Supprime tout le storage
  Future<void> clearAll() async {
    await _storage.deleteAll();
  }
}
