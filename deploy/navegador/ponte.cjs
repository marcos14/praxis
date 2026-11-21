// VNC bridge of the live screen. The controller runs it with `docker exec -i` in the container
// and speaks RFB over its stdin and stdout; it relays them to the VNC server of the virtual
// screen, which listens only on 127.0.0.1 inside the container (navegar.mjs starts it). No
// port of the container is published and no network is shared with the controller.
'use strict';
const net = require('node:net');

const socket = net.connect(Number(process.env.NAVEGAR_VNC_PORTA || 5900), '127.0.0.1');
socket.on('connect', () => {
  process.stdin.pipe(socket);
  socket.pipe(process.stdout);
});
socket.on('error', () => process.exit(1)); // screen not started yet: the controller retries
socket.on('close', () => process.exit(0));
process.stdin.on('end', () => socket.end());
