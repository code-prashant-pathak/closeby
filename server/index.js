const fs = require('fs');
const http = require('http');
const path = require('path');
const WebSocket = require('ws');

const MAX_PAYLOAD_BYTES = 32768;
const ROOM_ID_RE = /^[a-zA-Z0-9_-]{1,128}$/;
const SEAT_ID_RE = /^[a-zA-Z0-9_-]{8,64}$/;
const RATE_WINDOW_MS = 2000;
const RATE_MAX_MSGS = 90;
const PWA_DIR = path.resolve(__dirname, '..', 'docs', 'app');
const PWA_FILES = {
  '/':                  { file: 'index.html',    type: 'text/html; charset=utf-8',                 isHtml: true },
  '/index.html':        { file: 'index.html',    type: 'text/html; charset=utf-8',                 isHtml: true },
  '/app/':              { file: 'index.html',    type: 'text/html; charset=utf-8',                 isHtml: true },
  '/app/index.html':    { file: 'index.html',    type: 'text/html; charset=utf-8',                 isHtml: true },
  '/manifest.json':     { file: 'manifest.json', type: 'application/manifest+json; charset=utf-8', isHtml: false },
  '/app/manifest.json': { file: 'manifest.json', type: 'application/manifest+json; charset=utf-8', isHtml: false },
  '/sw.js':             { file: 'sw.js',         type: 'application/javascript; charset=utf-8',    isHtml: false },
  '/app/sw.js':                { file: 'sw.js',                type: 'application/javascript; charset=utf-8',    isHtml: false },
  '/apple-touch-icon.png':     { file: 'apple-touch-icon.png', type: 'image/png',                                isHtml: false },
  '/app/apple-touch-icon.png': { file: 'apple-touch-icon.png', type: 'image/png',                                isHtml: false },
};
const MOVI_DIST_DIR = path.resolve(__dirname, 'node_modules', 'movi-player', 'dist');
const VENDOR_FILES = {
  '/vendor/movi-player/element.slim.global.js':     { files: ['element.slim.global.js', 'element.slim.global.min.js'], type: 'application/javascript; charset=utf-8' },
  '/app/vendor/movi-player/element.slim.global.js': { files: ['element.slim.global.js', 'element.slim.global.min.js'], type: 'application/javascript; charset=utf-8' },
  '/vendor/movi-player/movi.wasm':                  { files: ['movi.wasm'],                                              type: 'application/wasm' },
  '/app/vendor/movi-player/movi.wasm':              { files: ['movi.wasm'],                                              type: 'application/wasm' },
};
function resolveVendorAsset(candidates) {
  for (const name of candidates) {
    const fullPath = path.join(MOVI_DIST_DIR, name);
    if (!fullPath.startsWith(MOVI_DIST_DIR + path.sep)) continue;
    try {
      const st = fs.statSync(fullPath);
      if (st.isFile()) return { name, fullPath, size: st.size };
    } catch (_) {}
  }
  return null;
}
const PWA_CSP = "default-src 'self'; script-src 'self' 'unsafe-inline' 'wasm-unsafe-eval'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; media-src 'self' data: blob: mediastream:; connect-src 'self' data: blob: wss: ws://localhost:* ws://127.0.0.1:*; worker-src 'self' blob:; manifest-src 'self'; frame-ancestors 'none'; base-uri 'self'; object-src 'none';";

function setSecurityHeaders(res, isHtml) {
  res.setHeader('Referrer-Policy', 'no-referrer');
  res.setHeader('X-Content-Type-Options', 'nosniff');
  res.setHeader('X-Frame-Options', 'DENY');
  res.setHeader('Strict-Transport-Security', 'max-age=31536000; includeSubDomains');
  res.setHeader('Permissions-Policy', 'camera=(self), microphone=(self), display-capture=(self), picture-in-picture=(self), screen-wake-lock=(self), fullscreen=(self)');
  res.setHeader('Cache-Control', 'no-store');
  if (isHtml) {
    res.setHeader('Content-Security-Policy', PWA_CSP);
  }
}

