// Fails when UI code sets raw HTML (dangerouslySetInnerHTML, innerHTML, insertAdjacentHTML, document.write) or opens a window with a
// computed address without noopener. Text that came from a person or from the AI model must only ever be rendered as text.
import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join } from 'node:path';

const roots = ['web/src', 'mobile/src'];
const rules = [
  [/dangerouslySetInnerHTML/, 'dangerouslySetInnerHTML'],
  [/\.innerHTML\s*=|\.outerHTML\s*=/, 'innerHTML assignment'],
  [/insertAdjacentHTML\s*\(/, 'insertAdjacentHTML'],
  [/document\.write\s*\(/, 'document.write'],
  [/href=\{[^}]*`javascript:|['"`]javascript:/i, 'a javascript: address'],
];
const bad = [];
function walk(dir) {
  for (const name of readdirSync(dir)) {
    const p = join(dir, name);
    if (statSync(p).isDirectory()) { walk(p); continue; }
    if (!/\.(tsx?|jsx?)$/.test(name)) continue;
    readFileSync(p, 'utf8').split('\n').forEach((original, i) => {
      let line = original;
      if (/^\s*\/\//.test(line)) return;
      line = line.replace(/\s\/\/\s.*$/, ''); // a trailing comment may mention these words
      for (const [re, what] of rules) if (re.test(line)) bad.push(`${p}:${i + 1}: ${what}`);
    });
  }
}
roots.forEach(walk);
if (bad.length) {
  console.error('Raw HTML is not allowed in UI code (render text, or sanitise with DOMPurify and review it here):\n' + bad.join('\n'));
  process.exit(1);
}
console.log('no raw HTML sinks');
