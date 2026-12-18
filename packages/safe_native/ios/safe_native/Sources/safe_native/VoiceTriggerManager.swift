import Foundation
import AVFoundation
import Speech

/// Gestionnaire principal de l'écoute vocale en arrière-plan
final class VoiceTriggerManager: NSObject {
    static let shared = VoiceTriggerManager()
    
    // MARK: - Configuration
    private var keyword: String = ""
    private(set) var recordingDurationSec: Int = 15
    private var scheduleConfig: ScheduleConfig?
    
    // MARK: - State
    private(set) var isListening = false
    private(set) var isRecording = false
    
    /// Erreurs de reconnaissance consécutives sans résultat réussi : plafond
    /// anti-boucle-serrée quand le redémarrage échoue en chaîne.
    private var consecutiveRecognitionFailures = 0
    
    /// Incrémenté à chaque nouvelle tâche de reconnaissance : les callbacks
    /// des tâches périmées (annulées / endAudio par un redémarrage volontaire)
    /// arrivent avec kLSR 301 ou kAFAssistant 1110 et ne sont pas des pannes.
    /// Les ignorer évite la tempête de relances qui crée des fenêtres
    /// aveugles où le mot-clé est perdu.
    private var recognitionGeneration = 0

    /// `true` uniquement quand le moteur capte réellement le micro
    /// (moteur audio en marche ou tâche de reconnaissance active). Diffère de
    /// `isListening` qui reste vrai même lorsque l'écoute est suspendue hors plage.
    var isActivelyRecognizing: Bool {
        guard isListening, !isRecording else { return false }
        guard let task = recognitionTask else { return false }
        return audioEngine?.isRunning == true && task.state == .running
    }
    
    /// Vrai quand la reconnaissance est attendue (armed, dans la plage,
    /// pas en enregistrement d'urgence) mais morte : le timer de
    /// maintenance la relance. Couvre le cas "tâche ou moteur tué par iOS
    /// au passage arrière-plan" sans erreur ni notification.
    private var needsRecognitionRestart: Bool {
        guard isListening, !isRecording else { return false }
        return !isActivelyRecognizing
    }
    
    // MARK: - Audio Components
    private var audioEngine: AVAudioEngine?
    private var speechRecognizer: SFSpeechRecognizer?
    private var recognitionRequest: SFSpeechAudioBufferRecognitionRequest?
    private var recognitionTask: SFSpeechRecognitionTask?
    
    // MARK: - Recording Components
    private var audioRecorder: AVAudioRecorder?
    private var recordingTimer: Timer?
    
    // MARK: - Schedule Timer
    private var scheduleCheckTimer: Timer?
    
    // MARK: - Callbacks
    var onKeywordDetected: (() -> Void)?
    var onRecordingStarted: (() -> Void)?
    var onRecordingFinished: ((URL) -> Void)?
    var onError: ((Error) -> Void)?
    
    // MARK: - Logging
    
    /// NSLog plutôt que print : visible dans syslog/os_log même en release,
    /// sans quoi le diagnostic à distance (écran verrouillé) est aveugle.
    private func vlog(_ message: String) {
        NSLog("[VoiceTrigger] %@", message)
        appendDebugLog(message)
    }
    
    // MARK: - Debug file
    
    /// Le syslog relay iOS ne transporte pas les logs des processus tierces
    /// (vérifié sur device : zéro ligne app dans deux captures complètes).
    /// Ce fichier dans le container est le seul canal de diagnostic
    /// lisible à distance (`pymobiledevice3 apps pull`).
    private static let debugLogURL: URL = {
        let docs = FileManager.default.urls(for: .documentDirectory, in: .userDomainMask)[0]
        return docs.appendingPathComponent("vt_debug.log")
    }()
    
    private var debugLogWrites = 0
    
    private func appendDebugLog(_ message: String) {
        let stamp = Self.debugTimestamp()
        let line = "[\(stamp)] [Native] \(message)\n"
        guard let data = line.data(using: .utf8) else { return }
        let url = Self.debugLogURL
        if !FileManager.default.fileExists(atPath: url.path) {
            _ = try? data.write(to: url)
        } else if let handle = try? FileHandle(forWritingTo: url) {
            defer { try? handle.close() }
            _ = try? handle.seekToEnd()
            try? handle.write(contentsOf: data)
        }
        debugLogWrites += 1
        if debugLogWrites % 50 == 0 {
            trimDebugLog()
        }
    }
    
    private static func debugTimestamp() -> String {
        let f = DateFormatter()
        f.locale = Locale(identifier: "en_US_POSIX")
        f.dateFormat = "yyyy-MM-dd HH:mm:ss.SSS"
        return f.string(from: Date())
    }
    
