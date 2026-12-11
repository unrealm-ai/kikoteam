// Test-only preload: drop only the exit frame from the owned test supervisor,
// while the command, control connection, and original process group are real.
import net from 'node:net';
import { syncBuiltinESMExports } from 'node:module';

const createConnection = net.createConnection;
net.createConnection = (path, ...args) => {
  const socket = createConnection(path, ...args);
  if (path === process.argv[2]) {
    const write = socket.write.bind(socket);
    socket.write = (value, ...options) => {
      if (typeof value !== 'string' || !value.startsWith('{"type":"exit",'))
        return write(value, ...options);
      const callback = options.findLast((item) => typeof item === 'function');
      if (callback) queueMicrotask(callback);
      return true;
    };
  }
  return socket;
};
syncBuiltinESMExports();