const server = http.createServer((req, res) => {
  const cleanPath = String(req.url || '/').split('?')[0].split('#')[0];
  if (cleanPath === '/ws') {
    setSecurityHeaders(res, false);
    res.writeHead(426, { 'Content-Type': 'text/plain; charset=utf-8' });
    res.end('Upgrade Required');
    return;
  }
  if (req.method !== 'GET' && req.method !== 'HEAD') {
    setSecurityHeaders(res, false);
    res.writeHead(405, { 'Content-Type': 'text/plain; charset=utf-8' });
    res.end('Method Not Allowed');
    return;
  }
  if (cleanPath === '/healthz') {
    setSecurityHeaders(res, false);
    res.writeHead(200, { 'Content-Type': 'application/json; charset=utf-8' });
    res.end(req.method === 'HEAD' ? undefined : JSON.stringify({ ok: true, version: '1.0.8' }));
    return;
  }
  if (cleanPath === '/app') {
    setSecurityHeaders(res, false);
    res.writeHead(302, { Location: '/app/' });
    res.end();
    return;
  }
  const vendorRoute = VENDOR_FILES[cleanPath];
  if (vendorRoute) {
    const asset = resolveVendorAsset(vendorRoute.files);
    if (!asset) {
      setSecurityHeaders(res, false);
      res.writeHead(404, { 'Content-Type': 'text/plain; charset=utf-8' });
      res.end('Vendor asset not found');
      return;
    }
    setSecurityHeaders(res, false);
    res.setHeader('Cache-Control', 'public, max-age=604800');
    res.setHeader('Content-Length', String(asset.size));
    res.writeHead(200, { 'Content-Type': vendorRoute.type });
    if (req.method === 'HEAD') {
      res.end();
      return;
    }
    const stream = fs.createReadStream(asset.fullPath);
    stream.on('error', () => {
      if (!res.headersSent) {
        res.writeHead(500, { 'Content-Type': 'text/plain; charset=utf-8' });
        res.end('Read error');
      } else {
        res.destroy();
      }
    });
    res.on('close', () => { if (!stream.destroyed) stream.destroy(); });
    stream.pipe(res);
    return;
  }
  const route = PWA_FILES[cleanPath];
  if (!route) {
    setSecurityHeaders(res, false);
    res.writeHead(404, { 'Content-Type': 'text/plain; charset=utf-8' });
    res.end('Not Found');
    return;
  }
  const fullPath = path.join(PWA_DIR, route.file);
  fs.readFile(fullPath, (err, buf) => {
    if (err) {
      setSecurityHeaders(res, false);
      res.writeHead(404, { 'Content-Type': 'text/plain; charset=utf-8' });
      res.end('PWA bundle not found');
      return;
    }
    setSecurityHeaders(res, route.isHtml);
    res.writeHead(200, { 'Content-Type': route.type });
    res.end(req.method === 'HEAD' ? undefined : buf);
  });
});
const wss = new WebSocket.Server({ server, maxPayload: MAX_PAYLOAD_BYTES });

const ROOM_IDLE_TTL_MS = 90000;
const MAX_WAITERS_PER_ROOM = 4;

// roomId -> { hostSeat, approvedSeats: Set<string>, members: Set<ws>, waiters: Map<string, ws>, emptyTimer }
const rooms = new Map();

function safeSend(ws, obj) {
  if (ws && ws.readyState === WebSocket.OPEN) {
    try { ws.send(JSON.stringify(obj)); } catch (_) {}
  }
}

function findHostSocket(room) {
  if (!room) return null;
  for (const client of room.members) {
    if (client.seatId === room.hostSeat && client.readyState === WebSocket.OPEN) {
      return client;
    }
  }
  return null;
}

function clearEmptyTimer(room) {
  if (room && room.emptyTimer) {
    clearTimeout(room.emptyTimer);
    room.emptyTimer = null;
  }
}

function scheduleEmptyCleanup(roomId, room) {
  clearEmptyTimer(room);
  room.emptyTimer = setTimeout(() => {
    const cur = rooms.get(roomId);
    if (!cur || cur !== room) return;
    if (cur.members.size === 0) {
      for (const w of cur.waiters.values()) {
        safeSend(w, { type: 'room_not_found' });
        w.roomId = null;
        w.role = '';
      }
      cur.waiters.clear();
      rooms.delete(roomId);
    }
  }, ROOM_IDLE_TTL_MS);
}

function isValidEncEnvelope(env) {
  return Boolean(
    env && typeof env === 'object' &&
    env.type === 'enc' && env.v === 1 &&
    typeof env.n === 'string' && env.n.length > 0 && env.n.length <= 64 &&
    typeof env.c === 'string' && env.c.length > 0 && env.c.length <= 8192
  );
}

function leaveCurrentRoom(ws, explicit) {
  if (!ws || ws._replaced) return;
  const rid = ws.roomId;
  const role = ws.role;
  const seat = ws.seatId;
  ws.roomId = null;
  ws.role = '';

  if (!rid || !rooms.has(rid)) return;
  const room = rooms.get(rid);

  if (role === 'waiter') {
    if (room.waiters.get(seat) === ws) {
      room.waiters.delete(seat);
      const hostWs = findHostSocket(room);
      if (hostWs) safeSend(hostWs, { type: 'knock_cancelled', seat });
    }
    return;
  }

  if (!room.members.delete(ws)) return;

  if (explicit && seat === room.hostSeat) {
    for (const w of room.waiters.values()) {
      safeSend(w, { type: 'room_closed' });
      w.roomId = null;
      w.role = '';
    }
    room.waiters.clear();
  }

  if (room.members.size === 0) {
    if (explicit) {
      clearEmptyTimer(room);
      for (const w of room.waiters.values()) {
        safeSend(w, { type: 'room_closed' });
        w.roomId = null;
        w.role = '';
      }
      room.waiters.clear();
      rooms.delete(rid);
      return;
    }
    for (const w of room.waiters.values()) {
      safeSend(w, { type: 'waiting_for_host', hostOnline: false });
    }
    scheduleEmptyCleanup(rid, room);
    return;
  }

  for (const client of room.members) {
    safeSend(client, { type: 'partner_left' });
  }
  if (seat === room.hostSeat) {
    for (const w of room.waiters.values()) {
      safeSend(w, { type: 'waiting_for_host', hostOnline: false });
    }
  }
}