    private func trimDebugLog() {
        guard let content = try? String(contentsOf: Self.debugLogURL, encoding: .utf8) else { return }
        let lines = content.components(separatedBy: "\n")
        guard lines.count > 2000 else { return }
        let trimmed = lines.suffix(2000).joined(separator: "\n")
        _ = try? trimmed.data(using: .utf8)?.write(to: Self.debugLogURL, options: .atomic)
    }
    
    private override init() {
        super.init()
        speechRecognizer = SFSpeechRecognizer(locale: Locale(identifier: "fr-FR"))
        setupNotifications()
    }
    
    deinit {
        NotificationCenter.default.removeObserver(self)
    }
    
    // MARK: - Setup
    
    private func setupNotifications() {
        NotificationCenter.default.addObserver(
            self,
            selector: #selector(handleAudioSessionInterruption),
            name: AVAudioSession.interruptionNotification,
            object: nil
        )
        
        NotificationCenter.default.addObserver(
            self,
            selector: #selector(handleAudioRouteChange),
            name: AVAudioSession.routeChangeNotification,
            object: nil
        )
    }
    
    // MARK: - Public Methods
    
    func configure(keyword: String, recordingDurationSec: Int, schedule: ScheduleConfig?) {
        self.keyword = keyword.lowercased().trimmingCharacters(in: .whitespacesAndNewlines)
        self.recordingDurationSec = max(5, min(600, recordingDurationSec))
        self.scheduleConfig = schedule
    }
    
    func startListening() throws {
        guard !isListening else {
            vlog("🔍 VoiceTrigger: Déjà en écoute, ignoré")
            return
        }
        guard !keyword.isEmpty else {
            vlog("❌ VoiceTrigger: Pas de mot-clé configuré!")
            throw VoiceTriggerError.noKeyword
        }
        vlog("🔍 VoiceTrigger: startListening() - keyword='\(keyword)', duration=\(recordingDurationSec)s")
        
        // Vérifier les permissions
        try checkPermissions()
        
        // Configurer la session audio pour le background
        try configureAudioSession()
        
        // Démarrer l'écoute si dans la plage horaire
        let within = isWithinSchedule()
        vlog("🔍 VoiceTrigger: isWithinSchedule=\(within) au démarrage")
        if within {
            try startSpeechRecognition()
        } else {
            vlog("⏸️ VoiceTrigger: hors plage horaire au démarrage, écoute suspendue")
        }
        
        // Démarrer le timer de vérification de plage horaire
        startScheduleCheckTimer()
        
        isListening = true
        vlog("🎤 VoiceTrigger: Écoute démarrée pour '\(keyword)'")
    }
    
    func stopListening() {
        guard isListening else { return }
        
        stopScheduleCheckTimer()
        stopSpeechRecognition()
        stopRecording()
        
        isListening = false
        vlog("🎤 VoiceTrigger: Écoute arrêtée")
    }
    
    // MARK: - Schedule Management
    
    private func startScheduleCheckTimer() {
        // Health-check + plage horaire : 20 s plutôt que 60 s pour réveiller
        // l'écoute au plus vite après un passage arrière-plan.
        scheduleCheckTimer = Timer.scheduledTimer(withTimeInterval: 20, repeats: true) { [weak self] _ in
            self?.checkScheduleAndUpdateListening()
        }
    }
    
    private func stopScheduleCheckTimer() {
        scheduleCheckTimer?.invalidate()
        scheduleCheckTimer = nil
    }
    
    private func checkScheduleAndUpdateListening() {
        let shouldBeActive = isWithinSchedule()
        vlog("🔍 VoiceTrigger: tick schedule=\(shouldBeActive) active=\(isActivelyRecognizing) listening=\(isListening) engine=\(audioEngine?.isRunning ?? false) task=\(String(describing: recognitionTask?.state)) recording=\(isRecording)")
        
        if shouldBeActive && needsRecognitionRestart {
            // Écoute attendue mais morte (moteur ou tâche tués, p.ex. au
            // passage arrière-plan) : repartir de zéro.
            vlog("🔍 VoiceTrigger: Écoute morte - relance par le timer de maintenance")
            do {
                try startSpeechRecognition()
            } catch {
                vlog("⚠️ VoiceTrigger: Erreur démarrage écoute: \(error)")
            }
        } else if !shouldBeActive && isActivelyRecognizing {
            // Arrêter l'écoute (hors plage horaire)
            stopSpeechRecognition()
            vlog("🎤 VoiceTrigger: Hors plage horaire - écoute suspendue")
        }
    }
    
