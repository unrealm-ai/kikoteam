// Same file format and one-pass substitution as prompts.go.
import { readFileSync } from 'node:fs';

const copies = new Map();

function loadPrompt(name) {
  if (copies.has(name)) return copies.get(name);
  let text = readFileSync(new URL(name + '.md', import.meta.url), 'utf8').replace(/\n$/, '');
  if (text.startsWith('<!-- ')) {
    const end = text.indexOf(' -->\n');
    if (end === -1) throw Error('Invalid prompt comment: ' + name);
    text = text.slice(end + 5);
  }
  copies.set(name, text);
  return text;
}

export function readPrompt(name, values = {}) {
  return loadPrompt(name).replace(/\{\{([a-z][a-z0-9_]*)\}\}/g, (_token, key) => {
    if (!Object.hasOwn(values, key)) throw Error('Missing prompt value ' + key + ' for ' + name);
    return values[key];
  });
}
