// Pure VLESS helpers (no Cloudflare imports) so they can be unit-tested in Node.

export const CMD_TCP = 1;
export const CMD_UDP = 2;
export const CMD_MUX = 3;

export function uuidToBytes(uuid) {
  const hex = String(uuid).replace(/-/g, '').toLowerCase();
  if (!/^[0-9a-f]{32}$/.test(hex)) throw new Error('bad uuid');
  const out = new Uint8Array(16);
  for (let i = 0; i < 16; i++) out[i] = parseInt(hex.slice(i * 2, i * 2 + 2), 16);
  return out;
}

export function concat(a, b) {
  if (!a || a.length === 0) return b;
  if (!b || b.length === 0) return a;
  const out = new Uint8Array(a.length + b.length);
  out.set(a, 0);
  out.set(b, a.length);
  return out;
}

function sameBytes(a, b) {
  if (a.length !== b.length) return false;
  let diff = 0;
  for (let i = 0; i < a.length; i++) diff |= a[i] ^ b[i];
  return diff === 0;
}

// parseHeader reads a VLESS request header.
// Returns {needMore:true} when buf is too short, {error} when it is invalid,
// otherwise {cmd, port, host, rest} where rest is the payload after the header.
export function parseHeader(buf, uuidBytes) {
  if (buf.length < 18) return { needMore: true };
  if (buf[0] !== 0) return { error: 'version' };
  if (!sameBytes(buf.subarray(1, 17), uuidBytes)) return { error: 'user' };
  const addonsLen = buf[17];
  let p = 18 + addonsLen;
  if (buf.length < p + 4) return { needMore: true };
  const cmd = buf[p];
  const port = (buf[p + 1] << 8) | buf[p + 2];
  const atype = buf[p + 3];
  p += 4;
  let host;
  if (atype === 1) {
    if (buf.length < p + 4) return { needMore: true };
    host = Array.from(buf.subarray(p, p + 4)).join('.');
    p += 4;
  } else if (atype === 2) {
    if (buf.length < p + 1) return { needMore: true };
    const n = buf[p];
    if (buf.length < p + 1 + n) return { needMore: true };
    host = new TextDecoder().decode(buf.subarray(p + 1, p + 1 + n));
    p += 1 + n;
  } else if (atype === 3) {
    if (buf.length < p + 16) return { needMore: true };
    const parts = [];
    for (let i = 0; i < 16; i += 2) parts.push(((buf[p + i] << 8) | buf[p + i + 1]).toString(16));
    host = '[' + parts.join(':') + ']';
    p += 16;
  } else {
    return { error: 'address type' };
  }
  if (cmd !== CMD_TCP && cmd !== CMD_UDP && cmd !== CMD_MUX) return { error: 'command' };
  if (!host || port === 0) return { error: 'target' };
  return { cmd, port, host, rest: buf.subarray(p) };
}

// The server's response header: version 0, no addons.
export const RESPONSE_HEADER = new Uint8Array([0, 0]);

// UdpFramer splits VLESS UDP payload ([2-byte length][packet]...) into packets.
export class UdpFramer {
  constructor() {
    this.buf = new Uint8Array(0);
  }
  push(data) {
    this.buf = concat(this.buf, data);
    const packets = [];
    while (this.buf.length >= 2) {
      const len = (this.buf[0] << 8) | this.buf[1];
      if (this.buf.length < 2 + len) break;
      packets.push(this.buf.slice(2, 2 + len));
      this.buf = this.buf.slice(2 + len);
    }
    return packets;
  }
}

export function frameUdp(packet) {
  const out = new Uint8Array(2 + packet.length);
  out[0] = (packet.length >> 8) & 0xff;
  out[1] = packet.length & 0xff;
  out.set(packet, 2);
  return out;
}

// relayPortFor says which relay port handles a target port the Worker cannot
// reach directly (sites hosted on Cloudflare). Only TLS (443) and HTTP (80).
export function relayPortFor(targetPort, env) {
  if (targetPort === 443 && env.RELAY_PORT_TLS) return Number(env.RELAY_PORT_TLS);
  if (targetPort === 80 && env.RELAY_PORT_HTTP) return Number(env.RELAY_PORT_HTTP);
  return 0;
}