    private func isWithinSchedule() -> Bool {
        guard let schedule = scheduleConfig, schedule.enabled else {
            return true // Pas de plage configurée = toujours actif
        }
        
        let now = Date()
        let calendar = Calendar.current
        
        // Obtenir le jour actuel (0 = Dimanche, 1 = Lundi, ...)
        let weekday = calendar.component(.weekday, from: now) - 1 // weekday est 1-based
        
        // Vérifier si le jour est dans la liste
        guard schedule.days.contains(weekday) else {
            vlog("🔍 Schedule: jour \(weekday) absent de \(schedule.days) → hors plage")
            return false
        }
        
        // Vérifier l'heure
        let hour = calendar.component(.hour, from: now)
        let minute = calendar.component(.minute, from: now)
        let currentMinutes = hour * 60 + minute
        
        let startMinutes = schedule.startHour * 60 + schedule.startMinute
        let endMinutes = schedule.endHour * 60 + schedule.endMinute
        // Gérer le cas où la plage traverse minuit
        if startMinutes > endMinutes {
            return currentMinutes >= startMinutes || currentMinutes <= endMinutes
        } else {
            return currentMinutes >= startMinutes && currentMinutes <= endMinutes
        }
    }
    
    // MARK: - Permissions
    
    private func checkPermissions() throws {
        // Vérifier permission micro
        let micStatus = AVAudioSession.sharedInstance().recordPermission
        guard micStatus == .granted else {
            throw VoiceTriggerError.microphonePermissionDenied
        }
        
        // Vérifier permission reconnaissance vocale
        let speechStatus = SFSpeechRecognizer.authorizationStatus()
        guard speechStatus == .authorized else {
            throw VoiceTriggerError.speechRecognitionPermissionDenied
        }
    }
    
    // MARK: - Audio Session
    
    private func configureAudioSession() throws {
        let session = AVAudioSession.sharedInstance()
        vlog("🔍 VoiceTrigger: configureAudioSession() - category actuelle: \(session.category.rawValue), mode: \(session.mode.rawValue)")
        
        // Aligné sur la session du VolumeButtonDetector : deux setCategory
        // avec des options différentes sur une session partagée active font
        // échouer iOS en arrière-plan.
        try session.setCategory(
            .playAndRecord,
            mode: .default,
            options: [.mixWithOthers, .defaultToSpeaker, .allowBluetoothA2DP]
        )
        
        try session.setActive(true, options: .notifyOthersOnDeactivation)
    }
    
    // MARK: - Speech Recognition
    
    private func startSpeechRecognition() throws {
        // Nettoie toute instance précédente : sans ceci, un redémarrage
        // laisse l'ancien moteur tourner avec son tap (double alimentation
        // de la requête).
        stopSpeechRecognition()
        vlog("🔍 VoiceTrigger: startSpeechRecognition() - recognizer=\(speechRecognizer != nil), available=\(speechRecognizer?.isAvailable ?? false)")
        guard let speechRecognizer = speechRecognizer, speechRecognizer.isAvailable else {
            vlog("❌ VoiceTrigger: SFSpeechRecognizer non disponible!")
            throw VoiceTriggerError.speechRecognizerUnavailable
        }
        
        // Arrêter toute tâche précédente
        recognitionTask?.cancel()
        recognitionTask = nil
        
        // Créer le moteur audio
        audioEngine = AVAudioEngine()
        guard let audioEngine = audioEngine else {
            throw VoiceTriggerError.audioEngineCreationFailed
        }
        
        // Créer la requête de reconnaissance
        recognitionRequest = SFSpeechAudioBufferRecognitionRequest()
        guard let recognitionRequest = recognitionRequest else {
            throw VoiceTriggerError.recognitionRequestCreationFailed
        }
        
        recognitionRequest.shouldReportPartialResults = true
        // On-device : la reconnaissance serveur est refusée en arrière-plan
        // (tâche tuée ~100 ms après démarrage, kAFAssistantErrorDomain 1110,
        // tracé dans vt_debug.log le 2026-12-18 écran verrouillé). Le moteur
        // on-device tourne avec la session audio active, sans session serveur.
        recognitionRequest.requiresOnDeviceRecognition = true
        
        // Configurer le nœud d'entrée audio
        let inputNode = audioEngine.inputNode
        let recordingFormat = inputNode.outputFormat(forBus: 0)
        
        inputNode.installTap(onBus: 0, bufferSize: 1024, format: recordingFormat) { [weak self] buffer, _ in
            self?.recognitionRequest?.append(buffer)
        }
        
        // Démarrer le moteur audio
        audioEngine.prepare()
        try audioEngine.start()
        
        // Démarrer la reconnaissance
        recognitionGeneration += 1
        let generation = recognitionGeneration
        recognitionTask = speechRecognizer.recognitionTask(with: recognitionRequest) { [weak self] result, error in
            self?.handleRecognitionResult(result: result, error: error, generation: generation)
        }
    }
    