function admitSocketToRoom(ws, requestedRoom, room, seat) {
  clearEmptyTimer(room);
  for (const client of room.members) {
    if (client !== ws && client.seatId === seat) {
      client._replaced = true;
      room.members.delete(client);
      try { client.terminate(); } catch {}
    }
  }
  const existingWaiter = room.waiters.get(seat);
  if (existingWaiter && existingWaiter !== ws) {
    existingWaiter._replaced = true;
    room.waiters.delete(seat);
    try { existingWaiter.terminate(); } catch {}
  } else {
    room.waiters.delete(seat);
  }

  if (room.members.size >= 2 && !room.members.has(ws)) {
    safeSend(ws, { type: 'room_full' });
    return false;
  }

  ws.roomId = requestedRoom;
  ws.seatId = seat;
  ws.role = 'member';
  room.members.add(ws);

  const partnerOnline = room.members.size > 1;
  const roleLabel = seat === room.hostSeat ? 'host' : 'guest';
  safeSend(ws, { type: 'room_joined', role: roleLabel, partnerOnline });

  if (partnerOnline) {
    for (const client of room.members) {
      safeSend(client, { type: 'partner_joined' });
    }
  }
  if (seat === room.hostSeat && room.waiters.size > 0) {
    for (const w of room.waiters.values()) {
      safeSend(w, { type: 'knock_retry' });
    }
  }
  return true;
}

