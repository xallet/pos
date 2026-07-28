import type { XalletMobileExtension } from './types';

export const XALLET_KEYBOARD_STARTER_PACK: XalletMobileExtension = {
  manifestVersion: 1,
  id: 'xallet.keyboard-starter',
  name: 'Keyboard Starter',
  version: '1.0.0',
  description: 'Offline text transforms, a reusable phrase, and a safe wallet handoff.',
  permissions: {
    selection: true,
    appIntents: ['wallet.action.compose'],
  },
  keyboard: {
    actions: [
      {
        id: 'uppercase',
        label: 'UPPER',
        input: 'selection',
        output: 'replace-selection',
        handler: { type: 'transform', transform: 'uppercase' },
      },
      {
        id: 'lowercase',
        label: 'lower',
        input: 'selection',
        output: 'replace-selection',
        handler: { type: 'transform', transform: 'lowercase' },
      },
      {
        id: 'titlecase',
        label: 'Title Case',
        input: 'selection',
        output: 'replace-selection',
        handler: { type: 'transform', transform: 'titlecase' },
      },
      {
        id: 'thanks',
        label: 'Thanks!',
        input: 'none',
        output: 'insert',
        handler: { type: 'template', template: 'Thanks!' },
      },
      {
        id: 'wallet-compose',
        label: 'Wallet',
        input: 'selection',
        output: 'open-app',
        handler: { type: 'app-intent', intent: 'wallet.action.compose' },
      },
    ],
  },
};
