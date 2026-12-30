// Checks from inside a VM that it is isolated. Prints one line per check: ok, FAIL or ??, when the answer proves
// nothing. Exits with 1 on a failure, otherwise with 2 when something is unknown.
// It is reliable only before untrusted code ran: later that code could change the answers.
const dgram = require('node:dgram');
const dns = require('node:dns').promises;
const fs = require('node:fs');
const net = require('node:net');
const os = require('node:os');

// Node.js ends without a word and with 0 when nothing is left to wait for. Then no check was done
process.exitCode = 2;

// The result of a check: true, false or unknown. A timeout proves nothing, and neither does an error with another reason
const unknown = undefined;

// "judge" gets only a text that was really read
const readable = (file, judge) => {
  try {
    return judge(fs.readFileSync(file, 'utf8'));
  } catch {
    return unknown;
  }
};

// A dangling link also occupies the path. A permission error proves nothing.
const absent = (path) => {
  try {
    fs.lstatSync(path);
    return false;
  } catch (error) {
    return error.code === 'ENOENT' || error.code === 'ENOTDIR' ? true : unknown;
  }
};

// The only errors of a VM without a network, measured with Apple container. Any other one can come from a network
const isolated = (error, code) => (error.code === code ? true : unknown);

const unreachable = (host, port) =>
  new Promise((resolve) => {
    const socket = net.connect({ host, port });
    const done = (value) => {
      socket.destroy();
      resolve(value);
    };
    socket.setTimeout(2000, () => done(unknown));
    socket.on('connect', () => done(false));
    socket.on('error', (error) =>
      // Somebody refused the connection, so there is a way to them
      done(error.code === 'ECONNREFUSED' || error.code === 'ECONNRESET' ? false : isolated(error, 'ENETUNREACH')),
    );
  });

// Only an error that names a missing permission proves that the access is closed
const refused = (action) => {
  try {
    action();
    return false;
  } catch (error) {
    return ['EACCES', 'EPERM', 'EROFS'].includes(error.code) ? true : unknown;
  }
};

// The root disk has no limit, so nothing on it may be writable. Other mounts have their own limit
const closed = (path, disk) => {
  let entry;
  try {
    entry = fs.lstatSync(path);
    disk ??= entry.dev;
  } catch {
    return unknown;
  }
  if (entry.dev !== disk || entry.isSymbolicLink()) return true;
  // The owner can give itself the permission to write
  if (entry.uid === process.getuid()) return false;
  const own = refused(() => fs.accessSync(path, fs.constants.W_OK));
  if (own !== true || !entry.isDirectory()) return own;
  let names;
  try {
    names = fs.readdirSync(path);
  } catch {
    // Nothing below is within reach without the permission to enter
    return refused(() => fs.accessSync(path, fs.constants.X_OK));
  }
  for (const name of names) {
    const result = closed(path === '/' ? `/${name}` : `${path}/${name}`, disk);
    if (result !== true) return result;
  }
  return true;
};

// The topmost mount counts, and it is the last one in the list. A place without a mount of its own has the options of the root disk.
const mountedWith = (text, place, options) => {
  const mount = text.split('\n').map((line) => line.split(' ')).findLast((fields) => fields[4] === place);
  return mount !== undefined && options.every((option) => mount[5].split(',').includes(option));
};

const all = (results) => (results.includes(false) ? false : results.includes(unknown) ? unknown : true);

// Asks a name server for the servers of the root zone. Any answer is one, also an error
const silent = (server) =>
  new Promise((resolve) => {
    const socket = dgram.createSocket(net.isIPv6(server) ? 'udp6' : 'udp4');
    const done = (value) => {
      clearTimeout(timer);
      socket.removeAllListeners().on('error', () => {});
      resolve(value);
      socket.close();
    };
    const timer = setTimeout(() => done(unknown), 2000);
    const failed = (error) => {
      if (error.code !== 'ECONNREFUSED') return done(isolated(error, 'ENETUNREACH'));
      // In the VM itself this only means that no name server runs there
      done(/^(127\.|::1$)/.test(server));
    };
    socket.on('error', failed);
    socket.on('message', () => done(false));
    socket.connect(53, server, (error) => {
      if (error) return failed(error);
      socket.send(Buffer.from([0, 1, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 2, 0, 1]));
    });
  });

// EAI_AGAIN can also be the answer of a name server with a problem, so the servers have to be out of reach too
const unreachableServers = async () => {
  const servers = readable('/etc/resolv.conf', (text) => [...text.matchAll(/^\s*nameserver\s+(\S+)/gm)].map(([, server]) => server));
  if (servers === unknown) return unknown;
  // The system asks this one when there is no other
  return all(await Promise.all((servers.length > 0 ? servers : ['127.0.0.1']).map(silent)));
};

// The first lookup of a new Apple VM with a network takes 5 seconds, and the system gives up after 10
const unresolvable = (name) =>
  Promise.race([
    dns.lookup(name).then(
      () => false,
      (error) => (error.code === 'EAI_AGAIN' ? unreachableServers() : unknown),
    ),
    new Promise((resolve) => setTimeout(() => resolve(unknown), 15000)),
  ]);

(async () => {
  const external = Object.entries(os.networkInterfaces()).filter(([, list]) => list.some((entry) => !entry.internal));
  const secrets = Object.keys(process.env).filter((key) => /TOKEN|SECRET|PASSW|CREDENTIAL|API_?KEY|SSH_AUTH_SOCK|GPG_AGENT/i.test(key));
  // Only the names of the variables count, and not even these are printed
  const proxies = Object.keys(process.env).filter((key) => /_proxy$/i.test(key));
  const checks = [
    ['no network interface', external.length === 0],
    ['no route to the internet', await unreachable('1.1.1.1', 443)],
    [
      'no route to private networks',
      all(await Promise.all([unreachable('192.168.64.1', 80), unreachable('100.100.100.100', 53)])),
    ],
    ['no name resolution', await unresolvable('example.com')],
    ['not root', process.getuid() !== 0],
    ['no Linux capabilities', readable('/proc/self/status', (text) => /^CapEff:\s*0+$/m.test(text) && /^CapBnd:\s*0+$/m.test(text))],
    // The kernel ignores an unknown argument without a message, so only the value proves the limit
    ['no user namespaces', readable('/proc/sys/user/max_user_namespaces', (text) => text.trim() === '0')],
    [
      'no setuid programs and devices in writable places',
      readable('/proc/self/mountinfo', (text) => ['/work', '/tmp', '/home/node', '/dev/shm'].every((place) => mountedWith(text, place, ['nosuid', 'nodev']))),
    ],
    ['no host directories', readable('/proc/self/mountinfo', (text) => (/ \/ /.test(text) ? !/ \/(Users|Volumes|private|host_mnt)[/ ]/.test(text) : unknown))],
    ['no Docker socket', absent('/var/run/docker.sock')],
    ['no writable root disk', closed('/')],
    // Apple container saves the output of the main process on the Mac without a limit
    ['no access to the log on the Mac', all([1, 2].map((stream) => refused(() => fs.closeSync(fs.openSync(`/proc/1/fd/${stream}`, 'a')))))],
    ['no credentials in the environment', secrets.length === 0],
    ['no proxy in the environment', proxies.length === 0],
  ];
  for (const [name, ok] of checks) console.log(`${ok === unknown ? '??  ' : ok ? 'ok  ' : 'FAIL'} ${name}`);
  const result = all(checks.map(([, ok]) => ok));
  process.exit(result === unknown ? 2 : result ? 0 : 1);
})();
