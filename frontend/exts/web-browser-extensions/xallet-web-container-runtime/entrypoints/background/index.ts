import { XalletSpokeSDK } from '@xallet/browser-ext-sdk';
import { WebContainer } from '@webcontainer/api';

export default defineBackground(() => {
  console.log('Xallet Runtime Spoke Initialized');

  let currentState = { 
    status: 'Ready to boot...',
    booted: false,
    output: ['WebContainer Runtime initializing...'],
    input: '', // Current input buffer
  };

  const sdk = new XalletSpokeSDK(
    'Runtime', 
    currentState,
    'entrypoints/runtime-ui/index.html' // Our UI for the terminal
  );

  let webcontainerInstance: WebContainer | null = null;
  let shellProcess: any = null; // Storing the shell process

  function updateInternalState(newState: Partial<typeof currentState>) {
    currentState = { ...currentState, ...newState };
    sdk.updateState(currentState);
    
    // Broadcast to our own Remote UI (the terminal iframe)
    browser.runtime.sendMessage({ 
        type: 'STATE_UPDATED', 
        payload: currentState 
    }).catch(() => {}); // Ignore if UI not open
  }

  // Handle requests from our own Remote UI (like getting initial state or sending commands)
  browser.runtime.onMessage.addListener((message, sender, sendResponse) => {
    if (message.type === 'GET_SPOKE_STATE') {
      sendResponse(currentState);
    }
    if (message.type === 'RUN_COMMAND') {
      const command = message.payload.command;
      if (shellProcess) {
        shellProcess.write(command + '
');
        updateInternalState({ output: [...currentState.output, `$ ${command}`] }); // Echo command
      } else {
        updateInternalState({ output: [...currentState.output, `Error: WebContainer not ready.`, `$ ${command}`] });
      }
      sendResponse({ status: 'command_sent' });
    }
    return true;
  });

  async function bootWebContainer() {
    updateInternalState({ status: 'Booting WebContainer...' });
    
    // Check if already booted
    if (webcontainerInstance) {
        updateInternalState({ status: 'WebContainer already booted.' });
        return;
    }

    webcontainerInstance = await WebContainer.boot();
    updateInternalState({ status: 'WebContainer booted, installing dependencies...' });

    // Write initial files
    await webcontainerInstance.mount({
      'index.js': {
        file: {
          contents: `
const express = require('express');
const app = express();
const port = 3111;

app.get('/', (req, res) => {
  res.send('Hello from WebContainer!');
});

app.listen(port, () => {
  console.log(`App listening on port \${port}`);
});
          `,
        },
      },
      'package.json': {
        file: {
          contents: `
{
  "name": "example-app",
  "type": "module",
  "dependencies": {
    "express": "^4.18.2"
  },
  "scripts": {
    "start": "node index.js"
  }
}
          `,
        },
      },
    });

    const installProcess = await webcontainerInstance.spawn('npm', ['install']);
    installProcess.output.pipeTo(new WritableStream({
        write(chunk) {
            updateInternalState({ output: [...currentState.output, chunk] });
        }
    }));
    const installExitCode = await installProcess.exit;
    console.log('NPM Install exited with code:', installExitCode);

    if (installExitCode !== 0) {
      updateInternalState({ status: `Install failed with code ${installExitCode}` });
      throw new Error('NPM install failed');
    }

    updateInternalState({ status: 'WebContainer ready.', booted: true, output: [...currentState.output, 'WebContainer ready. Type commands to interact.'] });

    // Start a shell process for interactive commands
    shellProcess = await webcontainerInstance.spawn('jsh', {
        terminal: {
            cols: 80,
            rows: 24,
        }
    });

    // Pipe shell output to the UI
    shellProcess.output.pipeTo(new WritableStream({
        write(chunk) {
            // Filter out echo and send only new output
            updateInternalState({ output: [...currentState.output, chunk] });
        }
    }));
  }

  bootWebContainer();
});
