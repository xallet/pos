import {
  getNativeMobileExtensionRegistry,
  setNativeMobileExtensionState,
} from '@/services/link-engine';
import type {
  XalletInstalledMobileExtension,
  XalletKeyboardAction,
  XalletKeyboardProjection,
  XalletMobileExtension,
  XalletMobileExtensionRegistry,
} from '@/extension-contracts/types';

const EMPTY_REGISTRY: XalletMobileExtensionRegistry = {
  version: 1,
  revision: 0,
  extensions: [],
};

export async function getMobileExtensionRegistry(): Promise<XalletMobileExtensionRegistry> {
  const raw = await getNativeMobileExtensionRegistry();
  if (!raw) return EMPTY_REGISTRY;
  return parseRegistry(raw);
}

export async function installMobileExtension(
  manifest: XalletMobileExtension,
): Promise<XalletMobileExtensionRegistry> {
  validateManifest(manifest);
  const registry = await getMobileExtensionRegistry();
  const installed: XalletInstalledMobileExtension = {
    enabled: true,
    installedAt: new Date().toISOString(),
    manifest,
  };
  const extensions = registry.extensions.filter(
    (extension) => extension.manifest.id !== manifest.id,
  );
  return saveRegistry({
    version: 1,
    revision: registry.revision + 1,
    extensions: [...extensions, installed],
  });
}

export async function setMobileExtensionEnabled(
  extensionId: string,
  enabled: boolean,
): Promise<XalletMobileExtensionRegistry> {
  const registry = await getMobileExtensionRegistry();
  let found = false;
  const extensions = registry.extensions.map((extension) => {
    if (extension.manifest.id !== extensionId) return extension;
    found = true;
    return { ...extension, enabled };
  });
  if (!found) throw new Error(`Mobile extension ${extensionId} is not installed.`);
  return saveRegistry({
    ...registry,
    revision: registry.revision + 1,
    extensions,
  });
}

export async function uninstallMobileExtension(
  extensionId: string,
): Promise<XalletMobileExtensionRegistry> {
  const registry = await getMobileExtensionRegistry();
  return saveRegistry({
    ...registry,
    revision: registry.revision + 1,
    extensions: registry.extensions.filter(
      (extension) => extension.manifest.id !== extensionId,
    ),
  });
}

async function saveRegistry(
  registry: XalletMobileExtensionRegistry,
): Promise<XalletMobileExtensionRegistry> {
  const projection = createKeyboardProjection(registry);
  await setNativeMobileExtensionState(
    JSON.stringify(registry),
    JSON.stringify(projection),
  );
  return registry;
}

export function createKeyboardProjection(
  registry: XalletMobileExtensionRegistry,
): XalletKeyboardProjection {
  return {
    version: 1,
    revision: registry.revision,
    generatedAt: new Date().toISOString(),
    actions: registry.extensions
      .filter((extension) => extension.enabled)
      .flatMap((extension) => extension.manifest.keyboard.actions
        .filter(isKeyboardExecutable)
        .map((action) => ({
          ...action,
          extensionId: extension.manifest.id,
        }))),
  };
}

function isKeyboardExecutable(action: XalletKeyboardAction) {
  // Network prompts stay out of the keyboard until shared credential handling is explicit.
  return action.handler.type !== 'prompt';
}

function parseRegistry(raw: string): XalletMobileExtensionRegistry {
  const value: unknown = JSON.parse(raw);
  if (!isRecord(value) || value.version !== 1 || !Array.isArray(value.extensions)) {
    throw new Error('The stored mobile extension registry is invalid.');
  }
  const registry = value as unknown as XalletMobileExtensionRegistry;
  registry.extensions.forEach((extension) => validateManifest(extension.manifest));
  return registry;
}

function validateManifest(manifest: XalletMobileExtension) {
  if (!isRecord(manifest) || !isRecord(manifest.permissions) || !isRecord(manifest.keyboard)) {
    throw new Error('The mobile extension manifest is malformed.');
  }
  if (manifest.manifestVersion !== 1) {
    throw new Error(`Unsupported mobile extension manifest version: ${manifest.manifestVersion}`);
  }
  if (!/^[a-z0-9]+(?:[._-][a-z0-9]+)*$/.test(manifest.id)) {
    throw new Error(`Invalid mobile extension id: ${manifest.id}`);
  }
  if (
    typeof manifest.name !== 'string'
    || typeof manifest.version !== 'string'
    || !manifest.name.trim()
    || !manifest.version.trim()
  ) {
    throw new Error('Mobile extensions require a name and version.');
  }
  if (!Array.isArray(manifest.keyboard.actions) || manifest.keyboard.actions.length > 24) {
    throw new Error('Mobile extensions may define at most 24 keyboard actions.');
  }
  const ids = new Set<string>();
  for (const action of manifest.keyboard.actions) {
    if (
      !isRecord(action)
      || typeof action.id !== 'string'
      || !/^[a-z0-9]+(?:[._-][a-z0-9]+)*$/.test(action.id)
      || typeof action.label !== 'string'
      || action.label.length === 0
      || action.label.length > 28
      || !['selection', 'none'].includes(action.input)
      || !['replace-selection', 'insert', 'open-app'].includes(action.output)
      || !isRecord(action.handler)
    ) {
      throw new Error('The mobile extension contains an invalid keyboard action.');
    }
    if (ids.has(action.id)) {
      throw new Error(`Duplicate keyboard action id: ${action.id}`);
    }
    ids.add(action.id);
    if (action.input === 'selection' && manifest.permissions.selection !== true) {
      throw new Error(`Keyboard action ${action.id} requires selection permission.`);
    }
    if (
      action.handler.type === 'transform'
      && !['uppercase', 'lowercase', 'titlecase'].includes(action.handler.transform)
    ) {
      throw new Error(`Keyboard action ${action.id} has an invalid transform.`);
    }
    if (
      action.handler.type === 'template'
      && (typeof action.handler.template !== 'string' || action.handler.template.length > 4000)
    ) {
      throw new Error(`Keyboard action ${action.id} has an invalid template.`);
    }
    if (
      action.handler.type === 'app-intent'
      && (
        typeof action.handler.intent !== 'string'
        || !manifest.permissions.appIntents?.includes(action.handler.intent)
      )
    ) {
      throw new Error(`Keyboard action ${action.id} has not declared ${action.handler.intent}.`);
    }
    if (
      action.handler.type === 'prompt'
      && (
        typeof action.handler.prompt !== 'string'
        || action.handler.prompt.length === 0
        || action.handler.prompt.length > 4000
        || typeof action.handler.connectionId !== 'string'
        || action.handler.connectionId.length === 0
      )
    ) {
      throw new Error(`Keyboard action ${action.id} has an invalid prompt handler.`);
    }
    if (!['transform', 'template', 'app-intent', 'prompt'].includes(action.handler.type)) {
      throw new Error(`Keyboard action ${action.id} uses an unsupported handler.`);
    }
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null;
}
