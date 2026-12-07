Pod::Spec.new do |s|
  s.name             = 'safe_native'
  s.version          = '1.0.0'
  s.summary          = 'Code natif iOS de Safe.'
  s.description      = 'Boutons volume, mot-clé vocal et icône alternative pour Safe.'
  s.homepage         = 'https://github.com/Image333/Safe'
  s.license          = { :type => 'Proprietary' }
  s.author           = { 'Safe' => 'safe@example.com' }
  s.source           = { :path => '.' }
  s.source_files     = 'safe_native/Sources/safe_native/**/*.swift'
  s.dependency 'Flutter'
  s.platform         = :ios, '13.0'
  s.swift_version    = '5.0'
  s.frameworks       = 'AVFoundation', 'MediaPlayer', 'Speech'
  s.pod_target_xcconfig = { 'DEFINES_MODULE' => 'YES', 'EXCLUDED_ARCHS[sdk=iphonesimulator*]' => 'i386' }
end
