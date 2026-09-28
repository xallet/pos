Pod::Spec.new do |spec|
  spec.name = 'XalletNearbyServer'
  spec.version = '0.1.0'
  spec.summary = 'Client-owned Xallet nearby transfer capability'
  spec.description = 'Provides the iOS local-network nearby host used by the Xallet mobile link node.'
  spec.license = { type: 'UNLICENSED' }
  spec.author = 'Xallet'
  spec.homepage = 'https://xallet.co'
  spec.source = { git: 'https://xallet.co/xallet.git' }
  spec.platforms = { ios: '15.1' }
  spec.static_framework = true

  spec.dependency 'ExpoModulesCore'
  spec.frameworks = 'Network', 'CryptoKit'

  spec.pod_target_xcconfig = {
    'DEFINES_MODULE' => 'YES',
    'SWIFT_COMPILATION_MODE' => 'wholemodule'
  }

  spec.source_files = '**/*.swift'
end
