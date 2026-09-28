const {
  IOSConfig,
  withDangerousMod,
  withXcodeProject,
} = require('expo/config-plugins');
const fs = require('node:fs');
const path = require('node:path');

const EXTENSIONS = [
  {
    name: 'XalletShareExtension',
    source: 'share-extension',
    files: [
      'ShareViewController.swift',
      'XalletCapabilityInbox.swift',
      'XalletShareExtension-Info.plist',
      'XalletShareExtension.entitlements',
    ],
    frameworks: ['UIKit.framework', 'UniformTypeIdentifiers.framework'],
  },
  {
    name: 'XalletKeyboardExtension',
    source: 'keyboard-extension',
    files: [
      'KeyboardViewController.swift',
      'XalletKeyboardInbox.swift',
      'XalletKeyboardExtension-Info.plist',
      'XalletKeyboardExtension.entitlements',
    ],
    frameworks: ['UIKit.framework'],
  },
];

const extensionSourceRoot = path.resolve(__dirname, '..', 'ios');

module.exports = function withXalletMobile(config, options = {}) {
  const bundleIdentifier = config.ios?.bundleIdentifier;
  if (!bundleIdentifier) {
    throw new Error('Xallet mobile extensions require expo.ios.bundleIdentifier');
  }

  const appGroup = options.appGroup || `group.${bundleIdentifier}`;
  const bundleIdentifiers = {
    XalletShareExtension:
      options.shareBundleIdentifier || `${bundleIdentifier}.ShareExtension`,
    XalletKeyboardExtension:
      options.keyboardBundleIdentifier || `${bundleIdentifier}.KeyboardExtension`,
  };

  config = withDangerousMod(config, [
    'ios',
    async (mod) => {
      for (const extension of EXTENSIONS) {
        const destination = path.join(
          mod.modRequest.platformProjectRoot,
          extension.name,
        );
        const source = path.join(extensionSourceRoot, extension.source);
        fs.mkdirSync(destination, { recursive: true });
        for (const filename of extension.files) {
          const sourceFile = path.join(source, filename);
          let contents = fs.readFileSync(sourceFile, 'utf8');
          contents = contents.replaceAll('__XALLET_APP_GROUP__', appGroup);
          fs.writeFileSync(path.join(destination, filename), contents);
        }
      }
      return mod;
    },
  ]);

  return withXcodeProject(config, (mod) => {
    const project = mod.modResults;
    for (const extension of EXTENSIONS) {
      if (project.pbxTargetByName(extension.name)) continue;
      const target = project.addTarget(
        extension.name,
        'app_extension',
        extension.name,
        bundleIdentifiers[extension.name],
      );
      project.addBuildPhase(
        extension.files
          .filter((filename) => filename.endsWith('.swift'))
          .map((filename) => `${extension.name}/${filename}`),
        'PBXSourcesBuildPhase',
        'Sources',
        target.uuid,
      );
      for (const framework of extension.frameworks) {
        project.addFramework(framework, { target: target.uuid });
      }
      const configurations = IOSConfig.XcodeUtils.getBuildConfigurationsForListId(
        project,
        target.pbxNativeTarget.buildConfigurationList,
      );
      for (const [, configuration] of configurations) {
        Object.assign(configuration.buildSettings, {
          CODE_SIGN_ENTITLEMENTS: `"${extension.name}/${extension.name}.entitlements"`,
          GENERATE_INFOPLIST_FILE: 'NO',
          INFOPLIST_FILE: `"${extension.name}/${extension.name}-Info.plist"`,
          IPHONEOS_DEPLOYMENT_TARGET: '15.1',
          PRODUCT_BUNDLE_IDENTIFIER: `"${bundleIdentifiers[extension.name]}"`,
          SWIFT_VERSION: '5.0',
          TARGETED_DEVICE_FAMILY: '"1,2"',
        });
      }
    }
    return mod;
  });
};
