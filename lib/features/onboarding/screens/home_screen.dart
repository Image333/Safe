import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import '../../../core/theme/app_theme.dart';
import '../../../core/router/app_router.dart';
import '../../../core/services/auth_service.dart';
import '../../../core/services/api_service.dart';
import '../../../core/services/emergency_audio_service.dart';
import '../../../core/services/voice_trigger_service.dart';
import '../../../core/services/native_volume_trigger_service.dart';
import '../../../core/services/audio_history_service.dart';
import '../../../core/services/audio_sync_service.dart';
import '../../../core/services/location_service.dart';
import '../../../core/services/protection_readiness_service.dart';
import 'package:permission_handler/permission_handler.dart' show openAppSettings;
import '../../settings/auth_bottom_sheet.dart';

class HomeScreen extends StatefulWidget {
  const HomeScreen({super.key});
  @override
  State<HomeScreen> createState() => _HomeScreenState();
}

class _HomeScreenState extends State<HomeScreen>
    with TickerProviderStateMixin, WidgetsBindingObserver {
  bool _isProtected = false;
  bool _alertSent = false;
  String? _alertFeedback;
  bool _isRecordingClip = false;
  bool _voiceArmed = false;
  bool _voiceActive = false;
  List<ProtectionCheck> _readinessIssues = [];
  String? _lastClipPath;
  int _audioClipsCount = 0;
  bool _isAuthenticated = true; // masqué par défaut le temps du check
  bool _accountBannerDismissed = false;

  final VoiceTriggerService _voiceTriggerService = VoiceTriggerService();
  final EmergencyAudioService _emergencyAudioService = EmergencyAudioService();
  late final NativeVolumeTriggerService _nativeVolumeTriggerService;
  final AudioHistoryService _audioHistoryService = AudioHistoryService();
  final AudioSyncService _audioSyncService = AudioSyncService();
  final AuthService _authService = AuthService();
  final ApiService _apiService = ApiService();
  final LocationService _locationService = LocationService();

  // Animations de pulsation
  late AnimationController _pulseController1;
  late AnimationController _pulseController2;
  late Animation<double> _pulseAnim1;
  late Animation<double> _pulseAnim2;

  // Animation du bouton pressé
  late AnimationController _pressController;
  late Animation<double> _pressAnim;

  @override
  void initState() {
    super.initState();

    // Initialise le service natif de volume
    _nativeVolumeTriggerService = NativeVolumeTriggerService(_emergencyAudioService);

    _pulseController1 = AnimationController(
      vsync: this,
      duration: const Duration(milliseconds: 1800),
    )..repeat(reverse: false);

    _pulseController2 = AnimationController(
      vsync: this,
      duration: const Duration(milliseconds: 1800),
    )..repeat(reverse: false);

    // Décalage de la 2e vague
    Future.delayed(const Duration(milliseconds: 600), () {
      if (mounted) _pulseController2.forward();
    });

    _pulseAnim1 = Tween<double>(begin: 0.0, end: 1.0).animate(
      CurvedAnimation(parent: _pulseController1, curve: Curves.easeOut),
    );
    _pulseAnim2 = Tween<double>(begin: 0.0, end: 1.0).animate(
      CurvedAnimation(parent: _pulseController2, curve: Curves.easeOut),
    );

    _pressController = AnimationController(
      vsync: this,
      duration: const Duration(milliseconds: 120),
    );
    _pressAnim = Tween<double>(begin: 1.0, end: 0.92).animate(
      CurvedAnimation(parent: _pressController, curve: Curves.easeInOut),
    );

    _loadAudioClipsCount();
    _checkAuthStatus();
    _bindVoiceTriggerCallbacks();
    WidgetsBinding.instance.addObserver(this);
    _loadVoiceState();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed) {
      _loadVoiceState();
      _loadAudioClipsCount();
      // L'utilisateur revient peut-être des Réglages : on met à jour l'état
      if (_isProtected) _checkProtectionReadiness(request: false);
    }
  }

  /// Vérifie micro, localisation et (si mot-clé armé) reconnaissance vocale.
  Future<ProtectionReadiness> _checkProtectionReadiness({bool request = true}) async {
    final readiness = await ProtectionReadinessService(
      voiceTriggerService: _voiceTriggerService,
    ).check(keywordArmed: _voiceArmed, request: request);
    if (mounted) setState(() => _readinessIssues = readiness.issues);
    return readiness;
  }

  Future<void> _showReadinessDialog(ProtectionReadiness readiness) {
    return showDialog<void>(
      context: context,
      builder: (dialogContext) => AlertDialog(
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(20)),
        title: Text(
          readiness.canProtect ? 'Protection limitée' : 'Protection impossible',
          style: const TextStyle(fontSize: 18, fontWeight: FontWeight.bold, color: AppColors.navy),
        ),
        content: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            for (final c in readiness.checks)
              Padding(
                padding: const EdgeInsets.only(bottom: 12),
                child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
                  Icon(
                    c.ok ? Icons.check_circle : Icons.cancel,
                    color: c.ok ? AppColors.green : AppColors.red,
                    size: 20,
                  ),
                  const SizedBox(width: 10),
                  Expanded(child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                    Text(c.label, style: const TextStyle(fontWeight: FontWeight.w600, color: AppColors.gray)),
                    if (!c.ok)
                      Text(c.hint, style: const TextStyle(fontSize: 12, color: AppColors.grayMid, height: 1.4)),
                  ])),
                ]),
              ),
          ],
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(dialogContext),
            child: const Text('Plus tard', style: TextStyle(color: AppColors.grayMid)),
          ),
          ElevatedButton(
            onPressed: () {
              Navigator.pop(dialogContext);
              openAppSettings();
            },
            child: const Text('Ouvrir les réglages'),
          ),
        ],
      ),
    );
  }

  /// Recharge l'état de la surveillance vocale (armée + micro réellement actif)
  /// pour synchroniser la bannière d'accueil avec les réglages et le natif iOS.
  Future<void> _loadVoiceState() async {
    final config = await _voiceTriggerService.getConfig();
    bool active = false;
    if (config.armed) {
      active = await _voiceTriggerService.isNativeActivelyListening();
      active = active || _voiceTriggerService.speechService.isListening;
    }
    if (!mounted) return;
    setState(() {
      _voiceArmed = config.armed;
      _voiceActive = active;
    });
  }

  /// Synchronise l'état de l'accueil avec le moteur vocal : quand le mot-clé
  /// déclenche un enregistrement, on rafraîchit le compteur et on informe l'user.
  void _bindVoiceTriggerCallbacks() {
    _voiceTriggerService.onRecordingStarted = () {
      if (!mounted) return;
      setState(() => _isRecordingClip = true);
    };
    _voiceTriggerService.onRecordingSynced = (filePath, syncResult) async {
      if (!mounted) return;
      setState(() {
        _isRecordingClip = false;
        _lastClipPath = filePath;
      });
      await _loadAudioClipsCount();
      await _loadVoiceState();
      if (!mounted) return;

      final message = syncResult.uploaded
          ? 'Mot-clé détecté • clip synchronisé.'
          : syncResult.errorMessage != null
              ? 'Mot-clé détecté • clip local (sync: ${syncResult.errorMessage}).'
              : 'Mot-clé détecté • clip enregistré.';
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          backgroundColor:
              syncResult.uploaded ? AppColors.green : AppColors.navy,
          behavior: SnackBarBehavior.floating,
          shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
          content: Text(
            message,
            style: const TextStyle(color: AppColors.white),
          ),
        ),
      );
    };
    _voiceTriggerService.onError = (msg) {
      if (!mounted) return;
      setState(() => _isRecordingClip = false);
    };
  }

  Future<void> _checkAuthStatus() async {
    final loggedIn = await AuthService().isAuthenticated();
    if (mounted) {
      setState(() => _isAuthenticated = loggedIn);
    }
  }

  Future<void> _openCreateAccount() async {
    await AuthBottomSheet.show(context, initialMode: AuthMode.register);
    await _checkAuthStatus();
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    _pulseController1.dispose();
    _pulseController2.dispose();
    _pressController.dispose();
    _nativeVolumeTriggerService.dispose();
    _emergencyAudioService.dispose();
    super.dispose();
  }

  Future<void> _loadAudioClipsCount() async {
    final count = await _audioHistoryService.getAudioClipsCount();
    if (mounted) {
      setState(() => _audioClipsCount = count);
    }
  }
  Future<void> _toggleProtection(bool enabled) async {
    if (enabled) {
      final readiness = await _checkProtectionReadiness();
      if (!mounted) return;
      if (!readiness.allOk) await _showReadinessDialog(readiness);
      if (!mounted || !readiness.canProtect) return;
    } else {
      setState(() => _readinessIssues = []);
    }

    setState(() => _isProtected = enabled);

    if (enabled) {
      try {
        _nativeVolumeTriggerService.startListening(
          onTriplePress: () {
            // Appelé quand une triple pression est détectée
            if (mounted) {
              _triggerAlert(trigger: 'volume');
            }
          },
        );
        if (mounted) {
          ScaffoldMessenger.of(context).showSnackBar(
            SnackBar(
              backgroundColor: AppColors.green,
              behavior: SnackBarBehavior.floating,
              shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
              content: const Row(children: [
                Icon(Icons.shield_outlined, color: AppColors.white),
                SizedBox(width: 10),
                Flexible(
                  child: Text(
                    'Protection activée - Appuyez 3× sur Volume +',
                    style: TextStyle(color: AppColors.white, fontWeight: FontWeight.w600),
                  ),
                ),
              ]),
            ),
          );
        }
      } catch (e) {
        if (mounted) {
          setState(() => _isProtected = false);
          ScaffoldMessenger.of(context).showSnackBar(
            SnackBar(
              backgroundColor: AppColors.red,
              behavior: SnackBarBehavior.floating,
              shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
              content: Text(
                'Erreur: $e',
                style: const TextStyle(color: AppColors.white),
              ),
            ),
          );
        }
      }
    } else {
      _nativeVolumeTriggerService.stopListening();
    }
  }



  void _onAlertPressed() async {
    // Animation pression
    await _pressController.forward();
    await _pressController.reverse();

    if (!_alertSent) {
      _showCountdown();
    }
  }

  void _showCountdown() {
    int countdown = 3;
    showDialog(
      context: context,
      barrierDismissible: false,
      barrierColor: Colors.black87,
      builder: (ctx) {
        return StatefulBuilder(builder: (ctx, setLocal) {
          // Lance le compte à rebours
          Future.delayed(const Duration(seconds: 1), () {
            if (!ctx.mounted) return;
            setLocal(() => countdown--);
            if (countdown <= 0) {
              Navigator.of(ctx).pop();
              _triggerAlert(trigger: 'sos');
            }
          });

          return Dialog(
            backgroundColor: Colors.transparent,
            elevation: 0,
            child: Column(mainAxisSize: MainAxisSize.min, children: [
              Text(
                countdown > 0 ? '$countdown' : '!',
                style: const TextStyle(fontSize: 96, fontWeight: FontWeight.bold, color: AppColors.white),
              ),
              const SizedBox(height: 12),
              const Text('Alerte dans…', style: TextStyle(fontSize: 20, color: AppColors.white)),
              const SizedBox(height: 32),
              TextButton(
                onPressed: () => Navigator.of(ctx).pop(),
                child: Container(
                  padding: const EdgeInsets.symmetric(horizontal: 32, vertical: 14),
                  decoration: BoxDecoration(
                    color: AppColors.white.withOpacity(0.15),
                    borderRadius: BorderRadius.circular(30),
                    border: Border.all(color: AppColors.white.withOpacity(0.4)),
                  ),
                  child: const Text('Annuler', style: TextStyle(fontSize: 16, color: AppColors.white, fontWeight: FontWeight.w600)),
                ),
              ),
            ]),
          );
        });
      },
    );
  }

  Future<void> _triggerAlert({String trigger = 'sos'}) async {
    setState(() {
      _alertSent = true;
      _alertFeedback = null;
    });

    int? alertId;
    String? notifyFeedback;

    try {
      final token = await _authService.isAuthenticated()
          ? await _authService.getToken()
          : null;
      if (token != null && token.isNotEmpty) {
        final position = await _locationService.getCurrentPosition();
        final alert = await _apiService.createAlert(
          token: token,
          latitude: position?.latitude,
          longitude: position?.longitude,
          trigger: trigger,
        );
        alertId = alert.alertId;
        final sent = alert.sentCount;
        final notLinked = alert.notLinkedCount;
        if (sent > 0 && notLinked == 0) {
          notifyFeedback = 'Alerte envoyée à $sent contact(s) Telegram';
        } else if (sent > 0) {
          notifyFeedback =
              'Alerte envoyée à $sent contact(s). $notLinked non lié(s) — invitez-les sur Telegram';
        } else if (notLinked > 0) {
          notifyFeedback =
              'Aucun contact Telegram lié. Invitez vos proches depuis Contacts';
        } else {
          notifyFeedback = 'Alerte créée — aucun contact configuré';
        }
      } else {
        notifyFeedback =
            'Connectez-vous pour alerter vos contacts. Audio enregistré localement.';
      }
    } catch (e) {
      if (e is ApiException && e.statusCode == 401) {
        // Le token (valable 24 h) a expiré : on déconnecte pour que l'audio
        // soit gardé en local au lieu d'échouer à la synchronisation.
        await _authService.logout();
        await _checkAuthStatus();
        notifyFeedback =
            'Session expirée : reconnectez-vous dans Paramètres pour alerter vos contacts. Audio enregistré localement.';
      } else {
        notifyFeedback = e is ApiException
            ? e.message
            : 'Impossible d\'alerter les contacts';
      }
      if (kDebugMode) {
        print('createAlert error: $e');
      }
    }

    if (mounted) {
      setState(() => _alertFeedback = notifyFeedback);
    }

    await _recordEmergencyClip(alertId: alertId);

    Future.delayed(const Duration(seconds: 5), () {
      if (mounted) {
        setState(() {
          _alertSent = false;
          _alertFeedback = null;
        });
      }
    });
  }

  Future<void> _recordEmergencyClip({int? alertId}) async {
    if (_isRecordingClip) return;

    setState(() => _isRecordingClip = true);

    try {
      final config = await _voiceTriggerService.getConfig();
      final durationSec = config.recordingDurationSec;

      final path = await _emergencyAudioService.recordClip(
        durationSec: durationSec,
      );

      if (!mounted) return;
      setState(() => _lastClipPath = path);

      final syncResult = await _audioSyncService.syncEmergencyClip(
        localFilePath: path,
        durationSec: durationSec,
        alertId: alertId,
      );

      if (!mounted) return;

      await _loadAudioClipsCount();
      if (!mounted) return;

      final message = syncResult.uploaded
          ? 'Clip synchronisé (${_formatDuration(durationSec)}).'
          : syncResult.errorMessage != null
              ? 'Clip conservé en local (${_formatDuration(durationSec)}). Sync: ${syncResult.errorMessage}'
              : 'Clip audio enregistré (${_formatDuration(durationSec)}).';

      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          backgroundColor: syncResult.uploaded
              ? AppColors.green
              : (syncResult.errorMessage != null ? AppColors.orange : AppColors.navy),
          behavior: SnackBarBehavior.floating,
          shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
          content: Row(
            children: [
              Icon(
                syncResult.uploaded ? Icons.cloud_done_outlined : Icons.mic,
                color: AppColors.white,
              ),
              const SizedBox(width: 10),
              Expanded(
                child: Text(
                  message,
                  style: const TextStyle(
                    color: AppColors.white,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ),
            ],
          ),
        ),
      );
    } catch (e) {
      if (!mounted) return;
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          backgroundColor: AppColors.red,
          behavior: SnackBarBehavior.floating,
          shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
          content: Text(
            'Échec enregistrement audio : $e',
            style: const TextStyle(color: AppColors.white),
          ),
        ),
      );
    } finally {
      if (mounted) {
        setState(() => _isRecordingClip = false);
      }
    }
  }

  String _formatDuration(int seconds) {
    if (seconds < 60) return '${seconds}s';
    final minutes = seconds ~/ 60;
    final remaining = seconds % 60;
    if (remaining == 0) return '${minutes}min';
    return '${minutes}min ${remaining}s';
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      backgroundColor: AppColors.white,
      body: SafeArea(
        child: Column(children: [
          _buildTopBar(),
          _buildStatusBanner(),
          _buildTestButton(),
          const Spacer(),
          _buildPulseButton(),
          const SizedBox(height: 16),
          _buildAlertLabel(),
          const Spacer(),
          if (!_isAuthenticated && !_accountBannerDismissed)
            _buildAccountBanner()
          else
            const SizedBox(height: 32),
        ]),
      ),
    );
  }

  // ── Top bar ──────────────────────────────────────────────────────────────
  Widget _buildTopBar() {
    return Padding(
      padding: const EdgeInsets.fromLTRB(24, 20, 24, 0),
      child: Row(children: [
        Container(
          width: 36, height: 36,
          decoration: BoxDecoration(color: AppColors.navy, borderRadius: BorderRadius.circular(10)),
          child: const Icon(Icons.shield_outlined, color: AppColors.white, size: 20),
        ),
        const SizedBox(width: 10),
        const Text('Safe', style: TextStyle(fontSize: 20, fontWeight: FontWeight.bold, color: AppColors.navy)),
        const Spacer(),
        // Bouton historique audio
        Stack(
          children: [
            IconButton(
              onPressed: () async {
                await Navigator.pushNamed(context, AppRouter.audioHistory);
                _loadAudioClipsCount();
              },
              icon: const Icon(Icons.mic_none, color: AppColors.grayMid),
              tooltip: 'Enregistrements',
            ),
            if (_audioClipsCount > 0)
              Positioned(
                right: 8,
                top: 8,
                child: Container(
                  padding: const EdgeInsets.all(4),
                  decoration: const BoxDecoration(
                    color: AppColors.red,
                    shape: BoxShape.circle,
                  ),
                  constraints: const BoxConstraints(
                    minWidth: 16,
                    minHeight: 16,
                  ),
                  child: Text(
                    _audioClipsCount > 9 ? '9+' : '$_audioClipsCount',
                    style: const TextStyle(
                      color: AppColors.white,
                      fontSize: 10,
                      fontWeight: FontWeight.bold,
                    ),
                    textAlign: TextAlign.center,
                  ),
                ),
              ),
          ],
        ),
        // Bouton camouflage
        IconButton(
          onPressed: () {},
          icon: const Icon(Icons.remove_red_eye_outlined, color: AppColors.grayMid),
          tooltip: 'Mode camouflage',
        ),
        // Paramètres
        IconButton(
          onPressed: () async {
            await Navigator.pushNamed(context, AppRouter.settings);
            _checkAuthStatus();
          },
          icon: const Icon(Icons.settings_outlined, color: AppColors.grayMid),
        ),
      ]),
    );
  }

  // ── Bannière statut ───────────────────────────────────────────────────────
  Widget _buildStatusBanner() {
    // La protection est active si le trigger volume OU la surveillance vocale l'est.
    final bool isActive = _isProtected || _voiceArmed;
    final String title = isActive ? 'Protection active' : 'Protection désactivée';
    final String subtitle = !isActive
        ? 'Appuyez pour activer la protection'
        : _voiceArmed
            ? (_voiceActive
                ? 'Écoute du mot-clé en cours'
                : 'Mot-clé armé, hors plage horaire')
            : 'Safe fonctionne en arrière-plan';
    final IconData subtitleIcon = !isActive
        ? Icons.touch_app_outlined
        : _voiceArmed
            ? (_voiceActive ? Icons.mic_none : Icons.schedule_outlined)
            : Icons.shield_outlined;
    final String? readinessWarning = isActive && _readinessIssues.isNotEmpty
        ? '${_readinessIssues.map((c) => c.label).join(', ')} : non autorisé'
        : null;
    final Color tone = isActive ? AppColors.green : AppColors.red;
    return AnimatedContainer(
      duration: const Duration(milliseconds: 400),
      margin: const EdgeInsets.fromLTRB(24, 16, 24, 0),
      padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 12),
      decoration: BoxDecoration(
        color: isActive ? AppColors.greenLight : AppColors.redLight,
        borderRadius: BorderRadius.circular(14),
        border: Border.all(color: tone.withOpacity(0.4)),
      ),
      child: Row(children: [
        Icon(
          isActive ? Icons.shield : Icons.shield_outlined,
          color: tone,
          size: 20,
        ),
        const SizedBox(width: 10),
        Expanded(child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          Text(
            title,
            style: TextStyle(fontSize: 14, fontWeight: FontWeight.w700, color: tone),
          ),
          const SizedBox(height: 2),
          Row(children: [
            Icon(subtitleIcon, size: 13, color: tone.withOpacity(0.85)),
            const SizedBox(width: 4),
            Expanded(
              child: Text(
                subtitle,
                style: TextStyle(fontSize: 12, color: tone.withOpacity(0.8)),
              ),
            ),
          ]),
          if (readinessWarning != null)
            GestureDetector(
              onTap: () async {
                final readiness = await _checkProtectionReadiness();
                if (mounted && !readiness.allOk) await _showReadinessDialog(readiness);
              },
              child: Padding(
                padding: const EdgeInsets.only(top: 6),
                child: Row(children: [
                  const Icon(Icons.warning_amber_rounded, size: 14, color: AppColors.orange),
                  const SizedBox(width: 4),
                  Expanded(
                    child: Text(
                      readinessWarning,
                      style: const TextStyle(fontSize: 12, color: AppColors.orange, fontWeight: FontWeight.w600),
                    ),
                  ),
                ]),
              ),
            ),
        ])),
        Switch(
          value: _isProtected,
          onChanged: _toggleProtection,
          activeColor: AppColors.green,
        ),
      ]),
    );
  }

  // ── Bouton de test (temporaire) ──────────────────────────────────────────
  Widget _buildTestButton() {
    if (!_isProtected) return const SizedBox.shrink();
    
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 24, vertical: 8),
      child: ElevatedButton.icon(
        onPressed: () {
          if (kDebugMode) {
            debugPrint('🧪 TEST: Simulation triple pression');
          }
          _triggerAlert();
        },
        icon: const Icon(Icons.bug_report, size: 18),
        label: const Text('TEST: Simuler triple pression'),
        style: ElevatedButton.styleFrom(
          backgroundColor: AppColors.orange,
          foregroundColor: AppColors.white,
          padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 12),
        ),
      ),
    );
  }

  // ── Bouton pulsant ────────────────────────────────────────────────────────
  Widget _buildPulseButton() {
    final color = _alertSent ? AppColors.red : (_isProtected ? AppColors.navy : AppColors.grayMid);

    return GestureDetector(
      onTap: _isProtected ? _onAlertPressed : null,
      child: SizedBox(
        width: 240, height: 240,
        child: Stack(alignment: Alignment.center, children: [
          // Vague 1
          if (_isProtected && !_alertSent)
            AnimatedBuilder(
              animation: _pulseAnim1,
              builder: (_, __) => _buildWave(_pulseAnim1.value, color),
            ),
          // Vague 2
          if (_isProtected && !_alertSent)
            AnimatedBuilder(
              animation: _pulseAnim2,
              builder: (_, __) => _buildWave(_pulseAnim2.value, color),
            ),
          // Bouton central
          ScaleTransition(
            scale: _pressAnim,
            child: AnimatedContainer(
              duration: const Duration(milliseconds: 300),
              width: 160, height: 160,
              decoration: BoxDecoration(
                shape: BoxShape.circle,
                color: _alertSent ? AppColors.red : color,
                boxShadow: [
                  BoxShadow(
                    color: color.withOpacity(0.4),
                    blurRadius: 30,
                    spreadRadius: 5,
                  )
                ],
              ),
              child: Column(mainAxisAlignment: MainAxisAlignment.center, children: [
                Icon(
                  _alertSent ? Icons.check : Icons.notifications_active_outlined,
                  color: AppColors.white,
                  size: 44,
                ),
                const SizedBox(height: 6),
                Text(
                  _alertSent ? 'Envoyé' : 'SOS',
                  style: const TextStyle(
                    color: AppColors.white,
                    fontSize: 18,
                    fontWeight: FontWeight.bold,
                    letterSpacing: 2,
                  ),
                ),
              ]),
            ),
          ),
        ]),
      ),
    );
  }

  Widget _buildWave(double value, Color color) {
    return Container(
      width: 160 + (80 * value),
      height: 160 + (80 * value),
      decoration: BoxDecoration(
        shape: BoxShape.circle,
        color: color.withOpacity((1 - value) * 0.15),
      ),
    );
  }

  // ── Bannière création de compte ───────────────────────────────────────────
  Widget _buildAccountBanner() {
    return Container(
      margin: const EdgeInsets.fromLTRB(16, 0, 16, 16),
      padding: const EdgeInsets.fromLTRB(16, 14, 8, 14),
      decoration: BoxDecoration(
        color: AppColors.blueLight,
        borderRadius: BorderRadius.circular(14),
        border: Border.all(color: AppColors.blue.withOpacity(0.35)),
      ),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Container(
            width: 40,
            height: 40,
            decoration: BoxDecoration(
              color: AppColors.white,
              borderRadius: BorderRadius.circular(10),
            ),
            child: const Icon(Icons.shield_outlined, color: AppColors.navy, size: 22),
          ),
          const SizedBox(width: 12),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                const Text(
                  'Créez votre compte',
                  style: TextStyle(
                    fontSize: 14,
                    fontWeight: FontWeight.w700,
                    color: AppColors.navy,
                  ),
                ),
                const SizedBox(height: 2),
                Text(
                  'Pour une meilleure expérience et mieux protéger vos données.',
                  style: TextStyle(
                    fontSize: 12,
                    color: AppColors.navy.withOpacity(0.75),
                    height: 1.35,
                  ),
                ),
                const SizedBox(height: 10),
                SizedBox(
                  height: 36,
                  child: ElevatedButton(
                    onPressed: _openCreateAccount,
                    style: ElevatedButton.styleFrom(
                      backgroundColor: AppColors.navy,
                      foregroundColor: AppColors.white,
                      minimumSize: Size.zero,
                      padding: const EdgeInsets.symmetric(horizontal: 14),
                      shape: RoundedRectangleBorder(
                        borderRadius: BorderRadius.circular(10),
                      ),
                      textStyle: const TextStyle(
                        fontSize: 13,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                    child: const Text('Créer mon compte'),
                  ),
                ),
              ],
            ),
          ),
          IconButton(
            onPressed: () => setState(() => _accountBannerDismissed = true),
            icon: const Icon(Icons.close, size: 18, color: AppColors.grayMid),
            tooltip: 'Fermer',
            visualDensity: VisualDensity.compact,
            constraints: const BoxConstraints(minWidth: 32, minHeight: 32),
            padding: EdgeInsets.zero,
          ),
        ],
      ),
    );
  }

  // ── Label sous le bouton ──────────────────────────────────────────────────
  Widget _buildAlertLabel() {
    final label = _alertSent
        ? (_alertFeedback ?? 'Alerte en cours…')
        : (_isProtected
            ? 'Appuyez pour déclencher une alerte'
            : 'Activez la protection pour utiliser Safe');

    return Column(children: [
      Padding(
        padding: const EdgeInsets.symmetric(horizontal: 24),
        child: Text(
          label,
          textAlign: TextAlign.center,
          style: TextStyle(
            fontSize: 15,
            color: _alertSent ? AppColors.red : AppColors.grayMid,
            fontWeight: _alertSent ? FontWeight.w600 : FontWeight.normal,
          ),
        ),
      ),
      if (_isProtected && !_alertSent) ...[
        const SizedBox(height: 6),
        const Text(
          'Ou appuyez 3× sur le bouton volume',
          style: TextStyle(fontSize: 13, color: AppColors.grayMid),
        ),
      ],
      if (_isRecordingClip) ...[
        const SizedBox(height: 10),
        const Row(
          mainAxisAlignment: MainAxisAlignment.center,
          children: [
            SizedBox(
              width: 14,
              height: 14,
              child: CircularProgressIndicator(strokeWidth: 2),
            ),
            SizedBox(width: 8),
            Text(
              'Enregistrement audio en cours…',
              style: TextStyle(fontSize: 12, color: AppColors.grayMid),
            ),
          ],
        ),
      ] else if (_lastClipPath != null) ...[
        const SizedBox(height: 10),
        const Text(
          'Dernier clip audio enregistré localement.',
          style: TextStyle(fontSize: 12, color: AppColors.grayMid),
          textAlign: TextAlign.center,
        ),
      ],
    ]);
  }

}