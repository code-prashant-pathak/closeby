# CloseBy (v1.0.8)

**Watch movies together in VLC from different places — privately and securely.** CloseBy is a lightweight Windows app for couples and friends who want synchronized local VLC playback over the internet without Discord streams, screen sharing, media servers, or exposing VLC to your network.

Both people launch an isolated, localhost-only VLC session from inside CloseBy, share a 16-character encrypted room key privately, open the same local video file, and watch in sync with end-to-end encrypted playback controls.

## Security & Hardening Highlights (v1.0.8)

- **End-to-end encrypted sync (AES-256-GCM):** Rooms use 16-character cryptographic keys (`XXXX-XXXX-XXXX-XXXX`) generated with `crypto/rand`. Only a SHA-256 hash of the room key is sent to the relay as the room ID; all playback controls, ready signals, durations, and optional titles are encrypted before leaving your laptop.
- **Ephemeral, localhost-only Safe VLC:** No longer edits `%APPDATA%\vlc\vlcrc` or sets a permanent hardcoded password. Clicking **Launch Safe VLC (127.0.0.1)** starts desktop VLC bound strictly to `127.0.0.1` on a random free local port with a fresh 32-character in-memory password that disappears when you close VLC.
- **No silent auto-updater & no hidden PowerShell:** Removed automatic GitHub binary downloads/restarts and background PowerShell shortcut creation.
- **Privacy by default:** Video filenames are hidden by default (duration matching still verifies you have the same cut). You can opt in to share filenames inside the encrypted channel.
- **Legacy cleanup & built-in help:** Automatically detects and offers one-click cleanup if an older version left `http-password=togetherly` in `vlcrc`, and includes a built-in `?` Help dialog.
- **Compatible with the existing relay & future VLC updates:** Works out of the box with the existing Render WebSocket relay (`wss://closeby-b509.onrender.com/ws`), supports custom self-hosted relays via `CLOSEBY_SERVER_URL`, and uses flexible JSON parsing for future VLC desktop updates.
- **Universal Mobile, iPad & Laptop Hangout Suite (PWA + Desktop EXE):** Pair Windows (`closeby.exe`), iPhone, iPad, and Android in any combination via `docs/app/` (GitHub Pages) or directly on the Render HTTPS URL (`/` & `/app/`), complete with 3-tier adaptive layouts, offline pure-SVG QR pairing + 1-tap Device Handoff, `.srt`→`WebVTT` subtitle conversion, native OS Picture-in-Picture, and Screen Wake Lock.
- **3-Mode Screen Share, Glowing Laser Pointer & `144p`–`1080p` HD Video Ladder:** Share live OS screens/windows/tabs (`getDisplayMedia`), stream video clips or photo slides (`captureStream` fallback for iPhone Safari), or point a rear camera—paired with an E2EE Laser Pointer, `Auto` / `144p`–`1080p` / `Lite` presets, Partner `RX Cap`, `40 kbps` Opus voice, Wi-Fi↔5G `restartIce()`, chat photos & voice notes, and a 3-emoji DTLS fingerprint verification badge.
- **Direct P2P Movie & `.srt` File Transfer + Saved Media Vault:** Stream video and subtitle files directly peer-to-peer with explicit receiver consent, 1 MB SHA-256 block verification, byte-offset resume, native Windows direct-to-disk saving, and an on-device OPFS **📁 Saved Vault** for next-session playback.
- **Permanent Mid-Movie Sync Auto-Healing & Hardened Cryptography:** Eliminates mid-movie `room_full` drops via per-room `seatId` `0 ms` ghost-socket replacement, 15s JSON keepalives, and queued sync flush, while enforcing 16-character keys, multi-`SID` anti-replay maps, bot-safe `#room=` hash links (`no-referrer`), masked room-key badges during screen share, and Windows DPAPI `room-cache.json` encryption.
- **Google Meet-Style Embedded VLC Theater + 1-Click Pop-Out (Mode B):** Renders VLC hardware-accelerated video directly inside CloseBy's left theater stage (`--drawable-hwnd`) with a custom timeline scrubber, audio/subtitle track switchers, `+SRT` loader, and fullscreen (`F`) — plus a 1-click **Pop Out VLC / Embed in App** toggle that seamlessly moves playback to desktop VLC and back at the exact timestamp.
- **Uncropped 4:3 Resizable Video Tiles & Theater Split:** Side-by-side 4:3 Partner and Self tiles (`Fit` uncropped face by default, `Fill` zoom toggle, and `⤢` Partner Spotlight with corner Self PiP) plus drag-resizable horizontal (Movie ↔ Sidebar, with `Cinema / Balanced / Call` presets) and vertical (Camera Tiles ↕ Chat/Games) splitters.
- **Dual-Mode Cinema + Full-Screen Game Arena (7 Synced Games):** Switch the main ~73% stage anytime between **🎬 Cinema** (auto-pausing VLC when entering Games) and **🎮 Game Arena** while keeping resizable 4:3 Video Chat and 100%-dedicated Encrypted Chat + Gboard Emoji Picker live on the right. Includes **🎨 Draw & Guess** (full-stage live canvas + chat guess matching), **🚢 Battleship** (8×8 naval duel), **🔴🟡 Connect 4**, **🟩 Wordle Duel**, **♟️ Checkers**, **🍿 Who Picks?** (RPS + Emoji Tic-Tac-Toe), and **💕 Date Prompts & Scene Bets**.
- **Cinema & Hardware Tuning Suite:** Adjust per-room **Cut Sync Offset** (`±10s`), nudge **Subtitle Delay** (`±250ms`), drag-and-drop movies or `.srt` files directly onto the window, start a synced **☕ Break Timer**, rate movies secretly via **⭐ Movie Rating Journal**, select specific **Webcam / Mic / Speaker** devices (`setSinkId`), tune the live **Anti-Echo Mic Gate Meter**, toggle **🌙 Low-Light Boost** & **🔔 Soft Chimes**, and switch between 3 local room themes (*Midnight*, *Warm Amber*, *OLED Black*).
- **Decoupled Audio/Video Streams & Strictly Local Volumes:** Dedicated muted video + separate voice elements keep camera feeds rock-solid when toggling microphones, while Movie (`Vol`) and Partner Speaker (`Spk`) volumes stay 100% local to each person's laptop (`Auto-Duck` defaults to OFF).
- **4-Layer Anti-Echo Speaker Mode (ON by Default) + Push-to-Talk (`V`):** Combines `autoGainControl` suppression, a Web Audio voice-band filter (`95 Hz–7.2 kHz`) + dynamic Voice Gate (with half-duplex threshold boost when your partner speaks), **Auto-Duck VLC** (smoothly dipping local movie volume to 32% during speech), an independent Partner Speaker slider, and optional Push-to-Talk (`V`).
- **Independent Partner Video & Voice (WebRTC P2P + E2EE Lite Relay Fallback):** Share live reaction video and voice directly inside CloseBy with zero WhatsApp, Google Meet, or third-party logins. Camera and mic start strictly OFF, support live bandwidth presets (**Low ~40 MB/hr**, **Balanced ~95 MB/hr**, **Uncapped 480p**, or **Lite Relay ~15 MB/hr**), and automatically fall back to AES-256-GCM encrypted Lite Relay frames if strict mobile-hotspot CGNAT blocks direct P2P.
- **Encrypted Chat, Quick Reactions & Responsive Pin-on-Top Mini Overlay:** Chat privately inside the same AES-256-GCM channel (with per-session sender IDs, monotonic anti-replay sequence numbers, and background taskbar flash alerts) and click **Mini Overlay** (`M`) to float partner video, **Play/Pause**, **Sync Now**, reactions, and chat cleanly above VLC without clipping.
- **Single-Instance Guard, Safe VLC Reuse & Stopped-Seek Reliability:** Prevents duplicate tray copies, reuses an already-open Safe VLC session without interrupting your movie, seeks reliably even when VLC is in `stopped` state, and provides visible **Quit** buttons plus explicit **Sync me now** diagnostics.

