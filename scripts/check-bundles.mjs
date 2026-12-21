// Fails when a built web or phone bundle (web/dist, mobile/dist) contains something that must never reach a browser: a private key,
// a cloud or provider key, a database address with a password, or the names of server-only settings. Run after `npm run build`.
import { readdirSync, readFileSync, statSync, existsSync } from 'node:fs';
import { join } from 'node:path';

const roots = process.argv.slice(2).length ? process.argv.slice(2) : ['web/dist', 'mobile/dist'];
const forbidden = [
  [/-----BEGIN (RSA |EC |OPENSSH |PGP )?PRIVATE KEY-----/, 'a private key'],
  [/AKIA[0-9A-Z]{16}/, 'an AWS access key id'],
  [/\bsk-[A-Za-z0-9_-]{20,}/, 'an API key that starts with sk-'],
  [/mongodb(\+srv)?:\/\/[^\s"'/]+:[^\s"'@]+@/, 'a database address with a password'],
  [/\b(JWT_SECRET|AI_KEY_ENCRYPTION_KEY|JOBS_SECRET|CLOUDINARY_API_SECRET|R2_SECRET_ACCESS_KEY|BREVO_API_KEY|SEED_ADMIN_PASSWORD|BACKUP_PASSPHRASE)\b/, 'the name of a server-only setting'],
  [/\bsk\.eyJ[A-Za-z0-9_.-]{20,}/, 'a Mapbox secret token (sk.)'],
  [/xox[bap]-[A-Za-z0-9-]{10,}/, 'a Slack token'],
  [/gh[pousr]_[A-Za-z0-9]{30,}/, 'a GitHub token'],
];

function* files(dir) {
  for (const name of readdirSync(dir)) {
    const p = join(dir, name);
    const s = statSync(p);
    if (s.isDirectory()) yield* files(p);
    else if (/\.(js|mjs|css|html|json|map|txt|webmanifest|svg)$/i.test(name) && s.size < 20_000_000) yield p;
  }
}

let bad = 0;
let scanned = 0;
for (const root of roots) {
  if (!existsSync(root)) {
    console.error(`${root} does not exist: build the app first`);
    process.exit(2);
  }
  for (const f of files(root)) {
    scanned++;
    const text = readFileSync(f, 'utf8');
    for (const [re, what] of forbidden) {
      if (re.test(text)) {
        console.error(`${f}: contains ${what}`);
        bad++;
      }
    }
  }
}
if (bad) process.exit(1);
console.log(`bundles clean (${scanned} files)`);
