import { MobileExtensionRegistry, createKeyboardProjection } from '@xallet/mobile-extension';
import type { XalletMobileExtension, XalletMobileExtensionRegistry } from '@xallet/mobile-extension';
import { getNativeMobileExtensionRegistry, setNativeMobileExtensionState } from '@/services/link-engine';

const registry = new MobileExtensionRegistry({
  readRegistry: getNativeMobileExtensionRegistry,
  writeState: setNativeMobileExtensionState,
});

export const getMobileExtensionRegistry = () => registry.get();
export const installMobileExtension = (manifest: XalletMobileExtension) => registry.install(manifest);
export const setMobileExtensionEnabled = (id: string, enabled: boolean) => registry.setEnabled(id, enabled);
export const uninstallMobileExtension = (id: string) => registry.uninstall(id);
export { createKeyboardProjection };
export type { XalletMobileExtensionRegistry };
