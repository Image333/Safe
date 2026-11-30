import AVFoundation
import Flutter
import MediaPlayer
import UIKit

/// Détecte les appuis hardware volume via KVO sur `outputVolume`.
///
/// - Remet le volume à un niveau de référence après chaque appui pour que
///   Volume+ reste détectable même quand le volume système est à fond.
/// - Joue un son silencieux en boucle (mode `audio` d'UIBackgroundModes) pour
///   qu'iOS ne suspende pas l'app : sans ça, aucun appui n'est reçu hors de
///   l'app ou écran verrouillé.
/// - Configure la session en `.playAndRecord` pour que l'enregistrement
///   d'urgence puisse démarrer même depuis l'arrière-plan.
final class VolumeButtonDetector: NSObject, FlutterStreamHandler {
  /// iOS change le volume par pas de 1/16.
  private static let volumeStep: Float = 1.0 / 16.0

  private var eventSink: FlutterEventSink?
  private var volumeView: MPVolumeView?
  private var volumeObservation: NSKeyValueObservation?
  private var baselineVolume: Float = 0.5
  private var isResettingVolume = false
  private var resetWatchdog: DispatchWorkItem?
  private var isObserving = false
  private var attachAttempts = 0
  private let maxAttachAttempts = 20

  private var keepAliveEngine: AVAudioEngine?
  private var keepAlivePlayer: AVAudioPlayerNode?

  func onListen(withArguments arguments: Any?, eventSink events: @escaping FlutterEventSink) -> FlutterError? {
    self.eventSink = events
    startListening()
    return nil
  }

  func onCancel(withArguments arguments: Any?) -> FlutterError? {
    stopListening()
    self.eventSink = nil
    return nil
  }

  // MARK: - Lifecycle

  private func startListening() {
    guard !isObserving else { return }
    isObserving = true
    attachAttempts = 0

    configureAudioSession()
    startKeepAlive()

    NotificationCenter.default.addObserver(
      self,
      selector: #selector(handleInterruption),
      name: AVAudioSession.interruptionNotification,
      object: nil
    )
    NotificationCenter.default.addObserver(
      self,
      selector: #selector(handleEngineConfigurationChange),
      name: .AVAudioEngineConfigurationChange,
      object: nil
    )

    baselineVolume = sanitizedVolume(AVAudioSession.sharedInstance().outputVolume)

    // La fenêtre Flutter peut ne pas être prête immédiatement
    DispatchQueue.main.async { [weak self] in
      self?.attachVolumeViewAndObserve()
    }
  }

  private func stopListening() {
    NotificationCenter.default.removeObserver(self)
    volumeObservation?.invalidate()
    volumeObservation = nil
    volumeView?.removeFromSuperview()
    volumeView = nil
    resetWatchdog?.cancel()
    resetWatchdog = nil
    stopKeepAlive()
    isObserving = false
    isResettingVolume = false
    attachAttempts = 0
  }

  // MARK: - Audio session & keep-alive

  private func configureAudioSession() {
    let session = AVAudioSession.sharedInstance()
    var options: AVAudioSession.CategoryOptions = [.mixWithOthers, .defaultToSpeaker, .allowBluetoothA2DP]
    #if compiler(>=6.2)
    options.insert(.allowBluetoothHFP)
    #else
    options.insert(.allowBluetooth)
    #endif

    do {
      try session.setCategory(.playAndRecord, mode: .default, options: options)
    } catch {
      NSLog("⚠️ VolumeButtonDetector: setCategory — %@", error.localizedDescription)
    }
    do {
      try session.setActive(true)
    } catch {
      NSLog("⚠️ VolumeButtonDetector: setActive — %@", error.localizedDescription)
    }
  }

  private func startKeepAlive() {
    guard keepAliveEngine?.isRunning != true else { return }
    stopKeepAlive()

    let engine = AVAudioEngine()
    let player = AVAudioPlayerNode()
    engine.attach(player)

    guard let format = AVAudioFormat(standardFormatWithSampleRate: 44100, channels: 1),
          let buffer = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: 44100) else { return }
    // Buffer d'une seconde rempli de zéros (silence)
    buffer.frameLength = buffer.frameCapacity
    engine.connect(player, to: engine.mainMixerNode, format: format)

