import { createFileTools } from './files.js';
import { describeTool } from './definitions.js';
import { processTools } from './process/tools.js';

// Derived from the same pinned factories as the live server. Consumers may
// preseed these definitions, then replace the entire binding after discovery.
const tools = createFileTools('/workspace').map(describeTool);
if (process.argv.includes('--all')) {
  // Use project-relative arguments; the runtime fills the actual cwd.
  const bash = [...processTools('').values()].map(({ definition }) => definition);
  const cwd = bash.find((tool) => tool.name === 'bash_start')?.inputSchema.properties?.cwd;
  if (typeof cwd !== 'object' || cwd === null || !Reflect.deleteProperty(cwd, 'default')) {
    throw new Error('Missing Bash working-directory definition.');
  }
  process.stdout.write(JSON.stringify({ tools: [...tools, ...bash] }, null, 2) + '\n');
} else {
  process.stdout.write(JSON.stringify({ pi_version: '1.5.2', tools }, null, 2) + '\n');
}
