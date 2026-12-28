// Main process of the editor VM. Forwards connections from one endpoint to another. An endpoint is a socket path or host:port.
// Usage: node bridge.js <listen> <target> [<listen> <target>...]
const fs = require('node:fs');
const net = require('node:net');

function endpoint(value) {
  if (value.startsWith('/')) return { path: value };
  const colon = value.lastIndexOf(':');
  return { host: value.slice(0, colon), port: Number(value.slice(colon + 1)) };
}

function forward(listen, target) {
  // A socket file that an earlier process left behind would fail with EADDRINUSE
  if (listen.startsWith('/')) fs.rmSync(listen, { force: true });
  net
    .createServer((client) => {
      const upstream = net.connect(endpoint(target));
      const close = () => {
        client.destroy();
        upstream.destroy();
      };
      client.on('error', close);
      upstream.on('error', close);
      client.pipe(upstream).pipe(client);
    })
    .listen(endpoint(listen));
}

const endpoints = process.argv.slice(2);
for (let i = 0; i < endpoints.length; i += 2) forward(endpoints[i], endpoints[i + 1]);