## Why CloseBy?

- Built for couples and friends watching local movies, shows, or anime together across cities or countries
- Works with desktop VLC Media Player on Windows (from videolan.org or the standard Desktop Microsoft Store package — not the older "VLC UWP" app)
- Syncs play, pause, and timeline seeking both ways over standard outbound HTTPS/WebSocket (`wss://`) with no port forwarding required
- Copyable invite text, ready state, manual **Sync me now** recovery, and **Leave room** control
- Same-video duration check and clear Safe VLC, partner, and room health status
- Lightweight standalone Windows EXE that runs quietly in the system tray (right-click tray icon to quit)

## How It Works

1. Click **Launch Safe VLC (127.0.0.1)** in CloseBy and open your local video file inside that VLC window.
2. One person clicks **Create encrypted room** and shares the 16-character room key privately (e.g., via WhatsApp/Signal).
3. The other person clicks **Join room** and pastes the room key.
4. Play, pause, and seek actions sync both ways over the relay using AES-256-GCM encryption.

> **Note:** Both people must use this same `v1.0.8` build so their encrypted rooms interoperate. Both laptops must also have the same cut/frame-rate of the video file locally.

## Requirements

- Windows 10/11 (with Microsoft Edge WebView2 Runtime, preinstalled on modern Windows)
- Desktop VLC Media Player (Win32 build from videolan.org or Desktop Microsoft Store; **VLC UWP** does not support the HTTP interface)
- Both people have the same video file locally
- Internet connection for the WebSocket relay
- Go 1.26+ (only needed on the computer building `closeby.exe`)

