import 'dart:io';

import 'package:path_provider/path_provider.dart';

/// Journal de diagnostic écrit dans le container de l'app (`Documents/vt_debug.log`).
///
/// Le syslog relay iOS ne transporte pas les logs des processus tierces
/// (vérifié sur device : zéro ligne app dans deux captures complètes), ce
/// fichier est le seul canal de diagnostic lisible à distance via
/// `pymobiledevice3 apps pull`. Il complète les NSLog du VoiceTriggerManager.
class DebugLog {
  static File? _file;

  static Future<File> _logFile() async {
    if (_file != null) return _file!;
    final docs = await getApplicationDocumentsDirectory();
    _file = File('${docs.path}/vt_debug.log');
    return _file!;
  }

  /// Best-effort : le diagnostic ne doit jamais casser le flux d'urgence.
  static Future<void> write(String message) async {
    try {
      final f = await _logFile();
      final ts = DateTime.now().toIso8601String();
      await f.writeAsString('[$ts] [Dart] $message\n', mode: FileMode.append);
    } catch (_) {
      // Ignore: best-effort.
    }
  }
}