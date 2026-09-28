Pod::Spec.new do |spec|
  spec.name = 'XalletMobileNative'
  spec.version = '0.1.0'
  spec.summary = 'Native adapters for Xallet mobile capabilities'
  spec.description = 'Provides native Link identity and lifecycle plus Nearby transfer hosting for Xallet mobile clients.'
  spec.license = { type: 'UNLICENSED' }
  spec.author = 'Xallet'
  spec.homepage = 'https://xallet.co'
  spec.source = { git: 'https://xallet.co/xallet.git' }
  spec.platforms = { ios: '15.1' }
  spec.static_framework = true

  spec.dependency 'ExpoModulesCore'
  spec.frameworks = 'WebKit', 'Network', 'CryptoKit'

  spec.pod_target_xcconfig = {
    'DEFINES_MODULE' => 'YES',
    'SWIFT_COMPILATION_MODE' => 'wholemodule'
  }

  spec.source_files = '**/*.swift'
end