    do {
      try engine.start()
      player.scheduleBuffer(buffer, at: nil, options: .loops)
      player.play()
      keepAliveEngine = engine
      keepAlivePlayer = player
    } catch {
      NSLog("⚠️ VolumeButtonDetector: keep-alive — %@", error.localizedDescription)
    }
  }

  private func stopKeepAlive() {
    keepAlivePlayer?.stop()
    keepAliveEngine?.stop()
    keepAlivePlayer = nil
    keepAliveEngine = nil
  }

  @objc private func handleInterruption(_ notification: Notification) {
    guard isObserving,
          let rawType = notification.userInfo?[AVAudioSessionInterruptionTypeKey] as? UInt,
          AVAudioSession.InterruptionType(rawValue: rawType) == .ended else { return }
    DispatchQueue.main.async { [weak self] in
      self?.configureAudioSession()
      self?.startKeepAlive()
    }
  }

  /// Un autre composant (ex : l'enregistreur) a reconfiguré la session audio :
  /// le moteur s'arrête, on le relance.
  @objc private func handleEngineConfigurationChange(_ notification: Notification) {
    guard isObserving else { return }
    DispatchQueue.main.async { [weak self] in
      self?.startKeepAlive()
    }
  }

  // MARK: - Volume observation

  private func attachVolumeViewAndObserve() {
    guard isObserving else { return }

    if volumeView == nil {
      setupVolumeView()
    }

    // Le slider interne de MPVolumeView apparaît parfois avec un léger délai
    if volumeSlider() == nil {
      attachAttempts += 1
      if attachAttempts >= maxAttachAttempts {
        // Observe quand même : la détection marche sans reset de volume
        NSLog("⚠️ VolumeButtonDetector: slider indisponible, KVO seul")
        startVolumeObservation()
        return
      }
      DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { [weak self] in
        self?.attachVolumeViewAndObserve()
      }
      return
    }

    startVolumeObservation()
    resetVolumeToBaseline()
  }

  private func startVolumeObservation() {
    guard volumeObservation == nil else { return }
    let session = AVAudioSession.sharedInstance()
    volumeObservation = session.observe(\.outputVolume, options: [.new, .old]) { [weak self] _, change in
      DispatchQueue.main.async {
        self?.handleVolumeChange(change: change)
      }
    }
  }

  private func setupVolumeView() {
    guard let hostView = keyWindow()?.rootViewController?.view ?? keyWindow() else {
      NSLog("⚠️ VolumeButtonDetector: aucune fenêtre disponible")
      return
    }

    let view = MPVolumeView(frame: CGRect(x: -1000, y: -1000, width: 1, height: 1))
    view.alpha = 0.01
    view.isUserInteractionEnabled = false
    hostView.addSubview(view)
    volumeView = view
  }

  private func keyWindow() -> UIWindow? {
    let scenes = UIApplication.shared.connectedScenes
      .compactMap { $0 as? UIWindowScene }

    for scene in scenes {
      if let key = scene.windows.first(where: \.isKeyWindow) {
        return key
      }
    }
    return scenes.flatMap(\.windows).first
  }

  private func handleVolumeChange(change: NSKeyValueObservedChange<Float>) {
    guard let newValue = change.newValue else { return }

    if isResettingVolume {
      // Ignore le changement provoqué par notre reset programmatique
      if abs(newValue - baselineVolume) < Self.volumeStep / 2 {
        finishReset()
      }
      return
    }

    let oldValue = change.oldValue ?? baselineVolume
    guard abs(newValue - oldValue) > 0.001 else { return }

    eventSink?(newValue > oldValue ? "up" : "down")

    // Remet le volume au niveau de référence pour détecter les appuis suivants
    DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) { [weak self] in
      self?.resetVolumeToBaseline()
    }
  }

  private func resetVolumeToBaseline() {
    guard volumeSlider() != nil else { return }
    isResettingVolume = true
    // Si iOS n'applique pas exactement la valeur, on ne bloque pas la détection
    let watchdog = DispatchWorkItem { [weak self] in self?.finishReset() }
    resetWatchdog?.cancel()
    resetWatchdog = watchdog
    DispatchQueue.main.asyncAfter(deadline: .now() + 0.4, execute: watchdog)
    setSystemVolume(baselineVolume)
  }

  private func finishReset() {
    isResettingVolume = false
    resetWatchdog?.cancel()
    resetWatchdog = nil
  }

  private func setSystemVolume(_ value: Float) {
    guard let slider = volumeSlider() else { return }
    slider.value = value
    slider.sendActions(for: .touchUpInside)
  }

  private func volumeSlider() -> UISlider? {
    volumeView?.subviews.first(where: { $0 is UISlider }) as? UISlider
  }

  /// Arrondit au pas iOS en évitant 0 et 1 : à ces bornes, un appui volume
  /// ne change plus `outputVolume`.
  private func sanitizedVolume(_ volume: Float) -> Float {
    let steps = (volume / Self.volumeStep).rounded()
    return min(max(steps, 1), 15) * Self.volumeStep
  }
}
