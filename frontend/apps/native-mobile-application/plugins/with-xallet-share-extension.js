const {
  IOSConfig,
  withDangerousMod,
  withXcodeProject,
} = require('expo/config-plugins');
const fs = require('fs');
const path = require('path');

const TARGET_NAME = 'XalletShareExtension';

module.exports = function withXalletShareExtension(config, options = {}) {
  const bundleIdentifier = config.ios?.bundleIdentifier;
  if (!bundleIdentifier) throw new Error('Xallet share extension requires expo.ios.bundleIdentifier');

  const appGroup = options.appGroup || `group.${bundleIdentifier}`;
  const extensionBundleIdentifier =
    options.bundleIdentifier || `${bundleIdentifier}.ShareExtension`;

  config = withDangerousMod(config, [
    'ios',
    async (mod) => {
      const destination = path.join(mod.modRequest.platformProjectRoot, TARGET_NAME);
      const source = path.join(mod.modRequest.projectRoot, 'modules/xallet-link-engine/ios-extension');
      fs.mkdirSync(destination, { recursive: true });
      for (const filename of [
        'ShareViewController.swift',
        'XalletCapabilityInbox.swift',
        `${TARGET_NAME}-Info.plist`,
        `${TARGET_NAME}.entitlements`,
      ]) {
        let contents = fs.readFileSync(path.join(source, filename), 'utf8');
        contents = contents.replaceAll('__XALLET_APP_GROUP__', appGroup);
        fs.writeFileSync(path.join(destination, filename), contents);
      }
      return mod;
    },
  ]);

  config = withXcodeProject(config, (mod) => {
    const project = mod.modResults;
    if (project.pbxTargetByName(TARGET_NAME)) return mod;

    const target = project.addTarget(
      TARGET_NAME,
      'app_extension',
      TARGET_NAME,
      extensionBundleIdentifier,
    );
    project.addBuildPhase(
      [
        `${TARGET_NAME}/ShareViewController.swift`,
        `${TARGET_NAME}/XalletCapabilityInbox.swift`,
      ],
      'PBXSourcesBuildPhase',
      'Sources',
      target.uuid,
    );
    project.addFramework('UIKit.framework', { target: target.uuid });
    project.addFramework('UniformTypeIdentifiers.framework', { target: target.uuid });

    const configurations = IOSConfig.XcodeUtils.getBuildConfigurationsForListId(
      project,
      target.pbxNativeTarget.buildConfigurationList,
    );
    for (const [, configuration] of configurations) {
      Object.assign(configuration.buildSettings, {
        CODE_SIGN_ENTITLEMENTS: `"${TARGET_NAME}/${TARGET_NAME}.entitlements"`,
        GENERATE_INFOPLIST_FILE: 'NO',
        IPHONEOS_DEPLOYMENT_TARGET: '15.1',
        PRODUCT_BUNDLE_IDENTIFIER: `"${extensionBundleIdentifier}"`,
        SWIFT_VERSION: '5.0',
        TARGETED_DEVICE_FAMILY: '"1,2"',
      });
    }
    return mod;
  });

  return config;
};