## Building from Source (Windows)

Because auto-updates are intentionally disabled, build `closeby.exe` directly from audited source and share that exact binary (and its SHA-256 hash) with your friend.

1. Install Go 1.26+ from `https://go.dev/dl/`.
2. Double-click **`build.bat`** in the repository root.

`build.bat` refreshes Go dependencies, generates `client/go.sum`, compiles a console-free pure-Go `closeby.exe`, and prints its SHA-256 checksum.

Manual build alternative:

```powershell
cd client
go mod tidy
$env:CGO_ENABLED="0"
go build -trimpath -ldflags="-H=windowsgui -s -w" -o ..\closeby.exe .
```

## Optional Environment Variables

| Variable | Purpose |
| --- | --- |
| `CLOSEBY_SERVER_URL` | Override the default relay with your own `wss://` server (or `ws://localhost:3000` for local testing). |
| `CLOSEBY_VLC_PATH` | Explicit path to `vlc.exe` if installed in a non-standard folder. |
| `CLOSEBY_VLC_URL` & `CLOSEBY_VLC_PASS` | Connect to a manually launched localhost VLC instance (`http://127.0.0.1:<port>/requests/status.json`). |
| `CLOSEBY_TURN_URL`, `CLOSEBY_TURN_USER`, `CLOSEBY_TURN_PASS` | Optional custom WebRTC TURN server for full audio+video P2P traversal behind symmetric CGNAT. |

## Running Your Own Relay Server (Optional)

The repository includes a hardened Node.js WebSocket relay (`server/index.js`) with a 32 KB payload cap, 30s dead-socket heartbeat, room ID validation, room-leak cleanup, and per-connection rate limiting:

```powershell
cd server
npm install
npm start
```

Deploy `server/` to Render (using `render.yaml`) or any Node.js host with TLS, then point clients to it with `CLOSEBY_SERVER_URL`.

## Privacy

CloseBy never uploads or streams your video. Your local VLC control port binds exclusively to `127.0.0.1` with an ephemeral random password. Over the internet, the relay server sees only an opaque SHA-256 room hash and AES-256-GCM encrypted messages — it cannot read your room key, playback state, timestamps, duration, or filenames.

## Credits

Originally built upon and inspired by **togetherly**, customized and rebranded as **CloseBy**.
