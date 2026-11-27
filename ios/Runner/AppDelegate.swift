import Flutter
import UIKit

// Le code natif de Safe (boutons volume, mot-clé vocal, icône alternative)
// vit dans le plugin local packages/safe_native, enregistré par
// GeneratedPluginRegistrant : il est ainsi compilé par Xcode comme par xcross.
@main
@objc class AppDelegate: FlutterAppDelegate, FlutterImplicitEngineDelegate {
  override func application(
    _ application: UIApplication,
    didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]?
  ) -> Bool {
    return super.application(application, didFinishLaunchingWithOptions: launchOptions)
  }

  func didInitializeImplicitFlutterEngine(_ engineBridge: FlutterImplicitEngineBridge) {
    GeneratedPluginRegistrant.register(with: engineBridge.pluginRegistry)
  }
}
