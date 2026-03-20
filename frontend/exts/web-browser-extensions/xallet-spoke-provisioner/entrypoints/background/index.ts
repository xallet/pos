import { XalletSpokeSDK } from '@xallet/browser-ext-sdk';
import { Ollama } from 'ollama/browser';

export default defineBackground(() => {
  console.log('Xallet Provisioner Spoke Initialized');

  const ollama = new Ollama({ host: 'http://localhost:11434' });

  let currentState = { 
    status: 'Idle', 
    logs: ['Provisioner agent ready.'],
    activeTask: null as string | null
  };

  const sdk = new XalletSpokeSDK(
    'Provisioner', 
    currentState,
    'entrypoints/provisioner-ui/index.html'
  );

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
    
    if (message.type === 'START_TASK') {
        const task = message.payload.task;
        startAgentTask(task);
        sendResponse({ status: 'started' });
    }
    return true;
  });

  async function startAgentTask(taskName: string) {
    if (currentState.activeTask) return;
    
    updateInternalState({ 
        status: `Running: ${taskName}`, 
        activeTask: taskName,
        logs: [...currentState.logs, `Starting task: ${taskName}`] 
    });

    try {
        // Mock agent loop for Phase 1
        await new Promise(r => setTimeout(r, 1000));
        updateInternalState({ logs: [...currentState.logs, 'Agent: Analyzing page...'] });
        
        await new Promise(r => setTimeout(r, 1000));
        updateInternalState({ logs: [...currentState.logs, 'Agent: Found "Sign Up" button.'] });

        // Connect to Ollama check
        try {
            updateInternalState({ logs: [...currentState.logs, 'Agent: Checking reasoning engine (Ollama)...'] });
            await ollama.list(); 
            updateInternalState({ logs: [...currentState.logs, 'Agent: Reasoning engine online.'] });
        } catch (e) {
            updateInternalState({ logs: [...currentState.logs, 'Agent: Warning - Ollama unreachable. Is it running?'] });
        }

        updateInternalState({ status: 'Idle', activeTask: null, logs: [...currentState.logs, 'Task completed (Mock).'] });

    } catch (e: any) {
        updateInternalState({ 
            status: 'Error', 
            activeTask: null,
            logs: [...currentState.logs, `Error: ${e.message}`] 
        });
    }
  }
});
