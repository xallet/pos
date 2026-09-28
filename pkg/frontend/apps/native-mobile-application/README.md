# Native mobile reference application

This Expo application consumes Xallet's portable mobile libraries as a reference
client. Shared behavior lives in workspace packages under `pkg/frontend/exts/`:

- `@xallet/link` provides Link peer transport, pairing, runtime state, and event
  synchronization.
- `@xallet/mobile-native/link` provides protected native identity, signing,
  pairing custody, capability inbox, and keyboard integration.
- `@xallet/mobile-extension` provides extension contracts, validation,
  registry lifecycle, and keyboard projection.
- `@xallet/passport` and `@xallet/nearby` provide portable capability workflows.
- `@xallet/mobile-native/nearby` provides native Nearby session hosting.

The app's `services/mobile-link-client.ts` is the composition root for Expo
platform identity and the native Link adapter. A development build is required
for native peer identity, Browser Passport, keyboard, and Nearby host
capabilities; these are unavailable in Expo Go.

From the repository root, check the reference app with:

```bash
npx tsc --noEmit -p pkg/frontend/apps/native-mobile-application/tsconfig.json
```
