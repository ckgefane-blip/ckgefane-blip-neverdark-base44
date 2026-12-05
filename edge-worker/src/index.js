// NEVERDARK R5: VLESS over WebSocket on Cloudflare Workers.
// Secrets (wrangler secret put): UUID, WS_PATH, RELAY_HOST.
// Vars (wrangler.toml): RELAY_PORT_TLS, RELAY_PORT_HTTP.
import { connect } from 'cloudflare:sockets';
import {
  CMD_TCP, CMD_UDP, RESPONSE_HEADER, UdpFramer, concat, frameUdp,
  parseHeader, relayPortFor, uuidToBytes,
} from './vless.js';

const DOH_URL = 'https://cloudflare-dns.com/dns-query';

export default {
  async fetch(request, env) {
    const url = new URL(request.url);
    if (request.headers.get('Upgrade') !== 'websocket' || !env.WS_PATH || url.pathname !== env.WS_PATH) {
      return new Response('Not found', { status: 404 });
    }
    const pair = new WebSocketPair();
    const [client, server] = Object.values(pair);
    server.accept();
    session(server, env).catch(() => closeQuietly(server));
    return new Response(null, { status: 101, webSocket: client });
  },
};

function closeQuietly(x) {
  try { x.close(); } catch (_) { /* already closed */ }
}

// Message data may arrive as a string, an ArrayBuffer, a typed array or a Blob.
async function toBytes(data) {
  if (typeof data === 'string') return new TextEncoder().encode(data);
  if (data instanceof ArrayBuffer) return new Uint8Array(data);
  if (ArrayBuffer.isView(data)) return new Uint8Array(data.buffer, data.byteOffset, data.byteLength);
  if (data && typeof data.arrayBuffer === 'function') return new Uint8Array(await data.arrayBuffer());
  return new Uint8Array(0);
}

// Messages from the WebSocket as an async queue (order kept).
function inbox(ws) {
  const queue = [];
  let wake = null;
  let closed = false;
  const poke = () => { if (wake) { const w = wake; wake = null; w(); } };
  ws.addEventListener('message', (e) => { queue.push(toBytes(e.data)); poke(); });
  ws.addEventListener('close', () => { closed = true; poke(); });
  ws.addEventListener('error', () => { closed = true; poke(); });
  return {
    async next() {
      while (queue.length === 0 && !closed) await new Promise((r) => { wake = r; });
      return queue.length ? await queue.shift() : null;
    },
  };
}

async function session(ws, env) {
  const user = uuidToBytes(env.UUID);
  const msgs = inbox(ws);
  let buf = new Uint8Array(0);
  let hdr;
  for (;;) {
    const m = await msgs.next();
    if (m === null) return;
    buf = concat(buf, m);
    hdr = parseHeader(buf, user);
    if (!hdr.needMore) break;
    if (buf.length > 1024) return closeQuietly(ws);
  }
  if (hdr.error) return closeQuietly(ws);

  if (hdr.cmd === CMD_TCP) return tcp(ws, msgs, hdr, env);
  if (hdr.cmd === CMD_UDP && hdr.port === 53) return dns(ws, msgs, hdr.rest);
  // Other UDP (and XUDP mux) cannot leave a Worker: apps fall back to TCP.
  return closeQuietly(ws);
}

// open connects and sends the first bytes; resolves to {sock, reader, firstChunk}.
async function open(host, port, first) {
  const sock = connect({ hostname: host.replace(/^\[|\]$/g, ''), port });
  await sock.opened;
  const writer = sock.writable.getWriter();
  if (first.length) await writer.write(first);
  return { sock, writer, reader: sock.readable.getReader() };
}

async function tcp(ws, msgs, hdr, env) {
  let link;
  let firstReply = null;
  try {
    link = await open(hdr.host, hdr.port, hdr.rest);
    if (hdr.rest.length) {
      const r = await link.reader.read();
      if (r.done) throw new Error('closed before reply');
      firstReply = r.value;
    }
  } catch (_) {
    // Workers cannot reach Cloudflare-hosted addresses: go through the relay.
    if (link) closeQuietly(link.sock);
    const relayPort = relayPortFor(hdr.port, env);
    if (!env.RELAY_HOST || !relayPort) return closeQuietly(ws);
    try {
      link = await open(env.RELAY_HOST, relayPort, hdr.rest);
    } catch (_) {
      return closeQuietly(ws);
    }
  }

  let headerSent = false;
  const sendDown = (chunk) => {
    if (!headerSent) {
      headerSent = true;
      ws.send(concat(RESPONSE_HEADER, chunk));
    } else {
      ws.send(chunk);
    }
  };
  if (firstReply) sendDown(firstReply);

  const up = (async () => {
    for (;;) {
      const m = await msgs.next();
      if (m === null) break;
      await link.writer.write(m);
    }
  })();
  const down = (async () => {
    for (;;) {
      const r = await link.reader.read();
      if (r.done) break;
      sendDown(r.value);
    }
  })();
  try {
    await Promise.race([up, down]);
  } catch (_) { /* either side failed */ }
  closeQuietly(link.sock);
  closeQuietly(ws);
}

async function dns(ws, msgs, rest) {
  const framer = new UdpFramer();
  let headerSent = false;
  const answer = async (packet) => {
    const res = await fetch(DOH_URL, {
      method: 'POST',
      headers: { 'content-type': 'application/dns-message', accept: 'application/dns-message' },
      body: packet,
    });
    if (!res.ok) return;
    const reply = frameUdp(new Uint8Array(await res.arrayBuffer()));
    ws.send(headerSent ? reply : concat(RESPONSE_HEADER, reply));
    headerSent = true;
  };
  for (const p of framer.push(rest)) await answer(p);
  for (;;) {
    const m = await msgs.next();
    if (m === null) break;
    for (const p of framer.push(m)) await answer(p);
  }
  closeQuietly(ws);
}
