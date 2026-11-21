// Positive control of the screen test: connects straight to the VNC port of a VM (bypassing
// the controller), clicks the centre of the screen and types the given text. Proves that the
// window of the demonstration gate counts real input, so zero input from the panel means
// the panel cannot send any. Usage: node test/rawvnc.cjs <host:port> [text]
const net = require('node:net');
const [host, port] = process.argv[2].split(':');
const text = process.argv[3] || 'vnc';
const sock = net.connect(Number(port), host);
let buf = Buffer.alloc(0), stage = 'version';
const send = b => sock.write(Buffer.from(b));
const u16 = n => [n >> 8 & 255, n & 255];
const key = (sym, down) => send([4, down ? 1 : 0, 0, 0, 0, 0, sym >> 8 & 255, sym & 255]);
const pointer = (mask, x, y) => send([5, mask, ...u16(x), ...u16(y)]);
const sleep = ms => new Promise(r => setTimeout(r, ms));
sock.on('data', async d => {
  buf = Buffer.concat([buf, d]);
  if (stage === 'version' && buf.length >= 12) { buf = buf.subarray(12); send(Buffer.from('RFB 003.008\n')); stage = 'types'; }
  if (stage === 'types' && buf.length >= 1 && buf.length >= 1 + buf[0]) { buf = buf.subarray(1 + buf[0]); send([1]); stage = 'result'; }
  if (stage === 'result' && buf.length >= 4) {
    if (buf.readUInt32BE(0) !== 0) { console.error('VNC recusou a conexão'); process.exit(2); }
    buf = buf.subarray(4); send([1]); stage = 'init';
  }
  if (stage === 'init' && buf.length >= 24 && buf.length >= 24 + buf.readUInt32BE(20)) {
    stage = 'ready';
    const width = buf.readUInt16BE(0), height = buf.readUInt16BE(2), x = width >> 1, y = height >> 1;
    const sentAt = Date.now();
    pointer(0, x, y); await sleep(100); pointer(1, x, y); await sleep(100); pointer(0, x, y); await sleep(300);
    for (const ch of text) { key(ch.charCodeAt(0), true); await sleep(60); key(ch.charCodeAt(0), false); await sleep(60); }
    console.log(JSON.stringify({sent_at: sentAt, width, height, clicks: 1, keys: text.length, text}));
    await sleep(500); sock.end(); setTimeout(() => process.exit(0), 200);
  }
});
sock.on('error', e => { console.error(e.message); process.exit(2); });
