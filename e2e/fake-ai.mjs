// A fake AI provider that speaks the OpenAI chat format, for the end-to-end tests. It streams in slow chunks, calls a tool
// when the question asks for it, and then repeats the tool's answer, so a test can see exactly what data reached the model.
//   GET  /__last   what the last request contained (system prompt, tool names, user text)
import { createServer } from 'node:http';
import { fileURLToPath } from 'node:url';

const FAKE_KEY = 'e2e-ai-key-1234567890'; // keep in step with FAKE_KEY in helpers/api.ts
let last = null;

const sse = (res, obj) => res.write(`data: ${JSON.stringify(obj)}\n\n`);
const chunk = (delta, finish = null) => ({ id: 'c1', object: 'chat.completion.chunk', created: 1, model: 'fake-model', choices: [{ index: 0, delta, finish_reason: finish }] });
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

export function startFakeAi(port) {
  const server = createServer(async (req, res) => {
    if (req.url === '/__last') {
      res.writeHead(200, { 'Content-Type': 'application/json' });
      return res.end(JSON.stringify(last));
    }
    if (req.headers.authorization !== `Bearer ${FAKE_KEY}`) {
      res.writeHead(401, { 'Content-Type': 'application/json' });
      return res.end('{"error":{"message":"bad key"}}');
    }
    if (req.method === 'GET' && req.url === '/v1/models') {
      res.writeHead(200, { 'Content-Type': 'application/json' });
      return res.end(JSON.stringify({ data: [{ id: 'fake-model' }] }));
    }
    if (req.method === 'POST' && req.url === '/v1/chat/completions') {
      let raw = '';
      for await (const c of req) raw += c;
      const body = JSON.parse(raw);
      const msgs = body.messages;
      const tools = (body.tools ?? []).map((t) => t.function.name);
      const lastMsg = msgs[msgs.length - 1];
      const userText = [...msgs].reverse().find((m) => m.role === 'user')?.content ?? '';
      last = { system: msgs[0]?.role === 'system' ? msgs[0].content : '', tools, userText, messages: msgs.length };
      res.writeHead(200, { 'Content-Type': 'text/event-stream', 'Cache-Control': 'no-cache' });
      const usage = () => sse(res, { id: 'c1', object: 'chat.completion.chunk', created: 1, model: 'fake-model', choices: [], usage: { prompt_tokens: 120, completion_tokens: 30, total_tokens: 150 } });

      let call = null;
      if (lastMsg.role === 'tool') {
        // echo what the tool returned
        sse(res, chunk({ content: `RESULT:${lastMsg.content}` }));
        sse(res, chunk({}, 'stop'));
        usage();
        return res.end('data: [DONE]\n\n');
      }
      const t = String(userText).toLowerCase();
      if (t.includes('hostile html')) { // an answer that tries to run script, load a picture and follow a javascript: link
        sse(res, chunk({ content: '<script>window.__pwned=1</script><img src=x onerror="window.__pwned=2"> [click me](javascript:window.__pwned=3) **bold words** ![tracker](https://evil.example/p.png)' }));
        sse(res, chunk({}, 'stop'));
        usage();
        return res.end('data: [DONE]\n\n');
      }
      const goto = /take me to ([a-z_]+)/.exec(t);
      if (tools.includes('ping') && t.includes('ping')) call = ['ping', '{}'];
      else if (goto) call = ['open_page', JSON.stringify({ page: goto[1] })];
      else if (t.includes('municipalities')) call = ['platform_tenants', '{}'];
      else if (t.includes('guide me')) call = ['start_guide', JSON.stringify({ guide: t.includes('apply') ? 'apply_program' : 'invite_person' })];
      else if (t.includes('invite two')) call = ['prepare_invite', JSON.stringify({ email: 'one@example.test', firstName: 'One', lastName: 'Test', role: 'farmer' }), 'prepare_invite', JSON.stringify({ email: 'two@example.test', firstName: 'Two', lastName: 'Test', role: 'farmer' })];
      else if (t.includes('invite anna')) call = ['prepare_invite', JSON.stringify({ email: 'anna.cruz@example.test', firstName: 'Anna', lastName: 'Cruz', role: 'farmer', barangay: 'Poblacion' })];
      else if (/propose price for (.+?) at ([0-9.]+)/.test(t)) {
        const m = /propose price for (.+?) at ([0-9.]+)/i.exec(String(userText));
        call = ['propose_price', JSON.stringify({ crop: m[1], price: Number(m[2]), market: 'E2E Public Market' })];
      } else if (t.includes('save a program draft')) call = ['propose_program_draft', JSON.stringify({ title: 'Draft Seed Support', description: 'Free certified seeds for small farmers.', type: 'application', eligibility: ['Registered farmer'], requiredDocuments: ['Barangay certificate'] })];
      else if (t.includes('draft a program')) call = ['prepare_program', JSON.stringify({ title: 'Rice Seed Support', description: 'Free certified seeds for small farmers.', type: 'application', eligibility: ['Registered farmer', 'Less than 3 hectares'], requiredDocuments: ['Barangay certificate'] })];
      else if (t.includes('waiting')) call = ['pending_approvals', '{}'];
      else if (t.includes('billing')) call = ['billing_summary', '{}'];
      else if (t.includes('programs')) call = ['open_programs', '{}'];
      else if (t.includes('team')) call = ['team_overview', '{}'];
      if (call && tools.includes(call[0])) {
        sse(res, chunk({ tool_calls: [{ index: 0, id: 'call_1', type: 'function', function: { name: call[0], arguments: '' } }] }));
        sse(res, chunk({ tool_calls: [{ index: 0, function: { arguments: call[1] } }] }));
        if (call[2]) { // a second tool call in the same step
          sse(res, chunk({ tool_calls: [{ index: 1, id: 'call_2', type: 'function', function: { name: call[2], arguments: '' } }] }));
          sse(res, chunk({ tool_calls: [{ index: 1, function: { arguments: call[3] } }] }));
        }
        sse(res, chunk({}, 'tool_calls'));
        usage();
        return res.end('data: [DONE]\n\n');
      }
      if (call) {
        sse(res, chunk({ content: 'I cannot look that up.' }));
      } else {
        for (const part of ['Hello ', 'from the ', 'fake model.']) {
          sse(res, chunk({ content: part }));
          await sleep(300);
        }
      }
      sse(res, chunk({}, 'stop'));
      usage();
      return res.end('data: [DONE]\n\n');
    }
    res.writeHead(404);
    res.end();
  });
  return new Promise((resolve) => server.listen(port, '127.0.0.1', () => resolve(server)));
}

// Run as a separate process (node fake-ai.mjs <port>): the test runner blocks run-stack's own event loop while it works.
if (process.argv[1] === fileURLToPath(import.meta.url)) await startFakeAi(Number(process.argv[2] ?? 8099));
