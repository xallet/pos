const task = process.env.XALLET_TASK || process.argv.slice(2).join(' ') || 'health-check';

const result = {
  ok: true,
  runner: 'local-script-runner',
  task,
  cwd: process.cwd(),
  timestamp: new Date().toISOString(),
};

console.log(JSON.stringify(result, null, 2));