    private func stopSpeechRecognition() {
        audioEngine?.stop()
        audioEngine?.inputNode.removeTap(onBus: 0)
        audioEngine = nil
        
        recognitionRequest?.endAudio()
        recognitionRequest = nil
        
        recognitionTask?.cancel()
        recognitionTask = nil
    }
    
    private func handleRecognitionResult(result: SFSpeechRecognitionResult?, error: Error?, generation: Int) {
        // Tâche périmée (remplacée par un redémarrage volontaire) : ses erreurs
        // de fin ne sont pas des pannes, sinon tempête de relances.
        guard generation == recognitionGeneration else { return }
        if let error = error {
            let nsError = error as NSError
            consecutiveRecognitionFailures += 1
            vlog("⚠️ VoiceTrigger: Erreur reconnaissance - domain=\(nsError.domain) code=\(nsError.code) desc=\(nsError.localizedDescription) essai=\(consecutiveRecognitionFailures)")
            // Toute erreur de tâche (silence, timeout, coupure système) est
            // récupérable par un redémarrage, pas seulement kAFAssistant :
            // avant, les autres domains tuaient l'écoute définitivement.
            guard consecutiveRecognitionFailures <= 5 else {
                vlog("⚠️ VoiceTrigger: Plafond d'erreurs atteint - relance laissée au timer de maintenance")
                onError?(error)
                return
            }
            if isListening && isWithinSchedule() && !isRecording {
                let delay = min(2.0, 0.5 * Double(consecutiveRecognitionFailures))
                DispatchQueue.main.asyncAfter(deadline: .now() + delay) { [weak self] in
                    guard let self = self, self.isListening, self.isWithinSchedule(), !self.isRecording else { return }
                    try? self.startSpeechRecognition()
                }
            }
            return
        }
        
        guard let result = result else { return }
        consecutiveRecognitionFailures = 0
        
        let transcription = result.bestTranscription.formattedString.lowercased()
        if !transcription.isEmpty || result.isFinal {
            vlog("🎤 Transcription: '\(transcription)' | Mot-clé recherché: '\(keyword)' | isFinal: \(result.isFinal)")
        }
        
        // Vérifier si le mot-clé est détecté (comparaison flexible)
        let keywordLower = keyword.lowercased().trimmingCharacters(in: .whitespacesAndNewlines)
        let transcriptionLower = transcription.lowercased()
        
        if transcriptionLower.contains(keywordLower) {
            vlog("🚨 VoiceTrigger: Mot-clé '\(keyword)' DÉTECTÉ dans '\(transcription)'!")
            triggerRecording()
        }
        
        // Si la reconnaissance est finale, redémarrer pour continuer l'écoute
        if result.isFinal && isListening && isWithinSchedule() {
            stopSpeechRecognition()
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.3) { [weak self] in
                try? self?.startSpeechRecognition()
            }
        }
    }
    
    // MARK: - Recording
    
    private func triggerRecording() {
        vlog("🔍 VoiceTrigger: triggerRecording() appelé - isRecording=\(isRecording)")
        guard !isRecording else {
            vlog("⚠️ VoiceTrigger: Déjà en enregistrement, ignoré")
            return
        }
        
        // Arrêter temporairement la reconnaissance pour enregistrer
        stopSpeechRecognition()
        
        onKeywordDetected?()
        
        do {
            try startRecording()
        } catch {
            vlog("⚠️ VoiceTrigger: Erreur démarrage enregistrement: \(error)")
            onError?(error)
            // Reprendre l'écoute
            if isListening && isWithinSchedule() {
                try? startSpeechRecognition()
            }
        }
    }
    
    private func startRecording() throws {
        let documentsPath = FileManager.default.urls(for: .documentDirectory, in: .userDomainMask)[0]
        let audioFilename = documentsPath.appendingPathComponent("emergency_\(Date().timeIntervalSince1970).m4a")
        
        let settings: [String: Any] = [
            AVFormatIDKey: Int(kAudioFormatMPEG4AAC),
            AVSampleRateKey: 44100,
            AVNumberOfChannelsKey: 1,
            AVEncoderAudioQualityKey: AVAudioQuality.high.rawValue
        ]
        
        audioRecorder = try AVAudioRecorder(url: audioFilename, settings: settings)
        audioRecorder?.delegate = self
        audioRecorder?.record()
        
        isRecording = true
        onRecordingStarted?()
        
        vlog("🔴 VoiceTrigger: Enregistrement démarré (\(recordingDurationSec)s)")
        
        // Timer pour arrêter l'enregistrement
        recordingTimer = Timer.scheduledTimer(withTimeInterval: TimeInterval(recordingDurationSec), repeats: false) { [weak self] _ in
            self?.stopRecording()
        }
    }
    
    private func stopRecording() {
        recordingTimer?.invalidate()
        recordingTimer = nil
        
        guard isRecording, let recorder = audioRecorder else { return }
        
        let url = recorder.url
        recorder.stop()
        audioRecorder = nil
        isRecording = false
        
        vlog("⬛ VoiceTrigger: Enregistrement terminé")
        onRecordingFinished?(url)
        
        // Reprendre l'écoute si toujours actif
        if isListening && isWithinSchedule() {
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.5) { [weak self] in
                try? self?.startSpeechRecognition()
            }
        }
    }
    
    // MARK: - Interruption Handling
    
    @objc private func handleAudioSessionInterruption(_ notification: Notification) {
        guard let userInfo = notification.userInfo,
              let typeValue = userInfo[AVAudioSessionInterruptionTypeKey] as? UInt,
              let type = AVAudioSession.InterruptionType(rawValue: typeValue) else {
            return
        }
        
        switch type {
        case .began:
            vlog("🎤 VoiceTrigger: Interruption audio - pause")
            stopSpeechRecognition()
            
        case .ended:
            vlog("🎤 VoiceTrigger: Fin interruption audio")
            if let optionsValue = userInfo[AVAudioSessionInterruptionOptionKey] as? UInt {
                let options = AVAudioSession.InterruptionOptions(rawValue: optionsValue)
                if options.contains(.shouldResume) && isListening && isWithinSchedule() {
                    DispatchQueue.main.asyncAfter(deadline: .now() + 0.5) { [weak self] in
                        try? self?.configureAudioSession()
                        try? self?.startSpeechRecognition()
                    }
                }
            }
            
        @unknown default:
            break
        }
    }
    
    @objc private func handleAudioRouteChange(_ notification: Notification) {
        guard let userInfo = notification.userInfo,
              let reasonValue = userInfo[AVAudioSessionRouteChangeReasonKey] as? UInt,
              let reason = AVAudioSession.RouteChangeReason(rawValue: reasonValue) else {
            return
        }
        
        switch reason {
        case .newDeviceAvailable, .oldDeviceUnavailable:
            // Route audio changée, redémarrer si nécessaire
            if isListening && isWithinSchedule() {
                DispatchQueue.main.asyncAfter(deadline: .now() + 0.3) { [weak self] in
                    self?.stopSpeechRecognition()
                    try? self?.startSpeechRecognition()
                }
            }
        default:
            break
        }
    }
}

