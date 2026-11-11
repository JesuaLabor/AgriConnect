// A tiny round-robin reverse proxy for the two-API-copies e2e mode (run-stack.mjs, E2E_COPIES=2): every request goes to the next copy.
// It runs in its own process because run-stack blocks its own event loop while the tests run.
//   node round-robin-proxy.mjs <listen port> <target port> [<target port> ...]
import http from 'node:http';

const [listen, ...targets] = process.argv.slice(2).map(Number);
let turn = 0;
const server = http.createServer((req, res) => {
  const port = targets[turn++ % targets.length];
  const up = http.request({ host: '127.0.0.1', port, path: req.url, method: req.method, headers: req.headers, agent: false }, (pr) => {
    res.writeHead(pr.statusCode ?? 502, pr.headers);
    pr.pipe(res);
  });
  up.on('error', () => { if (!res.headersSent) res.writeHead(502); res.end(); });
  res.on('close', () => up.destroy());
  req.pipe(up);
});
// Node closes an idle client connection after 5 s; a client that reuses it at that moment sees "other side closed". Stay open longer than any client.
server.keepAliveTimeout = 120_000;
server.headersTimeout = 125_000;
server.listen(listen, () => console.log(`proxy on ${listen} -> ${targets.join(', ')}`));
