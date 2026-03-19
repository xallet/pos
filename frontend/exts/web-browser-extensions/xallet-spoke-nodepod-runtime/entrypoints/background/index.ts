import { XalletSpokeSDK } from '@xallet/browser-ext-sdk';
import { Nodepod } from '@nodepod/js';

export default defineBackground(() => {
  console.log('Xallet Nodepod Runtime Spoke Initialized');

  let currentState = { 
    status: 'Ready to boot...',
    booted: false,
    output: ['Nodepod Runtime initializing...'],
    input: '',
  };

  const sdk = new XalletSpokeSDK(
    'Nodepod Runtime', // Changed name for clarity in Hub
    currentState,
    'entrypoints/runtime-ui/index.html'
  );

  let nodepodInstance: Nodepod | null = null;

  function updateInternalState(newState: Partial<typeof currentState>) {
    currentState = { ...currentState, ...newState };
    sdk.updateState(currentState);
    
    browser.runtime.sendMessage({ 
        type: 'STATE_UPDATED', 
        payload: currentState 
    }).catch(() => {});
  }

  browser.runtime.onMessage.addListener((message, sender, sendResponse) => {
    if (message.type === 'GET_SPOKE_STATE') {
      sendResponse(currentState);
    }
    if (message.type === 'RUN_COMMAND') {
      const command = message.payload.command;
      if (nodepodInstance && nodepodInstance.fs) { // Assuming Nodepod has a way to execute
        // Nodepod doesn't expose a direct 'shell' process like WebContainer's jsh.
        // We'll treat commands as Node.js code to evaluate or commands to simulate.
        // For a true shell, a more complex integration or a different Nodepod feature would be needed.
        updateInternalState({ output: [...currentState.output, `$ ${command}`] });
        
        try {
          // This is a simplified execution. In reality, you'd execute a file or a script.
          // For now, we'll just echo the command and simulate output.
          updateInternalState({ output: [...currentState.output, `(Nodepod simulated output for: "${command}")`] });
        } catch (e: any) {
          updateInternalState({ output: [...currentState.output, `Error: ${e.message}`] });
        }
      } else {
        updateInternalState({ output: [...currentState.output, `Error: Nodepod not ready.`, `$ ${command}`] });
      }
      sendResponse({ status: 'command_sent' });
    }
    return true;
  });

  async function bootNodepod() {
    updateInternalState({ status: 'Booting Nodepod...' });
    
    if (nodepodInstance) {
        updateInternalState({ status: 'Nodepod already booted.' });
        return;
    }

    try {
        nodepodInstance = await Nodepod.create(); // Assuming Nodepod.create()
        // Example: Mount a file system (this part needs Nodepod's specific API)
        // await nodepodInstance.fs.writeFile('/index.js', 'console.log("Hello from Nodepod!");');
        
        updateInternalState({ 
            status: 'Nodepod ready.', 
            booted: true, 
            output: [...currentState.output, 'Nodepod ready. Type commands to interact (simulated).'] 
        });
        console.log('[Xallet Nodepod Runtime] Nodepod booted.');
    } catch (e: any) {
        updateInternalState({ status: `Nodepod boot failed: ${e.message}`, output: [...currentState.output, `Error: ${e.message}`] });
        console.error('[Xallet Nodepod Runtime] Nodepod boot failed:', e);
    }
  }

  bootNodepod();
});
