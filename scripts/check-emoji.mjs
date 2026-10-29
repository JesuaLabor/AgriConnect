#!/usr/bin/env node
// Fails when UI source contains emoji outside the allow-list.
// UI chrome uses <Icon name="..."/> (web/src/components/Icon.tsx, mobile/src/components/Icon.tsx); only produce/crop emoji and data files may keep emoji.
// Usage: node scripts/check-emoji.mjs [file ...]   (no args = web/src and mobile/src)
import { execFileSync } from 'node:child_process';
import { existsSync, readFileSync } from 'node:fs';

// Text-style glyphs we keep on purpose (plan decision D3); the cross is now an icon.
const TEXT_GLYPHS = new Set(['✓', '★', '➤', '⬆', '⏚']);
// Produce / crop emoji: they identify the crop on a card and have no icon equivalent.
const PRODUCE = new Set(['🌽', '🍅', '🍌', '🥔', '🍆', '🧅', '🧄', '🥭', '🍚', '🍯', '🐟', '🐓', '🌶', '🍠', '🍃']);
// Files whose emoji are data (category icons, reactions).
const DATA_FILES = [
  'web/src/types/produce.ts',
  'web/src/data/cropEmoji.ts',
  'web/src/components/community/ReactionPicker.tsx',
];

const BASE = '[\\u{1F000}-\\u{1FAFF}\\u2600-\\u27BF\\u2B00-\\u2BFF\\u2300-\\u23FF\\u2139\\u21A9]';
const SEQ = new RegExp(`${BASE}\\uFE0F?(?:\\u200D${BASE}\\uFE0F?)*|[\\uFE0F\\u200D]`, 'gu');

const files = process.argv.length > 2
  ? process.argv.slice(2)
  : execFileSync('git', ['ls-files', '--cached', '--others', '--exclude-standard', 'web/src', 'mobile/src'], { encoding: 'utf8' })
      .split('\n').filter((f) => /\.(tsx?|css)$/.test(f) && existsSync(f)); // a file deleted in the working tree is still listed by --cached

let bad = 0;
for (const f of files) {
  if (DATA_FILES.includes(f)) continue;
  readFileSync(f, 'utf8').split('\n').forEach((line, i) => {
    if (line.includes('// emoji-ok:')) return; // deliberate keeps (crop lookups, DOM image fallbacks)
    for (const m of line.matchAll(SEQ)) {
      const bare = m[0].replace(/️/g, '');
      if (TEXT_GLYPHS.has(bare) || PRODUCE.has(bare)) continue;
      console.log(`${f}:${i + 1}: ${JSON.stringify(m[0])}  ${line.trim().slice(0, 90)}`);
      bad++;
    }
  });
}
console.log(bad ? `\n${bad} emoji outside the allow-list` : 'no stray emoji');
process.exit(bad ? 1 : 0);
