import { createDecipheriv, createECDH, hkdfSync, randomBytes } from 'node:crypto';
import { createServer, type IncomingMessage } from 'node:http';
import type { AddressInfo } from 'node:net';

/** A browser's side of a push subscription (key pair and auth secret) and a fake push service that decrypts what it receives. */
export interface Device { ecdh: ReturnType<typeof createECDH>; auth: Buffer; keys: { p256dh: string; auth: string } }

export function newDevice(): Device {
  const ecdh = createECDH('prime256v1');
  ecdh.generateKeys();
  const auth = randomBytes(16);
  return { ecdh, auth, keys: { p256dh: ecdh.getPublicKey().toString('base64url'), auth: auth.toString('base64url') } };
}

/** Decrypts an aes128gcm web push body (RFC 8188 and RFC 8291) as the device would. */
export function open(device: Device, body: Buffer): string {
  const salt = body.subarray(0, 16);
  const idlen = body[20];
  const asPub = body.subarray(21, 21 + idlen);
  const ct = body.subarray(21 + idlen);
  const secret = device.ecdh.computeSecret(asPub);
  const info = Buffer.concat([Buffer.from('WebPush: info\0'), device.ecdh.getPublicKey(), asPub]);
  const ikm = Buffer.from(hkdfSync('sha256', secret, device.auth, info, 32));
  const cek = Buffer.from(hkdfSync('sha256', ikm, salt, Buffer.from('Content-Encoding: aes128gcm\0'), 16));
  const nonce = Buffer.from(hkdfSync('sha256', ikm, salt, Buffer.from('Content-Encoding: nonce\0'), 12));
  const d = createDecipheriv('aes-128-gcm', cek, nonce);
  d.setAuthTag(ct.subarray(ct.length - 16));
  let plain = Buffer.concat([d.update(ct.subarray(0, ct.length - 16)), d.final()]);
  let end = plain.length;
  while (end > 0 && plain[end - 1] === 0) end--;
  if (plain[end - 1] !== 2) throw new Error('bad padding delimiter');
  plain = plain.subarray(0, end - 1);
  return plain.toString('utf8');
}

export interface Received { path: string; headers: IncomingMessage['headers']; body: Buffer }

/** A push service on this machine (the API is started with WEBPUSH_ALLOW_PRIVATE_URLS so it may send here). */
export async function startPushService(): Promise<{ url: string; received: Received[]; close: () => Promise<void> }> {
  const received: Received[] = [];
  const server = createServer((req, res) => {
    const chunks: Buffer[] = [];
    req.on('data', (c) => chunks.push(c));
    req.on('end', () => { received.push({ path: req.url ?? '', headers: req.headers, body: Buffer.concat(chunks) }); res.writeHead(201); res.end(); });
  });
  await new Promise<void>((r) => server.listen(0, '127.0.0.1', r));
  const port = (server.address() as AddressInfo).port;
  return { url: `http://127.0.0.1:${port}`, received, close: () => new Promise<void>((r) => server.close(() => r())) };
}

/** Waits until `n` pushes have arrived (or fails after the timeout). */
export async function waitFor(received: Received[], n: number, ms = 8000): Promise<void> {
  const end = Date.now() + ms;
  while (received.length < n && Date.now() < end) await new Promise((r) => setTimeout(r, 100));
  if (received.length < n) throw new Error(`expected ${n} pushes, got ${received.length}`);
}
