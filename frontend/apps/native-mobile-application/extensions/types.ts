export type XalletKeyboardInput = 'selection' | 'none';

export type XalletKeyboardOutput =
  | 'replace-selection'
  | 'insert'
  | 'open-app';

export type XalletKeyboardHandler =
  | {
      type: 'transform';
      transform: 'uppercase' | 'lowercase' | 'titlecase';
    }
  | {
      type: 'template';
      template: string;
    }
  | {
      type: 'app-intent';
      intent: string;
    }
  | {
      type: 'prompt';
      prompt: string;
      connectionId: string;
    };

export type XalletKeyboardAction = {
  id: string;
  label: string;
  input: XalletKeyboardInput;
  output: XalletKeyboardOutput;
  handler: XalletKeyboardHandler;
};

export type XalletMobileExtensionPermissions = {
  selection?: boolean;
  networkDomains?: string[];
  appIntents?: string[];
};

export type XalletMobileExtension = {
  manifestVersion: 1;
  id: string;
  name: string;
  version: string;
  description?: string;
  permissions: XalletMobileExtensionPermissions;
  keyboard: {
    actions: XalletKeyboardAction[];
  };
};

export type XalletInstalledMobileExtension = {
  enabled: boolean;
  installedAt: string;
  manifest: XalletMobileExtension;
};

export type XalletMobileExtensionRegistry = {
  version: 1;
  revision: number;
  extensions: XalletInstalledMobileExtension[];
};

export type XalletProjectedKeyboardAction = XalletKeyboardAction & {
  extensionId: string;
};

export type XalletKeyboardProjection = {
  version: 1;
  revision: number;
  generatedAt: string;
  actions: XalletProjectedKeyboardAction[];
};
