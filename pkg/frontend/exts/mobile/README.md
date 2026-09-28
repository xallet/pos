# @xallet/mobile

`@xallet/mobile` is the native-first mobile SDK package.

The primary implementations live in `ios/` and `android/`. Portable extension
contracts live in `contracts/`. Expo uses thin shims in `expo/` to call the
native implementations rather than reimplementing mobile behavior in
TypeScript.

## Exports

- `@xallet/mobile` and `@xallet/mobile/contracts`: portable registry and
  keyboard-projection contracts.
- `@xallet/mobile/expo/link`: Link identity, pairing, lifecycle, and capability
  inbox bridge.
- `@xallet/mobile/expo/nearby`: Nearby native hosting bridge.
- `@xallet/mobile/expo/keyboard`: keyboard registry, projection, settings, and
  keyboard-event bridge.
- `@xallet/mobile/expo/share`: share-event inbox bridge.
- `@xallet/mobile/expo/plugin`: Expo config plugin that installs the iOS share
  and keyboard extension targets during prebuild.

Android share and keyboard components are declared by the package's Android
manifest. Native and Flutter integrations can bind the same Swift and Kotlin
implementations without using the Expo shims.
