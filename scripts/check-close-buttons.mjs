#!/usr/bin/env node
// Fails when a dialog's close (X) button is written by hand instead of with <CloseButton> (web/src/components/CloseButton.tsx).
// A hand-made small round button is stretched into an oval by the global 52px minimum button height.
// Usage: node scripts/check-close-buttons.mjs [file ...]   (no args = web/src)
import { execFileSync } from 'node:child_process';
import { existsSync, readFileSync } from 'node:fs';

const ALLOWED = ['web/src/components/CloseButton.tsx'];
const files = process.argv.length > 2
  ? process.argv.slice(2)
  : execFileSync('git', ['ls-files', '--cached', '--others', '--exclude-standard', 'web/src'], { encoding: 'utf8' })
      .split('\n').filter((f) => f.endsWith('.tsx') && existsSync(f));

// a <button> whose only content is the close icon (or a bare x glyph), or whose label starts with Close
const HAND_MADE = [
  /<button\b[^>]*>\s*(?:<span[^>]*>)?\s*<Icon name="close"\s*\/>\s*(?:<\/span>)?\s*<\/button>/g,
  /<button\b[^>]*>\s*[×✕✖]\s*<\/button>/g,
  /<button\b[^>]*aria-label="Close[^"]*"/g,
];

let bad = 0;
for (const f of files) {
  if (ALLOWED.includes(f)) continue;
  const src = readFileSync(f, 'utf8');
  for (const re of HAND_MADE) {
    for (const m of src.matchAll(re)) {
      const line = src.slice(0, m.index).split('\n').length;
      console.error(`${f}:${line}: hand-made close button; use <CloseButton onClick={...} label="..." />`);
      bad++;
    }
  }
}
if (bad) process.exit(1);
console.log('close buttons ok');
