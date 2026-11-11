import { expect, test } from '../helpers/fixtures';
import { API, ONE_COPY, call } from '../helpers/api';
import { readState } from '../helpers/state';

// Phase 2 of SCALING_PLAN.md: GET /api/events is a server-sent event stream that says THAT something changed, to the right person only.

async function openStream(token: string, base = API) {
  const ctrl = new AbortController();
  const res = await fetch(`${base}/api/events`, { headers: { Authorization: `Bearer ${token}`, Accept: 'text/event-stream' }, signal: ctrl.signal });
  const reader = res.body!.getReader();
  const decoder = new TextDecoder();
  let buffer = '';
  /** The next event block with a name (heartbeat comments are skipped), or null after `ms`. */
  const next = async (ms = 4000): Promise<{ name: string; data: string } | null> => {
    const deadline = Date.now() + ms;
    for (;;) {
      const cut = buffer.indexOf('\n\n');
      if (cut >= 0) {
        const block = buffer.slice(0, cut);
        buffer = buffer.slice(cut + 2);
        const name = /^event: (.*)$/m.exec(block)?.[1];
        const data = /^data: (.*)$/m.exec(block)?.[1] ?? '';
        if (name) return { name, data };
        continue;
      }
      const left = deadline - Date.now();
      if (left <= 0) return null;
      const chunk = await Promise.race([reader.read(), new Promise<null>((r) => setTimeout(() => r(null), left))]);
      if (chunk === null || chunk.done) return null;
      buffer += decoder.decode(chunk.value, { stream: true });
    }
  };
  return { res, next, close: () => ctrl.abort() };
}

test('the stream needs a session, and carries only your own kinds of change', async () => {
  const s = readState();
  expect((await fetch(`${API}/api/events`)).status).toBe(401);

  const admin = await openStream(s.tokens.adminA);
  const farmer = await openStream(s.tokens.farmerA);
  try {
    expect(admin.res.status).toBe(200);
    expect(admin.res.headers.get('content-type')).toContain('text/event-stream');
    expect(admin.res.headers.get('cache-control')).toContain('no-store');
    expect(admin.res.headers.get('content-encoding')).toBeNull(); // events are never compressed
    expect((await admin.next())?.name).toBe('ready');
    expect((await farmer.next())?.name).toBe('ready');

    // a farmer writes to the admin: only the admin hears of it, and the event holds a kind, not the text
    const adminId = (await call('GET', '/users/me', undefined, s.tokens.adminA)).body.id as string;
    const secret = `private words ${Date.now()}`;
    const made = await call('POST', '/chat/conversations', { recipientId: adminId, initialMessage: secret }, s.tokens.farmerA);
    expect(made.status, JSON.stringify(made.body)).toBeLessThan(300);
    const got = await admin.next();
    expect(got?.name).toBe('notification');
    expect(JSON.parse(got!.data)).toEqual({ type: 'notification', kind: 'chat_message' });
    expect(got!.data).not.toContain('private words');
    expect(await farmer.next(1000)).toBeNull(); // nothing for the sender

    // reading in one tab tells the person's other tabs
    expect((await call('PUT', '/notifications/read-all', {}, s.tokens.adminA)).status).toBe(200);
    expect((await admin.next())?.name).toBe('read');
  } finally {
    admin.close();
    farmer.close();
  }
});

test('a person may hold three streams on a copy, and a fourth is refused (the limit is per API copy)', async () => {
  const s = readState();
  const open: Awaited<ReturnType<typeof openStream>>[] = [];
  try {
    for (let i = 0; i < 3; i++) {
      const st = await openStream(s.tokens.supplierA, ONE_COPY);
      expect(st.res.status).toBe(200);
      open.push(st);
    }
    const fourth = await fetch(`${ONE_COPY}/api/events`, { headers: { Authorization: `Bearer ${s.tokens.supplierA}` } });
    expect(fourth.status).toBe(429);
    expect(fourth.headers.get('retry-after')).toBeTruthy();
    open[0].close(); // a closed stream frees its place
    await new Promise((r) => setTimeout(r, 300));
    const again = await openStream(s.tokens.supplierA, ONE_COPY);
    expect(again.res.status).toBe(200);
    open.push(again);
  } finally {
    open.forEach((o) => o.close());
  }
});