wss.on('connection', (ws) => {
  let recentTimestamps = [];
  ws.isAlive = true;
  ws.roomId = null;
  ws.seatId = '';
  ws.role = '';
  ws._replaced = false;
  ws.on('pong', () => {
    ws.isAlive = true;
  });

  ws.on('message', (data) => {
    const now = Date.now();
    recentTimestamps = recentTimestamps.filter((ts) => now - ts < RATE_WINDOW_MS);
    if (recentTimestamps.length >= RATE_MAX_MSGS) {
      return;
    }
    recentTimestamps.push(now);

    try {
      const rawText = typeof data === 'string' ? data : data.toString('utf8');
      const msg = JSON.parse(rawText);
      if (!msg || typeof msg !== 'object') return;

      if (msg.type === 'ka') {
        ws.isAlive = true;
        safeSend(ws, { type: 'ka_ack' });
        return;
      }

      if (msg.type === 'leave') {
        leaveCurrentRoom(ws, true);
        return;
      }

      if (msg.type === 'create') {
        const requestedRoom = typeof msg.room === 'string' ? msg.room.trim() : '';
        const seat = (typeof msg.seat === 'string' && SEAT_ID_RE.test(msg.seat.trim())) ? msg.seat.trim() : '';
        if (!ROOM_ID_RE.test(requestedRoom) || !seat) {
          safeSend(ws, { type: 'invalid_room' });
          return;
        }
        if (ws.roomId && ws.roomId !== requestedRoom) {
          leaveCurrentRoom(ws, false);
        }

        let room = rooms.get(requestedRoom);
        if (!room) {
          room = {
            hostSeat: seat,
            approvedSeats: new Set([seat]),
            members: new Set(),
            waiters: new Map(),
            emptyTimer: null,
          };
          rooms.set(requestedRoom, room);
        } else if (room.hostSeat !== seat && !room.approvedSeats.has(seat)) {
          safeSend(ws, { type: 'room_full' });
          return;
        }

        admitSocketToRoom(ws, requestedRoom, room, seat);
        return;
      }

      if (msg.type === 'join') {
        const requestedRoom = typeof msg.room === 'string' ? msg.room.trim() : '';
        const seat = (typeof msg.seat === 'string' && SEAT_ID_RE.test(msg.seat.trim())) ? msg.seat.trim() : '';
        if (!ROOM_ID_RE.test(requestedRoom) || !seat) {
          safeSend(ws, { type: 'invalid_room' });
          return;
        }
        if (ws.roomId && ws.roomId !== requestedRoom) {
          leaveCurrentRoom(ws, false);
        }

        const room = rooms.get(requestedRoom);
        if (!room) {
          safeSend(ws, { type: 'room_not_found' });
          return;
        }

        // Approved seat (returning host, previously admitted partner, or QR handoff) enters immediately.
        if (room.approvedSeats.has(seat)) {
          admitSocketToRoom(ws, requestedRoom, room, seat);
          return;
        }

        // Unapproved guest enters waiting room until host explicitly admits them.
        if (room.members.size >= 2) {
          safeSend(ws, { type: 'room_full' });
          return;
        }
        if (room.waiters.size >= MAX_WAITERS_PER_ROOM && !room.waiters.has(seat)) {
          safeSend(ws, { type: 'room_full' });
          return;
        }

        const prevWaiter = room.waiters.get(seat);
        if (prevWaiter && prevWaiter !== ws) {
          prevWaiter._replaced = true;
          room.waiters.delete(seat);
          try { prevWaiter.terminate(); } catch {}
        }

        ws.roomId = requestedRoom;
        ws.seatId = seat;
        ws.role = 'waiter';
        room.waiters.set(seat, ws);

        safeSend(ws, { type: 'waiting_for_host', hostOnline: Boolean(findHostSocket(room)) });
        return;
      }

      if (msg.type === 'knock') {
        if (ws.role !== 'waiter' || !ws.roomId || !rooms.has(ws.roomId)) return;
        if (!isValidEncEnvelope(msg.env)) return;
        const room = rooms.get(ws.roomId);
        const hostWs = findHostSocket(room);
        if (!hostWs) {
          safeSend(ws, { type: 'waiting_for_host', hostOnline: false });
          return;
        }
        safeSend(hostWs, { type: 'knock_request', seat: ws.seatId, env: msg.env });
        return;
      }

      if (msg.type === 'admit' || msg.type === 'decline') {
        if (ws.role !== 'member' || !ws.roomId || !rooms.has(ws.roomId)) return;
        const room = rooms.get(ws.roomId);
        if (ws.seatId !== room.hostSeat) return;

        const targetSeat = (typeof msg.seat === 'string' && SEAT_ID_RE.test(msg.seat.trim())) ? msg.seat.trim() : '';
        if (!targetSeat || targetSeat === room.hostSeat) return;

        const guestWs = room.waiters.get(targetSeat);
        room.waiters.delete(targetSeat);

        if (msg.type === 'decline') {
          room.approvedSeats.delete(targetSeat);
          if (guestWs) {
            safeSend(guestWs, { type: 'join_declined' });
            guestWs.roomId = null;
            guestWs.role = '';
          }
          return;
        }

        if (room.members.size >= 2) {
          if (guestWs) {
            safeSend(guestWs, { type: 'room_full' });
            guestWs.roomId = null;
            guestWs.role = '';
          }
          return;
        }

        // Keep strictly 2 approved seats (host + newly admitted partner).
        room.approvedSeats = new Set([room.hostSeat, targetSeat]);
        if (guestWs && guestWs.readyState === WebSocket.OPEN) {
          admitSocketToRoom(guestWs, ws.roomId, room, targetSeat);
        }
        for (const [otherSeat, otherWs] of room.waiters.entries()) {
          safeSend(otherWs, { type: 'room_full' });
          otherWs.roomId = null;
          otherWs.role = '';
          room.waiters.delete(otherSeat);
        }
        return;
      }

      // Relay E2EE traffic strictly between admitted room members (never waiters)
      if (ws.role === 'member' && ws.roomId && rooms.has(ws.roomId)) {
        const room = rooms.get(ws.roomId);
        if (!room.members.has(ws)) return;
        for (const client of room.members) {
          if (client !== ws && client.readyState === WebSocket.OPEN) {
            client.send(rawText);
          }
        }
      }
    } catch (_) {}
  });

  ws.on('close', () => {
    leaveCurrentRoom(ws, false);
  });
});

const heartbeat = setInterval(() => {
  for (const ws of wss.clients) {
    if (ws.isAlive === false) {
      ws.terminate();
      continue;
    }
    ws.isAlive = false;
    ws.ping();
  }
}, 15000);

wss.on('close', () => clearInterval(heartbeat));

const port = process.env.PORT || 3000;
server.listen(port, () => {
  console.log(`CloseBy relay + PWA v1.0.8 on :${port}`);
  const jsAsset = resolveVendorAsset(VENDOR_FILES['/vendor/movi-player/element.slim.global.js'].files);
  const wasmAsset = resolveVendorAsset(VENDOR_FILES['/vendor/movi-player/movi.wasm'].files);
  console.log(`[movi-player] js=${jsAsset ? jsAsset.name + ' (' + jsAsset.size + 'B)' : 'MISSING'} wasm=${wasmAsset ? wasmAsset.name + ' (' + wasmAsset.size + 'B)' : 'MISSING'}`);
});
