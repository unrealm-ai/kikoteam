import { execFileSync } from 'node:child_process';
import { mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';

let renderer;
export function renderPrompt(template, values = {}) {
  if (!renderer) {
    const dir = mkdtempSync(join(tmpdir(), 'kiko-eval-prompts-'));
    const executable = join(dir, process.platform === 'win32' ? 'render-prompts.exe' : 'render-prompts');
    try {
      execFileSync('go', ['build', '-o', executable, './cmd/render-prompts'], {
        cwd: fileURLToPath(new URL('../../contracts/prompts/', import.meta.url)),
        stdio: ['ignore', 'ignore', 'pipe'],
      });
    } catch (cause) {
      rmSync(dir, { recursive: true, force: true });
      throw new Error('Could not build the Go renderer for the offline prompt evaluation.', { cause });
    }
    process.once('exit', () => rmSync(dir, { recursive: true, force: true }));
    renderer = executable;
  }
  return execFileSync(renderer, { input: JSON.stringify({ template, values }), encoding: 'utf8', maxBuffer: 8 * 1024 * 1024 });
}
