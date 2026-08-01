Pod::Spec.new do |spec|
  spec.name = 'XalletLinkEngine'
  spec.version = '0.1.0'
  spec.summary = 'Native lifecycle and capability boundary for a Xallet mobile link node'
  spec.description = 'Provides the stable Swift side of the Xallet React Native link-engine facade.'
  spec.license = { type: 'UNLICENSED' }
  spec.author = 'Xallet'
  spec.homepage = 'https://xallet.co'
  spec.source = { git: 'https://xallet.co/xallet.git' }
  spec.platforms = { ios: '15.1' }
  spec.static_framework = true

  spec.dependency 'ExpoModulesCore'
  spec.frameworks = 'WebKit'

  spec.pod_target_xcconfig = {
    'DEFINES_MODULE' => 'YES',
    'SWIFT_COMPILATION_MODE' => 'wholemodule'
  }

  spec.source_files = '**/*.swift'
end
