// Main process of the editor VM. Forwards connections from one endpoint to another. An endpoint is a socket path or host:port.
// The first target is the editor. The VM ends with this process, so it ends when the editor is gone.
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
  // allowHalfOpen: a client can close its sending side after the request, and the answer must still arrive
  net
    .createServer({ allowHalfOpen: true }, (client) => {
      const upstream = net.connect(endpoint(target));
      const close = () => {
        client.destroy();
        upstream.destroy();
      };
      client.on('error', close);
      // After the end of the answer only the client matters: it still needs the rest, and nobody reads what it sends
      upstream.on('error', () => upstream.readableEnded || close());
      upstream.on('close', () => client.resume());
      // Nobody can see whether the client only stopped sending or is gone. Without a limit, a silent application would keep
      // the connection open, also on the Mac. An application that waits for a slow client is not silent
      const idle = () => {
        if (client.writableLength > 0) return upstream.setTimeout(60_000, idle);
        client.destroy();
        // The application still gets everything that the client sent
        upstream.destroySoon();
      };
      client.on('end', () => upstream.setTimeout(60_000, idle));
      client.pipe(upstream).pipe(client);
    })
    .listen(endpoint(listen));
}

const endpoints = process.argv.slice(2);
for (let i = 0; i < endpoints.length; i += 2) forward(endpoints[i], endpoints[i + 1]);

// Only refused connections prove the end: nobody listens on the socket any more. One is not enough, because the socket exists
// a moment before the editor listens. A missing file proves nothing: code in the VM can delete it while the editor still works.
let refused = 0;
setInterval(() => {
  const editor = net.connect(endpoint(endpoints[1]));
  editor.on('connect', () => {
    refused = 0;
    editor.destroy();
  });
  editor.on('error', (error) => {
    refused = error.code === 'ECONNREFUSED' ? refused + 1 : 0;
    if (refused === 2) {
      // clonejail looks for exactly this line
      console.error('clonejail: the editor ended');
      process.exit(1);
    }
  });
}, 1000);
