import Flutter
import Speech
import UIKit

/// Point d'entrée natif iOS de Safe.
///
/// Ce code vivait dans `AppDelegate.swift`. Il est déplacé dans un plugin
/// SwiftPM (et CocoaPods) pour être compilé aussi bien par Xcode que par
/// xcross, qui ignore l'AppDelegate du projet.
public final class SafeNativePlugin: NSObject, FlutterPlugin {
  private let voiceTriggerEventStreamHandler = VoiceTriggerEventStreamHandler()
  private let volumeButtonDetector = VolumeButtonDetector()

  public static func register(with registrar: FlutterPluginRegistrar) {
    let instance = SafeNativePlugin()
    let messenger = registrar.messenger()

    instance.setUpVoiceTriggerCallbacks()

    FlutterEventChannel(name: "safe/voice_trigger_events", binaryMessenger: messenger)
      .setStreamHandler(instance.voiceTriggerEventStreamHandler)

    FlutterEventChannel(name: "safe/volume_button", binaryMessenger: messenger)
      .setStreamHandler(instance.volumeButtonDetector)

    let voiceChannel = FlutterMethodChannel(name: "safe/voice_trigger", binaryMessenger: messenger)
    voiceChannel.setMethodCallHandler { call, result in
      instance.handleVoiceTrigger(call: call, result: result)
    }

    let iconChannel = FlutterMethodChannel(name: "safe/app_icon", binaryMessenger: messenger)
    iconChannel.setMethodCallHandler { call, result in
      instance.handleAppIcon(call: call, result: result)
    }

    registrar.publish(instance)
  }

  // MARK: - Voice trigger

  private func setUpVoiceTriggerCallbacks() {
    let manager = VoiceTriggerManager.shared

    manager.onKeywordDetected = { [weak self] in
      print("🚨 iOS: Mot-clé détecté - déclenchement enregistrement")
      let generator = UINotificationFeedbackGenerator()
      generator.notificationOccurred(.warning)
      self?.voiceTriggerEventStreamHandler.send(["event": "keyword_detected"])
    }

    manager.onRecordingStarted = { [weak self] in
      print("🔴 iOS: Enregistrement d'urgence démarré")
      self?.voiceTriggerEventStreamHandler.send(["event": "recording_started"])
    }

    manager.onRecordingFinished = { [weak self] url in
      print("⬛ iOS: Enregistrement sauvegardé: \(url.path)")
      // Remonter le clip à Flutter pour upload MinIO + POST /alerts/:id/audio
      self?.voiceTriggerEventStreamHandler.send([
        "event": "recording_completed",
        "filePath": url.path,
        "durationSec": manager.recordingDurationSec,
      ])
    }

    manager.onError = { [weak self] error in
      print("⚠️ iOS: Erreur VoiceTrigger: \(error.localizedDescription)")
      self?.voiceTriggerEventStreamHandler.send([
        "event": "error",
        "message": error.localizedDescription,
      ])
    }
  }

  private func handleVoiceTrigger(call: FlutterMethodCall, result callback: @escaping FlutterResult) {
    let manager = VoiceTriggerManager.shared

    switch call.method {
    case "startListening":
      do {
        if let payload = call.arguments as? [String: Any] {
          let keyword = payload["keyword"] as? String ?? ""
          let recordingDurationSec = payload["recordingDurationSec"] as? Int ?? 15

          print("📱 iOS startListening: keyword='\(keyword)', duration=\(recordingDurationSec)s")

          var scheduleConfig: ScheduleConfig? = nil
          if let scheduleData = payload["schedule"] as? [String: Any] {
            let enabled = scheduleData["enabled"] as? Bool ?? false
            print("📱 iOS schedule: enabled=\(enabled)")
            if enabled {
              scheduleConfig = ScheduleConfig(
                enabled: true,
                startHour: scheduleData["startHour"] as? Int ?? 22,
                startMinute: scheduleData["startMinute"] as? Int ?? 0,
                endHour: scheduleData["endHour"] as? Int ?? 7,
                endMinute: scheduleData["endMinute"] as? Int ?? 0,
                days: scheduleData["days"] as? [Int] ?? [0, 1, 2, 3, 4, 5, 6]
              )
            }
          }

          manager.configure(
            keyword: keyword,
            recordingDurationSec: recordingDurationSec,
            schedule: scheduleConfig
          )
          print("📱 iOS: VoiceTriggerManager configuré")
        }

        try manager.startListening()
        print("📱 iOS: startListening() réussi")
        callback(nil)
      } catch {
        print("📱 iOS: startListening() ERREUR: \(error)")
        callback(FlutterError(code: "start_failed", message: error.localizedDescription, details: nil))
      }

    case "stopListening":
      manager.stopListening()
      callback(nil)

    case "requestSpeechPermission":
      SFSpeechRecognizer.requestAuthorization { status in
        DispatchQueue.main.async {
          callback(status == .authorized)
        }
      }

    case "checkSpeechPermission":
      callback(SFSpeechRecognizer.authorizationStatus() == .authorized)

    case "isListening":
      callback(manager.isListening)

    case "isActivelyListening":
      callback(manager.isActivelyRecognizing)

    case "isRecording":
      callback(manager.isRecording)

    default:
      callback(FlutterMethodNotImplemented)
    }
  }

  // MARK: - App icon

  private func handleAppIcon(call: FlutterMethodCall, result: @escaping FlutterResult) {
    let app = UIApplication.shared
    switch call.method {
    case "supportsAlternateIcons":
      result(app.supportsAlternateIcons)
    case "getAlternateIconName":
      result(app.alternateIconName)
    case "setAlternateIconName":
      app.setAlternateIconName(call.arguments as? String) { error in
        DispatchQueue.main.async {
          if let error = error {
            result(FlutterError(code: "icon_failed", message: error.localizedDescription, details: nil))
          } else {
            result(nil)
          }
        }
      }
    default:
      result(FlutterMethodNotImplemented)
    }
  }
}

// MARK: - Voice Trigger Event Stream Handler

/// Relaie les événements du moteur vocal natif (détection, enregistrement,
/// erreurs) vers Flutter via l'EventChannel `safe/voice_trigger_events`.
final class VoiceTriggerEventStreamHandler: NSObject, FlutterStreamHandler {
  private var eventSink: FlutterEventSink?

  func onListen(withArguments arguments: Any?, eventSink events: @escaping FlutterEventSink) -> FlutterError? {
    self.eventSink = events
    return nil
  }

  func onCancel(withArguments arguments: Any?) -> FlutterError? {
    self.eventSink = nil
    return nil
  }

  /// Émet un événement vers Flutter (toujours sur le main thread).
  func send(_ payload: [String: Any]) {
    DispatchQueue.main.async { [weak self] in
      self?.eventSink?(payload)
    }
  }
}
