import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  CMD_TCP, CMD_UDP, UdpFramer, frameUdp, parseHeader, relayPortFor, uuidToBytes,
} from '../src/vless.js';

const UUID = '11111111-2222-3333-4444-555555555555';
const user = uuidToBytes(UUID);

function header({ cmd = CMD_TCP, port = 443, atype = 2, addr = 'example.com', addons = [] } = {}) {
  const parts = [0, ...user, addons.length, ...addons, cmd, port >> 8, port & 255, atype];
  if (atype === 2) {
    const b = new TextEncoder().encode(addr);
    parts.push(b.length, ...b);
  } else {
    parts.push(...addr);
  }
  return new Uint8Array(parts);
}

test('parses a domain TCP header and keeps the payload', () => {
  const h = header();
  const buf = new Uint8Array([...h, 9, 8, 7]);
  const r = parseHeader(buf, user);
  assert.equal(r.cmd, CMD_TCP);
  assert.equal(r.port, 443);
  assert.equal(r.host, 'example.com');
  assert.deepEqual([...r.rest], [9, 8, 7]);
});

test('parses IPv4 and IPv6 targets', () => {
  assert.equal(parseHeader(header({ atype: 1, addr: [104, 16, 1, 2] }), user).host, '104.16.1.2');
  const v6 = [0x26, 0x06, 0x47, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0x11, 0x11];
  assert.equal(parseHeader(header({ atype: 3, addr: v6 }), user).host, '[2606:4700:0:0:0:0:0:1111]');
});

test('skips addons', () => {
  const r = parseHeader(header({ addons: [1, 2, 3] }), user);
  assert.equal(r.host, 'example.com');
});

test('asks for more bytes on a split header', () => {
  const h = header();
  for (let cut = 0; cut < h.length; cut++) {
    assert.equal(parseHeader(h.subarray(0, cut), user).needMore, true, `cut at ${cut}`);
  }
});

test('rejects a wrong user', () => {
  const other = uuidToBytes('99999999-2222-3333-4444-555555555555');
  assert.equal(parseHeader(header(), other).error, 'user');
});

test('rejects bad version and address type', () => {
  const h = header();
  h[0] = 1;
  assert.equal(parseHeader(h, user).error, 'version');
  assert.equal(parseHeader(header({ atype: 9, addr: [] }), user).error, 'address type');
});

test('UDP framing round-trips across split chunks', () => {
  const a = frameUdp(new Uint8Array([1, 2, 3]));
  const b = frameUdp(new Uint8Array([4, 5]));
  const all = new Uint8Array([...a, ...b]);
  const f = new UdpFramer();
  assert.deepEqual(f.push(all.subarray(0, 4)).length, 0);
  const got = f.push(all.subarray(4));
  assert.deepEqual(got.map((p) => [...p]), [[1, 2, 3], [4, 5]]);
});

test('UDP header parses for DNS', () => {
  const r = parseHeader(header({ cmd: CMD_UDP, port: 53, atype: 1, addr: [1, 1, 1, 1] }), user);
  assert.equal(r.cmd, CMD_UDP);
  assert.equal(r.port, 53);
});

test('relay only for 443 and 80', () => {
  const env = { RELAY_PORT_TLS: '2096', RELAY_PORT_HTTP: '2095' };
  assert.equal(relayPortFor(443, env), 2096);
  assert.equal(relayPortFor(80, env), 2095);
  assert.equal(relayPortFor(8443, env), 0);
  assert.equal(relayPortFor(443, {}), 0);
});
