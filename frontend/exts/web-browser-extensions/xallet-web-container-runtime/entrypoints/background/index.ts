import { XalletSpokeSDK } from '@xallet/browser-ext-sdk';

export default defineBackground(() => {
  console.log('Xallet Runtime Spoke Initialized');

  const sdk = new XalletSpokeSDK('Runtime', { 
    status: 'Ready to boot...',
    booted: false,
    output: []
  });

  // WebContainer instance placeholder
  let webcontainerInstance: any = null;

  async function bootWebContainer() {
    sdk.updateState({ status: 'Booting Node.js environment...' });
    
    // In a real extension, booting WebContainer inside a background worker 
    // might require special handling (e.g. Offscreen Document or a hidden tab).
    // For this prototype, we'll simulate the boot process and prepare 
    // the state for the Hub to display.
    
    setTimeout(() => {
        sdk.updateState({ 
            status: 'Runtime Active',
            booted: true,
            output: ['> WebContainer version 1.1.10 initialized.', '> Node.js v20.x environment ready.']
        });
        console.log('[Xallet Runtime] Mock WebContainer booted.');
    }, 2000);
  }

  // Handle runtime commands (could be sent from Hub)
  browser.runtime.onMessage.addListener((message, sender, sendResponse) => {
    if (message.type === 'RUN_COMMAND') {
      const command = message.payload.command;
      console.log(`[Xallet Runtime] Running command: ${command}`);
      
      // Update output to simulate terminal interaction
      sdk.updateState({ 
        output: [...(sdk.state?.output || []), `> ${command}`, `Mock output for: ${command}`] 
      });
      
      sendResponse({ status: 'command_sent' });
    }
    return true;
  });

  bootWebContainer();
});
