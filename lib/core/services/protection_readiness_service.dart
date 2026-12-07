import 'dart:io';

import 'package:geolocator/geolocator.dart';
import 'package:permission_handler/permission_handler.dart';

import 'voice_trigger_service.dart';

/// Une vérification nécessaire au bon fonctionnement de la protection.
class ProtectionCheck {
  final String label;
  final bool ok;

  /// Sans ce point, la protection ne peut pas fonctionner (ex : micro).
  final bool required;

  /// Explication affichée quand [ok] est faux.
  final String hint;

  const ProtectionCheck({
    required this.label,
    required this.ok,
    required this.required,
    required this.hint,
  });
}

class ProtectionReadiness {
  final List<ProtectionCheck> checks;

  const ProtectionReadiness(this.checks);

  bool get allOk => checks.every((c) => c.ok);

  /// La protection peut s'activer : tous les points obligatoires sont OK.
  bool get canProtect => checks.where((c) => c.required).every((c) => c.ok);

  List<ProtectionCheck> get issues => checks.where((c) => !c.ok).toList();
}

/// Vérifie (et demande si besoin) le micro, la localisation et, si le
/// mot-clé vocal est armé, la reconnaissance vocale.
class ProtectionReadinessService {
  final VoiceTriggerService _voiceTriggerService;

  ProtectionReadinessService({VoiceTriggerService? voiceTriggerService})
      : _voiceTriggerService = voiceTriggerService ?? VoiceTriggerService();

  /// [request] : affiche les demandes d'autorisation iOS/Android pour les
  /// autorisations encore jamais demandées.
  Future<ProtectionReadiness> check({
    required bool keywordArmed,
    bool request = true,
  }) async {
    final checks = <ProtectionCheck>[
      await _checkMicrophone(request),
      await _checkLocation(request),
      if (keywordArmed && Platform.isIOS) await _checkSpeech(request),
    ];
    return ProtectionReadiness(checks);
  }

  Future<ProtectionCheck> _checkMicrophone(bool request) async {
    var status = await Permission.microphone.status;
    if (request && !status.isGranted && !status.isPermanentlyDenied) {
      status = await Permission.microphone.request();
    }
    return ProtectionCheck(
      label: 'Micro',
      ok: status.isGranted,
      required: true,
      hint: 'Indispensable pour enregistrer l\'audio d\'urgence.',
    );
  }

  Future<ProtectionCheck> _checkLocation(bool request) async {
    if (!await Geolocator.isLocationServiceEnabled()) {
      return const ProtectionCheck(
        label: 'Localisation',
        ok: false,
        required: false,
        hint: 'Le GPS est désactivé : activez-le dans Réglages > Confidentialité > Service de localisation.',
      );
    }
    var permission = await Geolocator.checkPermission();
    if (request && permission == LocationPermission.denied) {
      permission = await Geolocator.requestPermission();
    }
    final ok = permission == LocationPermission.whileInUse ||
        permission == LocationPermission.always;
    return ProtectionCheck(
      label: 'Localisation',
      ok: ok,
      required: false,
      hint: 'Vos contacts ne recevront pas votre position avec l\'alerte.',
    );
  }

  Future<ProtectionCheck> _checkSpeech(bool request) async {
    var ok = await _voiceTriggerService.checkSpeechPermission();
    if (!ok && request) {
      ok = await _voiceTriggerService.requestSpeechPermission();
    }
    return ProtectionCheck(
      label: 'Reconnaissance vocale',
      ok: ok,
      required: false,
      hint: 'Le mot-clé vocal ne pourra pas déclencher l\'alerte.',
    );
  }
}
