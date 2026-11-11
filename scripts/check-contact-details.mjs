// Fails when UI code shows a contact detail nobody has verified: a hotline or toll-free line, an invented government e-mail address, or the placeholder numbers that used to stand in for support. During the pilot support is the in-app chat only; a real phone
// number or address is added deliberately, with its source in a comment on the same line (`// verified: <where from>`).
// An example number in a form field's placeholder or hint is fine, and so is a tel: link to a number a member entered themselves.
import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join } from 'node:path';

const roots = ['web/src', 'mobile/src'];
const rules = [
  [/\b0917[ -]?123[ -]?4567\b|\b09171234567\b/, 'the placeholder support number 0917 123 4567'],
  [/\(088\)\s*856-2753|917\s*842\s*5481/, 'the unverified DA hotline numbers'],
  [/toll[ -]?free/i, 'a "toll free" line'],
  [/(?<![-\w])hotline(?![-\w])/i, 'a hotline (a CSS class such as help-card-hotline is not text)'],
  [/[A-Za-z0-9._-]+@[A-Za-z0-9.-]*\.gov\.ph/i, 'a gov.ph e-mail address'],
];
const allowed = /placeholder=|phoneOk|Enter a mobile number like|verified:/;
const bad = [];
function walk(dir) {
  for (const name of readdirSync(dir)) {
    const p = join(dir, name);
    if (statSync(p).isDirectory()) { walk(p); continue; }
    if (!/\.(tsx?|jsx?)$/.test(name)) continue;
    readFileSync(p, 'utf8').split('\n').forEach((line, i) => {
      if (allowed.test(line) || /^\s*\/\//.test(line)) return;
      for (const [re, what] of rules) if (re.test(line)) bad.push(`${p}:${i + 1}: ${what}`);
    });
  }
}
for (const r of roots) walk(r);
if (bad.length) {
  console.error('Unverified contact details in UI code:\n' + bad.join('\n'));
  process.exit(1);
}
console.log('no unverified contact details');