// MARK: - AVAudioRecorderDelegate

extension VoiceTriggerManager: AVAudioRecorderDelegate {
    func audioRecorderDidFinishRecording(_ recorder: AVAudioRecorder, successfully flag: Bool) {
        if !flag {
            vlog("⚠️ VoiceTrigger: Enregistrement échoué")
        }
    }
    
    func audioRecorderEncodeErrorDidOccur(_ recorder: AVAudioRecorder, error: Error?) {
        if let error = error {
            vlog("⚠️ VoiceTrigger: Erreur encodage: \(error)")
            onError?(error)
        }
    }
}

// MARK: - Supporting Types

struct ScheduleConfig {
    let enabled: Bool
    let startHour: Int
    let startMinute: Int
    let endHour: Int
    let endMinute: Int
    let days: [Int] // 0 = Dimanche, 1 = Lundi, ...
}

enum VoiceTriggerError: LocalizedError {
    case noKeyword
    case microphonePermissionDenied
    case speechRecognitionPermissionDenied
    case speechRecognizerUnavailable
    case audioEngineCreationFailed
    case recognitionRequestCreationFailed
    
    var errorDescription: String? {
        switch self {
        case .noKeyword:
            return "Aucun mot-clé configuré"
        case .microphonePermissionDenied:
            return "Permission micro refusée"
        case .speechRecognitionPermissionDenied:
            return "Permission reconnaissance vocale refusée"
        case .speechRecognizerUnavailable:
            return "Reconnaissance vocale non disponible"
        case .audioEngineCreationFailed:
            return "Impossible de créer le moteur audio"
        case .recognitionRequestCreationFailed:
            return "Impossible de créer la requête de reconnaissance"
        }
    }
}
