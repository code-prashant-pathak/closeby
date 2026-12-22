package main

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/gorilla/websocket"
	webview "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	defaultServerURL   = "wss://closeby-b509.onrender.com/ws"
	pollInterval       = 500 * time.Millisecond
	seekThreshold      = 3.0
	maxWSMessageBytes  = 64 * 1024
	maxVLCBodyBytes    = 256 * 1024
	maxMediaSeconds    = 86400 * 7
	roomAlphabet       = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	wsHandshakeTimeout = 45 * time.Second
	wsPingInterval     = 15 * time.Second
	wsReadTimeout      = 40 * time.Second
	maxReconnectDelay  = 12 * time.Second
	maxRoomCacheAge    = 12 * time.Hour
	maxChatRunes       = 400
	maxReactionRunes    = 16
	maxRTCPayloadBytes  = 24 * 1024
	maxCamFrameChars    = 20 * 1024
	maxGamePayloadBytes = 16 * 1024
	maxReactSpriteBytes = 64 * 1024
	maxChunkPayloadBytes = 22 * 1024
	theaterWinWidth    = 1140
	theaterWinHeight   = 680
	miniWinWidth       = 375
	miniWinHeight      = 580
	singleInstanceName = "Local\\closeby-single-instance"

	// Win32
	wmMove                   = 0x0003
	wmSize                   = 0x0005
	wmClose                  = 0x0010
	wmCommand                = 0x0111
	wmSetIcon                = 0x0080
	wmLButtonDown            = 0x0201
	wmLButtonUp              = 0x0202
	wmRButtonUp              = 0x0205
	wmParentNotify           = 0x0210
	wmDropFiles              = 0x0233
	wmNull                   = 0x0000
	wmMouseActivate          = 0x0021
	wmTimer                  = 0x0113
	maNoActivate             = 3
	wmTrayIcon               = 0x8001
	wmBridgeDispatch         = 0x8002
	bridgeTrackTimerID       = 1
	gwlStyle                 = ^uintptr(15)
	gwlpWndProc              = ^uintptr(3)
	gwlpHwndParent           = ^uintptr(7)
	wsPopup                  = 0x80000000
	wsChild                  = 0x40000000
	wsClipSiblings           = 0x04000000
	wsClipChildren           = 0x02000000
	wsOverlappedWindow       = 0x00CF0000
	wsExTransparent          = 0x00000020
	wsExToolWindow           = 0x00000080
	wsExLayered              = 0x00080000
	wsExNoActivate           = 0x08000000
	gwHwndNext               = 2
	gwHwndPrev               = 3
	gwChild                  = 5
	swHide                   = 0
	swShowNoActivate         = 4
	swRestore                = 9
	ulwAlpha                 = 0x00000002
	acSrcOver                = 0x00
	acSrcAlpha               = 0x01
	nimAdd                   = 0
	nimDelete                = 2
	nifMessage               = 1
	nifIcon                  = 2
	nifTip                   = 4
	idiApp                   = uintptr(32512)
	iconSmall                = 0
	iconBig                  = 1
	imageIcon                = 1
	lrLoadFromFile           = 0x00000010
	mfString                 = 0x00000000
	tpmRightButton           = 0x0002
	tpmReturnCmd             = 0x0100
	trayQuitID               = 1001
	hwndTop                  = uintptr(0)
	hwndTopmost              = ^uintptr(0)
	hwndNoTopmost            = ^uintptr(1)
	swpNoSize                = 0x0001
	swpNoMove                = 0x0002
	swpNoZOrder              = 0x0004
	swpNoActivate            = 0x0010
	swpFrameChanged          = 0x0020
	swpShowWindow            = 0x0040
	swpNoOwnerZOrder         = 0x0200
	flashwTray               = 0x00000002
	flashwTimerNoFg          = 0x0000000C
	blackBrush               = 4
	monitorDefaultToNearest  = 2
	ofnNoChangeDir           = 0x00000008
	ofnPathMustExist         = 0x00000800
	ofnFileMustExist         = 0x00001000
	ofnExplorer              = 0x00080000
	ofnOverwritePrompt       = 0x00000002
	dpapiUIForbidden         = 0x00000001
	coInitApartmentThreaded  = 0x00000002
	coInitDisableOle1DDE     = 0x00000004
	mbOK                     = 0x00000000
	mbIconError              = 0x00000010
	webviewProfileDirName    = "webview2-profile"
	appBrowserProfileName    = "app-browser-profile"
	argNativeWV2             = "--native-wv2"
	argNativeWV2Fresh        = "--native-wv2-fresh"
	maxUIRPCBytes            = 256 * 1024
)

var appVersion = "1.0.8"

// ── Win32 ─────────────────────────────────────────────────────────────────────

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	comdlg32 = windows.NewLazySystemDLL("comdlg32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	crypt32  = windows.NewLazySystemDLL("crypt32.dll")
	ole32    = windows.NewLazySystemDLL("ole32.dll")

	setWinLong        = user32.NewProc("SetWindowLongPtrW")
	getWinLong        = user32.NewProc("GetWindowLongPtrW")
	callWinProc       = user32.NewProc("CallWindowProcW")
	defWinProc        = user32.NewProc("DefWindowProcW")
	registerClassEx   = user32.NewProc("RegisterClassExW")
	createWindowEx      = user32.NewProc("CreateWindowExW")
	destroyWindow       = user32.NewProc("DestroyWindow")
	showWin             = user32.NewProc("ShowWindow")
	setForeground       = user32.NewProc("SetForegroundWindow")
	getForeground       = user32.NewProc("GetForegroundWindow")
	setFocus            = user32.NewProc("SetFocus")
	setWinPos           = user32.NewProc("SetWindowPos")
	getClientRect       = user32.NewProc("GetClientRect")
	getWindowRect       = user32.NewProc("GetWindowRect")
	getWindow           = user32.NewProc("GetWindow")
	findWindow          = user32.NewProc("FindWindowW")
	getDC               = user32.NewProc("GetDC")
	releaseDC           = user32.NewProc("ReleaseDC")
	clientToScreen      = user32.NewProc("ClientToScreen")
	isWindowVisible     = user32.NewProc("IsWindowVisible")
	isIconic            = user32.NewProc("IsIconic")
	updateLayeredWindow = user32.NewProc("UpdateLayeredWindow")
	monitorFromWindow   = user32.NewProc("MonitorFromWindow")
	getMonitorInfo      = user32.NewProc("GetMonitorInfoW")
	flashWinEx          = user32.NewProc("FlashWindowEx")
	loadIcon            = user32.NewProc("LoadIconW")
	loadImage           = user32.NewProc("LoadImageW")
	sendMessage         = user32.NewProc("SendMessageW")
	postMessage         = user32.NewProc("PostMessageW")
	getCursorPos        = user32.NewProc("GetCursorPos")
	createPopup         = user32.NewProc("CreatePopupMenu")
	appendMenu          = user32.NewProc("AppendMenuW")
	trackPopup          = user32.NewProc("TrackPopupMenu")
	destroyMenu         = user32.NewProc("DestroyMenu")
	shellNotify         = shell32.NewProc("Shell_NotifyIconW")
	dragAcceptFiles     = shell32.NewProc("DragAcceptFiles")
	dragQueryFile       = shell32.NewProc("DragQueryFileW")
	dragFinish          = shell32.NewProc("DragFinish")
	getStockObject      = gdi32.NewProc("GetStockObject")
	createCompatibleDC  = gdi32.NewProc("CreateCompatibleDC")
	deleteDC            = gdi32.NewProc("DeleteDC")
	createDIBSection    = gdi32.NewProc("CreateDIBSection")
	selectObject        = gdi32.NewProc("SelectObject")
	deleteObject        = gdi32.NewProc("DeleteObject")
	getOpenFileName   = comdlg32.NewProc("GetOpenFileNameW")
	getSaveFileName   = comdlg32.NewProc("GetSaveFileNameW")
	getModuleHandle   = kernel32.NewProc("GetModuleHandleW")
	localFree         = kernel32.NewProc("LocalFree")
	cryptProtectData   = crypt32.NewProc("CryptProtectData")
	cryptUnprotectData = crypt32.NewProc("CryptUnprotectData")
	messageBoxW                   = user32.NewProc("MessageBoxW")
	coInitializeEx                = ole32.NewProc("CoInitializeEx")
	setProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
	setProcessDPIAware            = user32.NewProc("SetProcessDPIAware")
	enumWindows                   = user32.NewProc("EnumWindows")
	enumChildWindows              = user32.NewProc("EnumChildWindows")
	getWindowTextW                = user32.NewProc("GetWindowTextW")
	getClassNameW                 = user32.NewProc("GetClassNameW")
	isWindow                      = user32.NewProc("IsWindow")
	getMessageW                   = user32.NewProc("GetMessageW")
	translateMessage              = user32.NewProc("TranslateMessage")
	dispatchMessageW              = user32.NewProc("DispatchMessageW")
	postQuitMessage               = user32.NewProc("PostQuitMessage")
	setTimer                      = user32.NewProc("SetTimer")
	killTimer                     = user32.NewProc("KillTimer")
)

var gAppIcon uintptr

func init() {
	runtime.LockOSThread()
	if setProcessDpiAwarenessContext.Find() == nil {
		_, _, _ = setProcessDpiAwarenessContext.Call(^uintptr(3))
	} else if setProcessDPIAware.Find() == nil {
		_, _, _ = setProcessDPIAware.Call()
	}
	_, _, _ = coInitializeEx.Call(0, coInitApartmentThreaded|coInitDisableOle1DDE)
}

type notifyIconData struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	_                [4]byte
}

type point struct {
	X int32
	Y int32
}

type winMsg struct {
	HWnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

type winSize struct {
	CX int32
	CY int32
}

type blendFunction struct {
	BlendOp             byte
	BlendFlags          byte
	SourceConstantAlpha byte
	AlphaFormat         byte
}

type bitmapInfoHeader struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

type bitmapInfo struct {
	BmiHeader bitmapInfoHeader
	BmiColors [1]uint32
}

type reactParticle struct {
	w       int
	h       int
	bgra    []byte
	born    time.Time
	dur     time.Duration
	laneX   float64
	swayAmp float64
	swayHz  float64
	phase   float64
}

type winRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type monitorInfo struct {
	CbSize    uint32
	RcMonitor winRect
	RcWork    winRect
	DwFlags   uint32
}

type flashWInfo struct {
	CbSize    uint32
	HWnd      uintptr
	DwFlags   uint32
	UCount    uint32
	DwTimeout uint32
}

type wndClassExW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type openFileNameW struct {
	LStructSize       uint32
	HwndOwner         uintptr
	HInstance         uintptr
	LpstrFilter       *uint16
	LpstrCustomFilter *uint16
	NMaxCustFilter    uint32
	NFilterIndex      uint32
	LpstrFile         *uint16
	NMaxFile          uint32
	LpstrFileTitle    *uint16
	NMaxFileTitle     uint32
	LpstrInitialDir   *uint16
	LpstrTitle        *uint16
	Flags             uint32
	NFileOffset       uint16
	NFileExtension    uint16
	LpstrDefExt       *uint16
	LCustData         uintptr
	LpfnHook          uintptr
	LpTemplateName    *uint16
	PvReserved        uintptr
	DwReserved        uint32
	FlagsEx           uint32
}

type dpapiBlob struct {
	CbData uint32
	PbData *byte
}

type goRxTransfer struct {
	mu        sync.Mutex
	id        string
	finalPath string
	partPath  string
	totalSize int64
	written   int64
	file      *os.File
}

// ── State ─────────────────────────────────────────────────────────────────────

type roomSession struct {
	roomKey  string
	display  string
	isHost   bool
	roomID   string
	senderID string
	seatID   string
	nickname string
	aead     cipher.AEAD
	stopCh   chan struct{}
	stopOnce sync.Once

	txSeq     atomic.Uint64
	replayMu  sync.Mutex
	peerSeqs  map[string]uint64
	peerOrder []string

	admitted atomic.Bool
	standby  atomic.Bool
	wakeCh   chan struct{}

	pendMu  sync.Mutex
	pendEvt *syncEvent

	connMu sync.Mutex
	conn   *websocket.Conn
}

func (s *roomSession) acceptEventSeq(sid string, seq uint64) bool {
	if s == nil || sid == "" || sid == s.senderID || seq == 0 {
		return false
	}
	s.replayMu.Lock()
	defer s.replayMu.Unlock()
	if s.peerSeqs == nil {
		s.peerSeqs = make(map[string]uint64)
	}
	prev, exists := s.peerSeqs[sid]
	if exists && seq <= prev {
		return false
	}
	if !exists {
		if len(s.peerOrder) >= 16 {
			oldest := s.peerOrder[0]
			s.peerOrder = s.peerOrder[1:]
			delete(s.peerSeqs, oldest)
		}
		s.peerOrder = append(s.peerOrder, sid)
	}
	s.peerSeqs[sid] = seq
	return true
}

func (s *roomSession) setPendingPlayback(e syncEvent) {
	if s == nil {
		return
	}
	s.pendMu.Lock()
	cp := e
	s.pendEvt = &cp
	s.pendMu.Unlock()
}

func (s *roomSession) takePendingPlayback() *syncEvent {
	if s == nil {
		return nil
	}
	s.pendMu.Lock()
	ev := s.pendEvt
	s.pendEvt = nil
	s.pendMu.Unlock()
	return ev
}

func (s *roomSession) notifyWake() {
	if s == nil || s.wakeCh == nil {
		return
	}
	select {
	case s.wakeCh <- struct{}{}:
	default:
	}
}

func (s *roomSession) forceReconnect() {
	if s == nil {
		return
	}
	s.standby.Store(false)
	s.connMu.Lock()
	c := s.conn
	s.conn = nil
	s.connMu.Unlock()
	if c != nil {
		_ = c.Close()
	}
	s.notifyWake()
}

func (s *roomSession) setStandby(on bool) {
	if s == nil {
		return
	}
	s.standby.Store(on)
	if on {
		s.connMu.Lock()
		c := s.conn
		s.conn = nil
		s.connMu.Unlock()
		if c != nil {
			_ = c.Close()
		}
	} else {
		s.notifyWake()
	}
}

func (s *roomSession) isStopped() bool {
	if s == nil {
		return true
	}
	select {
	case <-s.stopCh:
		return true
	default:
		return false
	}
}

func (s *roomSession) setConn(c *websocket.Conn) {
	if s == nil {
		return
	}
	s.connMu.Lock()
	prev := s.conn
	s.conn = c
	stopped := s.isStopped()
	s.connMu.Unlock()
	if prev != nil && prev != c {
		_ = prev.Close()
	}
	if stopped && c != nil {
		_ = c.Close()
	}
}

func (s *roomSession) clearConn(c *websocket.Conn) {
	if s == nil {
		return
	}
	s.connMu.Lock()
	if s.conn == c {
		s.conn = nil
	}
	s.connMu.Unlock()
	if c != nil {
		_ = c.Close()
	}
}

func (s *roomSession) writeText(payload []byte) error {
	if s == nil {
		return errors.New("not connected")
	}
	s.connMu.Lock()
	defer s.connMu.Unlock()
	if s.conn == nil {
		return errors.New("not connected")
	}
	_ = s.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return s.conn.WriteMessage(websocket.TextMessage, payload)
}

func (s *roomSession) writePing() error {
	if s == nil {
		return errors.New("not connected")
	}
	s.connMu.Lock()
	defer s.connMu.Unlock()
	if s.conn == nil {
		return errors.New("not connected")
	}
	_ = s.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return s.conn.WriteMessage(websocket.PingMessage, nil)
}

func (s *roomSession) close() {
	if s == nil {
		return
	}
	s.stopOnce.Do(func() {
		close(s.stopCh)
		s.connMu.Lock()
		c := s.conn
		s.conn = nil
		s.connMu.Unlock()
		if c != nil {
			_ = c.Close()
		}
	})
}

type cachedRoom struct {
	RoomKey  string `json:"room_key"`
	IsHost   bool   `json:"is_host"`
	SeatID   string `json:"seat_id,omitempty"`
	Nickname string `json:"nickname,omitempty"`
	SavedAt  string `json:"saved_at"`
}

type vlcTrackItem struct {
	ID    int    `json:"id"`
	Label string `json:"label"`
}

var (
	gView             webview.WebView
	gHWND             uintptr
	gVlcHostHWND      uintptr
	gReactOverlayHWND uintptr
	gReactMemDC       uintptr
	gReactDIB         uintptr
	gReactOldBmp      uintptr
	gReactBits        unsafe.Pointer
	gReactW           int32
	gReactH           int32
	gReactShown       bool
	origWndProc       uintptr

	reactMu           sync.Mutex
	reactParticles    []reactParticle
	reactWakeCh       = make(chan struct{}, 1)
	reactFramePending atomic.Bool

	gWindowReady atomic.Bool
	gQuitting    atomic.Bool

	gBridgeMode       atomic.Bool
	gBridgeOrigin     string
	gBridgeInitJS     []string
	gBridgeMu         sync.Mutex
	gBridgeClients    = make(map[*bridgeClient]struct{})
	gBridgeQueue      []string
	gBridgeHadClient  bool
	gBridgeStopCh     = make(chan struct{})
	gBridgeStopOnce   sync.Once
	gBridgeBrowserMu  sync.Mutex
	gBridgeBrowserCmd *exec.Cmd
	gBridgeDispatchMu sync.Mutex
	gBridgeDispatchQ  []func()
	gBridgeTitle      string
	gBridgeOwnerHWND  uintptr
	gBridgeWindowSeen atomic.Bool
	gBridgeLastX      int32
	gBridgeLastY      int32
	gBridgeLastW      int32
	gBridgeLastH      int32
	gBridgeLastShown  bool
	enumWinOnce       sync.Once
	enumWinCB         uintptr
	enumChildCB       uintptr
	enumSearchMu      sync.Mutex
	enumWantTitle     string
	enumExactHWND     uintptr
	enumPrefixHWND    uintptr
	enumRenderHWND    uintptr

	gLocalAPIToken string
	xferMu         sync.Mutex
	activeRxMap    = make(map[string]*goRxTransfer)

	ignoreMu    sync.Mutex
	ignoreUntil time.Time

	sessionMu sync.Mutex
	gSession  *roomSession

	vlcMu           sync.RWMutex
	vlcBaseURL      string
	vlcPlaylistURL  string
	vlcPass         string
	vlcManagedPID   int
	vlcCmd          *exec.Cmd
	vlcEmbeddedMode = true
	vlcMoviePath    string
	vlcSubPath      string
	vlcLastTime     float64
	vlcLastState    string
	vlcHasMedia     bool
	vlcBaseVolume   = 256
	vlcDucked       bool

	vpMu         sync.Mutex
	lastVpX      float64
	lastVpY      float64
	lastVpW      float64
	lastVpH      float64
	lastVpViewW  float64
	lastVpViewH  float64
	lastVpDpr    = 1.0
	lastVpDomVis bool

	winStateMu   sync.Mutex
	isFullscreen bool
	savedWinStyle uintptr
	savedWinRect winRect

	prefMu           sync.RWMutex
	shareFilename    bool
	cacheRoomEnabled = true
	userPinned       bool
	syncOffsetSec    float64

	vlcHTTPClient = &http.Client{Timeout: 1200 * time.Millisecond}

	errVLCNotStarted = errors.New("safe VLC not launched")
)

type bridgeClient struct {
	conn    *websocket.Conn
	writeMu sync.Mutex
}

func (bc *bridgeClient) sendJS(js string) error {
	bc.writeMu.Lock()
	defer bc.writeMu.Unlock()
	_ = bc.conn.SetWriteDeadline(time.Now().Add(4 * time.Second))
	return bc.conn.WriteMessage(websocket.TextMessage, []byte(js))
}

func broadcastBridgeJS(js string) {
	gBridgeMu.Lock()
	if len(gBridgeClients) == 0 {
		if len(gBridgeQueue) >= 128 {
			gBridgeQueue = gBridgeQueue[1:]
		}
		gBridgeQueue = append(gBridgeQueue, js)
		gBridgeMu.Unlock()
		return
	}
	clients := make([]*bridgeClient, 0, len(gBridgeClients))
	for c := range gBridgeClients {
		clients = append(clients, c)
	}
	gBridgeMu.Unlock()

	for _, c := range clients {
		if err := c.sendJS(js); err != nil {
			_ = c.conn.Close()
			gBridgeMu.Lock()
			delete(gBridgeClients, c)
			gBridgeMu.Unlock()
		}
	}
}

func bridgeClientCount() (int, bool) {
	gBridgeMu.Lock()
	defer gBridgeMu.Unlock()
	return len(gBridgeClients), gBridgeHadClient
}

func evalUI(js string) {
	if gBridgeMode.Load() {
		broadcastBridgeJS(js)
		return
	}
	if gView != nil {
		gView.Dispatch(func() {
			if gView != nil {
				gView.Eval(js)
			}
		})
	}
}

func jsStr(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func isIgnoring() bool {
	ignoreMu.Lock()
	defer ignoreMu.Unlock()
	return time.Now().Before(ignoreUntil)
}

func setIgnore() {
	ignoreMu.Lock()
	defer ignoreMu.Unlock()
	ignoreUntil = time.Now().Add(1500 * time.Millisecond)
}

func getShareFilename() bool {
	prefMu.RLock()
	defer prefMu.RUnlock()
	return shareFilename
}

func setShareFilename(enabled bool) {
	prefMu.Lock()
	shareFilename = enabled
	prefMu.Unlock()
}

func getSyncOffset() float64 {
	prefMu.RLock()
	defer prefMu.RUnlock()
	return syncOffsetSec
}

func setSyncOffset(sec float64) {
	if math.IsNaN(sec) || math.IsInf(sec, 0) {
		sec = 0
	}
	if sec < -10.0 {
		sec = -10.0
	}
	if sec > 10.0 {
		sec = 10.0
	}
	prefMu.Lock()
	syncOffsetSec = sec
	prefMu.Unlock()
}

func getCacheRoomEnabled() bool {
	prefMu.RLock()
	defer prefMu.RUnlock()
	return cacheRoomEnabled
}

func setCacheRoomEnabled(enabled bool) {
	prefMu.Lock()
	cacheRoomEnabled = enabled
	prefMu.Unlock()
	if !enabled {
		clearRoomCache()
		return
	}
	if sess := currentSession(); sess != nil && sess.admitted.Load() {
		saveRoomCache(sess.display, sess.isHost, sess.seatID, sess.nickname)
	}
}

func roomCachePath() string {
	return filepath.Join(appDataDir(), "room-cache.json")
}

func dpapiEncrypt(plain []byte) ([]byte, error) {
	if len(plain) == 0 {
		return nil, errors.New("empty payload")
	}
	inBlob := dpapiBlob{CbData: uint32(len(plain)), PbData: &plain[0]}
	var outBlob dpapiBlob
	r1, _, err := cryptProtectData.Call(
		uintptr(unsafe.Pointer(&inBlob)),
		0, 0, 0, 0,
		dpapiUIForbidden,
		uintptr(unsafe.Pointer(&outBlob)),
	)
	if r1 == 0 || outBlob.PbData == nil {
		return nil, err
	}
	defer localFree.Call(uintptr(unsafe.Pointer(outBlob.PbData)))
	out := make([]byte, outBlob.CbData)
	copy(out, unsafe.Slice(outBlob.PbData, outBlob.CbData))
	return out, nil
}

func dpapiDecrypt(enc []byte) ([]byte, error) {
	if len(enc) == 0 {
		return nil, errors.New("empty payload")
	}
	inBlob := dpapiBlob{CbData: uint32(len(enc)), PbData: &enc[0]}
	var outBlob dpapiBlob
	r1, _, err := cryptUnprotectData.Call(
		uintptr(unsafe.Pointer(&inBlob)),
		0, 0, 0, 0,
		dpapiUIForbidden,
		uintptr(unsafe.Pointer(&outBlob)),
	)
	if r1 == 0 || outBlob.PbData == nil {
		return nil, err
	}
	defer localFree.Call(uintptr(unsafe.Pointer(outBlob.PbData)))
	out := make([]byte, outBlob.CbData)
	copy(out, unsafe.Slice(outBlob.PbData, outBlob.CbData))
	return out, nil
}

func saveRoomCache(displayKey string, isHost bool, seatID string, nickname string) {
	if !getCacheRoomEnabled() || displayKey == "" {
		return
	}
	rec := cachedRoom{
		RoomKey:  displayKey,
		IsHost:   isHost,
		SeatID:   seatID,
		Nickname: nickname,
		SavedAt:  time.Now().UTC().Format(time.RFC3339),
	}
	data, err := json.Marshal(rec)
	if err != nil {
		return
	}
	enc, err := dpapiEncrypt(data)
	if err != nil {
		return
	}
	wrapped := "dpapi:" + base64.StdEncoding.EncodeToString(enc)
	_ = os.WriteFile(roomCachePath(), []byte(wrapped), 0600)
}

func clearRoomCache() {
	_ = os.Remove(roomCachePath())
}

func loadRoomCache() (*cachedRoom, bool) {
	raw, err := os.ReadFile(roomCachePath())
	if err != nil {
		return nil, false
	}
	wrapped := strings.TrimSpace(string(raw))
	if !strings.HasPrefix(wrapped, "dpapi:") {
		clearRoomCache()
		return nil, false
	}
	enc, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(wrapped, "dpapi:"))
	if err != nil {
		clearRoomCache()
		return nil, false
	}
	data, err := dpapiDecrypt(enc)
	if err != nil {
		clearRoomCache()
		return nil, false
	}
	var rec cachedRoom
	if json.Unmarshal(data, &rec) != nil || rec.RoomKey == "" {
		clearRoomCache()
		return nil, false
	}
	savedAt, err := time.Parse(time.RFC3339, rec.SavedAt)
	if err != nil || time.Since(savedAt) > maxRoomCacheAge {
		clearRoomCache()
		return nil, false
	}
	if _, err := normalizeRoomKey(rec.RoomKey); err != nil {
		clearRoomCache()
		return nil, false
	}
	return &rec, true
}

func currentSession() *roomSession {
	sessionMu.Lock()
	defer sessionMu.Unlock()
	return gSession
}

func swapSession(next *roomSession) {
	sessionMu.Lock()
	prev := gSession
	gSession = next
	sessionMu.Unlock()
	if prev != nil && prev != next {
		prev.close()
	}
}

func clearSessionIfMatch(target *roomSession) {
	sessionMu.Lock()
	if gSession == target {
		gSession = nil
	}
	sessionMu.Unlock()
	if target != nil {
		target.close()
	}
}

// ── Crypto & Room Keys ────────────────────────────────────────────────────────

func randomFromAlphabet(n int, alphabet string) (string, error) {
	out := make([]byte, n)
	buf := make([]byte, n*2)
	maxByte := 256 - (256 % len(alphabet))
	filled := 0
	for filled < n {
		if _, err := rand.Read(buf); err != nil {
			return "", err
		}
		for _, b := range buf {
			if int(b) >= maxByte {
				continue
			}
			out[filled] = alphabet[int(b)%len(alphabet)]
			filled++
			if filled == n {
				break
			}
		}
	}
	return string(out), nil
}

func generateRoomKey() (string, error) {
	raw, err := randomFromAlphabet(16, roomAlphabet)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s-%s-%s-%s", raw[0:4], raw[4:8], raw[8:12], raw[12:16]), nil
}

func normalizeRoomKey(raw string) (string, error) {
	var b strings.Builder
	for _, r := range strings.ToUpper(strings.TrimSpace(raw)) {
		if r == '-' || r == ' ' || r == '\t' || r == '\n' || r == '\r' {
			continue
		}
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			continue
		}
		return "", errors.New("room code may only contain letters, digits, and hyphens")
	}
	norm := b.String()
	if len(norm) < 16 || len(norm) > 64 {
		return "", errors.New("room key must be at least 16 letters/digits for strong encryption")
	}
	return norm, nil
}

func formatRoomKey(norm string) string {
	if len(norm) == 16 {
		return fmt.Sprintf("%s-%s-%s-%s", norm[0:4], norm[4:8], norm[8:12], norm[12:16])
	}
	return norm
}

func deriveRoomSecrets(normKey string) (string, cipher.AEAD, error) {
	roomHash := sha256.Sum256([]byte("closeby:room:v1:" + normKey))
	roomID := hex.EncodeToString(roomHash[:])

	keyMaterial := sha256.Sum256([]byte("closeby:e2ee:v1:" + normKey))
	block, err := aes.NewCipher(keyMaterial[:])
	if err != nil {
		return "", nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return "", nil, err
	}
	return roomID, aead, nil
}

type encryptedEnvelope struct {
	Type string `json:"type"`
	V    int    `json:"v"`
	N    string `json:"n"`
	C    string `json:"c"`
}

func encryptSyncEvent(sess *roomSession, e syncEvent) ([]byte, error) {
	plaintext, err := json.Marshal(e)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, sess.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	ciphertext := sess.aead.Seal(nil, nonce, plaintext, []byte(sess.roomID))
	env := encryptedEnvelope{
		Type: "enc",
		V:    1,
		N:    base64.StdEncoding.EncodeToString(nonce),
		C:    base64.StdEncoding.EncodeToString(ciphertext),
	}
	return json.Marshal(env)
}

func decryptSyncEvent(sess *roomSession, env encryptedEnvelope) (syncEvent, error) {
	var e syncEvent
	if env.Type != "enc" || env.V != 1 {
		return e, errors.New("unsupported envelope")
	}
	nonce, err := base64.StdEncoding.DecodeString(env.N)
	if err != nil || len(nonce) != sess.aead.NonceSize() {
		return e, errors.New("invalid nonce")
	}
	ciphertext, err := base64.StdEncoding.DecodeString(env.C)
	if err != nil || len(ciphertext) == 0 {
		return e, errors.New("invalid ciphertext")
	}
	plaintext, err := sess.aead.Open(nil, nonce, ciphertext, []byte(sess.roomID))
	if err != nil {
		return e, err
	}
	if err := json.Unmarshal(plaintext, &e); err != nil {
		return e, err
	}
	return e, nil
}

var knockSasEmojis = [32]string{
	"🦊", "🍿", "🚀", "🌙", "🎧", "🐼", "🔥", "💎",
	"🌈", "🐙", "🎸", "🍓", "🦋", "⚡", "🌻", "🎯",
	"🐳", "🍩", "🎭", "👑", "🍀", "🧸", "🎈", "🛸",
	"🐯", "🍕", "⭐", "🌊", "🎨", "🍒", "🦄", "🔔",
}

var seatIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{8,64}$`)

func isValidSeatID(s string) bool {
	return seatIDPattern.MatchString(strings.TrimSpace(s))
}

func knockVerifyEmojis(roomID, seatID string) string {
	sum := sha256.Sum256([]byte("closeby:knock:v1:" + roomID + ":" + seatID))
	return knockSasEmojis[int(sum[0])%len(knockSasEmojis)] + " " +
		knockSasEmojis[int(sum[1])%len(knockSasEmojis)] + " " +
		knockSasEmojis[int(sum[2])%len(knockSasEmojis)]
}

func sendEncryptedKnock(sess *roomSession) error {
	if sess == nil {
		return errors.New("not connected")
	}
	ev := syncEvent{
		Type: "knock",
		SID:  sess.senderID,
		Seq:  sess.txSeq.Add(1),
		Text: sess.nickname,
	}
	encBytes, err := encryptSyncEvent(sess, ev)
	if err != nil {
		return err
	}
	packet, err := json.Marshal(struct {
		Type string          `json:"type"`
		Env  json.RawMessage `json:"env"`
	}{
		Type: "knock",
		Env:  json.RawMessage(encBytes),
	})
	if err != nil {
		return err
	}
	return sess.writeText(packet)
}

func sendHostDecision(sess *roomSession, admit bool, seatID string) error {
	if sess == nil || !sess.isHost {
		return errors.New("not host")
	}
	seat := strings.TrimSpace(seatID)
	if !isValidSeatID(seat) {
		return errors.New("invalid seat")
	}
	t := "decline"
	if admit {
		t = "admit"
	}
	payload, err := json.Marshal(map[string]string{"type": t, "seat": seat})
	if err != nil {
		return err
	}
	return sess.writeText(payload)
}

func resolveServerURL() (string, error) {
	raw := strings.TrimSpace(os.Getenv("CLOSEBY_SERVER_URL"))
	if raw == "" {
		return defaultServerURL, nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", errors.New("invalid CLOSEBY_SERVER_URL")
	}
	if u.Scheme == "wss" {
		return raw, nil
	}
	host := strings.ToLower(u.Hostname())
	if u.Scheme == "ws" && (host == "127.0.0.1" || host == "localhost" || host == "::1") {
		return raw, nil
	}
	return "", errors.New("CLOSEBY_SERVER_URL must use wss:// (or ws://localhost for local testing)")
}

// ── VLC (Embedded Theater HWND + Mode B Pop-Out + Auto-Duck) ──────────────────

type flexFloat float64

func (f *flexFloat) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		s = strings.TrimSpace(s[1 : len(s)-1])
		if s == "" {
			*f = 0
			return nil
		}
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return err
	}
	*f = flexFloat(v)
	return nil
}

type vlcStatus struct {
	Time        flexFloat `json:"time"`
	Length      flexFloat `json:"length"`
	Volume      flexFloat `json:"volume"`
	State       string    `json:"state"`
	Information struct {
		Category map[string]map[string]any `json:"category"`
	} `json:"information"`
}

type syncEvent struct {
	Type     string  `json:"type"`
	SID      string  `json:"sid,omitempty"`
	Seq      uint64  `json:"seq,omitempty"`
	Time     float64 `json:"time,omitempty"`
	State    string  `json:"state,omitempty"`
	Duration int     `json:"duration,omitempty"`
	Filename string  `json:"filename,omitempty"`
	Text     string  `json:"text,omitempty"`
	Payload  string  `json:"payload,omitempty"`
}

func buildICEServersJSON() string {
	servers := []map[string]any{
		{
			"urls": []string{
				"stun:stun.l.google.com:19302",
				"stun:stun1.l.google.com:19302",
				"stun:stun.cloudflare.com:3478",
			},
		},
	}
	if turnURL := strings.TrimSpace(os.Getenv("CLOSEBY_TURN_URL")); turnURL != "" {
		entry := map[string]any{"urls": turnURL}
		if u := strings.TrimSpace(os.Getenv("CLOSEBY_TURN_USER")); u != "" {
			entry["username"] = u
		}
		if p := os.Getenv("CLOSEBY_TURN_PASS"); p != "" {
			entry["credential"] = p
		}
		servers = append(servers, entry)
	}
	b, err := json.Marshal(servers)
	if err != nil {
		return `[{"urls":["stun:stun.l.google.com:19302"]}]`
	}
	return string(b)
}

func initEnvVLCConfig() {
	rawURL := strings.TrimSpace(os.Getenv("CLOSEBY_VLC_URL"))
	rawPass := os.Getenv("CLOSEBY_VLC_PASS")
	if rawURL == "" || rawPass == "" {
		return
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "http" {
		return
	}
	host := strings.ToLower(u.Hostname())
	if host != "127.0.0.1" && host != "localhost" {
		return
	}
	vlcMu.Lock()
	vlcBaseURL = rawURL
	vlcPlaylistURL = strings.Replace(rawURL, "status.json", "playlist.json", 1)
	vlcPass = rawPass
	vlcEmbeddedMode = false
	vlcMu.Unlock()
}

func currentVLCConfig() (string, string) {
	vlcMu.RLock()
	defer vlcMu.RUnlock()
	return vlcBaseURL, vlcPass
}

func getEmbeddedMode() bool {
	vlcMu.RLock()
	defer vlcMu.RUnlock()
	return vlcEmbeddedMode
}

func pickFreeLocalPort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	port := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()
	return port, nil
}

func findVLCExecutable() (string, error) {
	if envPath := strings.TrimSpace(os.Getenv("CLOSEBY_VLC_PATH")); envPath != "" {
		if info, err := os.Stat(envPath); err == nil && !info.IsDir() {
			return envPath, nil
		}
	}
	if p, err := exec.LookPath("vlc.exe"); err == nil {
		return p, nil
	}

	candidates := []string{
		filepath.Join(os.Getenv("ProgramFiles"), "VideoLAN", "VLC", "vlc.exe"),
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "VideoLAN", "VLC", "vlc.exe"),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "VideoLAN", "VLC", "vlc.exe"),
	}
	for _, c := range candidates {
		if c == "" {
			continue
		}
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c, nil
		}
	}

	regPaths := []string{
		`SOFTWARE\VideoLAN\VLC`,
		`SOFTWARE\WOW6432Node\VideoLAN\VLC`,
	}
	for _, rp := range regPaths {
		k, err := registry.OpenKey(registry.LOCAL_MACHINE, rp, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		if dir, _, err := k.GetStringValue("InstallDir"); err == nil && dir != "" {
			exe := filepath.Join(dir, "vlc.exe")
			if info, err := os.Stat(exe); err == nil && !info.IsDir() {
				_ = k.Close()
				return exe, nil
			}
		}
		if exe, _, err := k.GetStringValue(""); err == nil && exe != "" {
			if info, err := os.Stat(exe); err == nil && !info.IsDir() {
				_ = k.Close()
				return exe, nil
			}
		}
		_ = k.Close()
	}

	return "", errors.New("VLC desktop executable not found (install desktop VLC from videolan.org or Microsoft Store, not VLC UWP)")
}

func pathToFileURI(p string) string {
	if strings.Contains(p, "://") {
		return p
	}
	abs, err := filepath.Abs(p)
	if err == nil {
		p = abs
	}
	u := url.URL{
		Scheme: "file",
		Path:   "/" + filepath.ToSlash(p),
	}
	return u.String()
}

func fetchCurrentPlaylistURI() string {
	vlcMu.RLock()
	plURL := vlcPlaylistURL
	pass := vlcPass
	vlcMu.RUnlock()
	if plURL == "" || pass == "" {
		return ""
	}
	req, err := http.NewRequest("GET", plURL, nil)
	if err != nil {
		return ""
	}
	req.SetBasicAuth("", pass)
	resp, err := vlcHTTPClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxVLCBodyBytes))
	if err != nil {
		return ""
	}
	var root map[string]any
	if json.Unmarshal(body, &root) != nil {
		return ""
	}
	var fallbackURI string
	var walk func(node map[string]any) string
	walk = func(node map[string]any) string {
		if uri, ok := node["uri"].(string); ok && uri != "" {
			fallbackURI = uri
			if cur, _ := node["current"].(string); cur == "current" {
				return uri
			}
		}
		if children, ok := node["children"].([]any); ok {
			for _, child := range children {
				if cm, ok := child.(map[string]any); ok {
					if found := walk(cm); found != "" {
						return found
					}
				}
			}
		}
		return ""
	}
	if cur := walk(root); cur != "" {
		return cur
	}
	return fallbackURI
}

func stopManagedVLC() {
	vlcMu.Lock()
	c := vlcCmd
	vlcCmd = nil
	vlcManagedPID = 0
	vlcBaseURL = ""
	vlcPlaylistURL = ""
	vlcPass = ""
	vlcHasMedia = false
	vlcMu.Unlock()

	if c != nil && c.Process != nil {
		_ = c.Process.Kill()
	}
	refreshVlcHostVisibility()
}

func startManagedVLC(embedded bool, movieTarget string, subTarget string, startSec int, startPaused bool) {
	vlcPath, err := findVLCExecutable()
	if err != nil {
		evalUI(fmt.Sprintf("vlcLaunchNotice(false,%s)", jsStr(err.Error())))
		return
	}
	port, err := pickFreeLocalPort()
	if err != nil {
		evalUI(fmt.Sprintf("vlcLaunchNotice(false,%s)", jsStr("Could not allocate local port for VLC")))
		return
	}
	pass, err := randomFromAlphabet(32, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789")
	if err != nil {
		evalUI(fmt.Sprintf("vlcLaunchNotice(false,%s)", jsStr("Could not generate session password")))
		return
	}

	setIgnore()
	stopManagedVLC()

	if embedded && gVlcHostHWND == 0 {
		embedded = false
	}

	args := make([]string, 0, 16)
	if embedded {
		args = append(args,
			"-I", "dummy",
			"--dummy-quiet",
			"--embedded-video",
			"--no-video-deco",
			fmt.Sprintf("--drawable-hwnd=%d", gVlcHostHWND),
		)
	}
	args = append(args,
		"--no-one-instance",
		"--no-video-title-show",
		"--extraintf=http",
		"--http-host=127.0.0.1",
		fmt.Sprintf("--http-port=%d", port),
		"--http-password="+pass,
	)
	if startSec > 0 {
		args = append(args, fmt.Sprintf("--start-time=%d", startSec))
	}
	if subTarget != "" {
		args = append(args, "--sub-file="+subTarget)
	}
	if movieTarget != "" {
		args = append(args, movieTarget)
	}

	cmd := exec.Command(vlcPath, args...)
	if embedded {
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	}
	if err := cmd.Start(); err != nil {
		evalUI(fmt.Sprintf("vlcLaunchNotice(false,%s)", jsStr("Failed to start VLC: "+err.Error())))
		return
	}

	pid := cmd.Process.Pid
	baseURL := fmt.Sprintf("http://127.0.0.1:%d/requests/status.json", port)
	plURL := fmt.Sprintf("http://127.0.0.1:%d/requests/playlist.json", port)

	vlcMu.Lock()
	vlcBaseURL = baseURL
	vlcPlaylistURL = plURL
	vlcPass = pass
	vlcManagedPID = pid
	vlcCmd = cmd
	vlcEmbeddedMode = embedded
	if movieTarget != "" {
		vlcMoviePath = movieTarget
		vlcHasMedia = true
	}
	if subTarget != "" {
		vlcSubPath = subTarget
	}
	baseVol := vlcBaseVolume
	ducked := vlcDucked
	vlcMu.Unlock()

	evalUI(fmt.Sprintf("applyVlcModeUI(%t)", embedded))
	refreshVlcHostVisibility()

	modeLabel := "Embedded Theater VLC"
	if !embedded {
		modeLabel = "Pop-Out Safe VLC"
	}
	evalUI(fmt.Sprintf("vlcLaunchNotice(true,%s)", jsStr(fmt.Sprintf("%s ready on 127.0.0.1:%d", modeLabel, port))))

	go func(expectedPID int, targetVol int, isDuck bool, pauseAfterStart bool, seekTo int) {
		for i := 0; i < 18; i++ {
			time.Sleep(150 * time.Millisecond)
			vlcMu.RLock()
			same := vlcManagedPID == expectedPID
			vlcMu.RUnlock()
			if !same {
				return
			}
			s, err := getVLCStatus()
			if err != nil {
				continue
			}
			effVol := targetVol
			if isDuck {
				effVol = int(math.Round(float64(targetVol) * 0.32))
			}
			vlcCommand(fmt.Sprintf("command=volume&val=%d", effVol))
			if pauseAfterStart && (s.State == "playing" || i >= 8) {
				setIgnore()
				if seekTo > 0 {
					vlcCommand(fmt.Sprintf("command=seek&val=%d", seekTo))
					time.Sleep(80 * time.Millisecond)
				}
				if st, sErr := getVLCStatus(); sErr == nil && st.State == "playing" {
					vlcCommand("command=pl_pause")
				}
				return
			}
			if !pauseAfterStart {
				return
			}
		}
	}(pid, baseVol, ducked, movieTarget != "" && startPaused, startSec)

	go func(expectedPID int, c *exec.Cmd) {
		_ = c.Wait()
		vlcMu.Lock()
		changed := false
		if vlcManagedPID == expectedPID {
			vlcBaseURL = ""
			vlcPlaylistURL = ""
			vlcPass = ""
			vlcManagedPID = 0
			vlcCmd = nil
			vlcHasMedia = false
			changed = true
		}
		vlcMu.Unlock()
		if changed {
			refreshVlcHostVisibility()
		}
	}(pid, cmd)
}

func launchSafeVLC() {
	if base, _ := currentVLCConfig(); base != "" {
		if _, err := getVLCStatus(); err == nil {
			evalUI("vlcLaunchNotice(true,'Safe VLC is already active.')")
			return
		}
	}
	vlcMu.RLock()
	emb := vlcEmbeddedMode
	movie := vlcMoviePath
	sub := vlcSubPath
	vlcMu.RUnlock()
	startManagedVLC(emb, movie, sub, 0, false)
}

func switchVLCMode(embedded bool) {
	vlcMu.RLock()
	curEmb := vlcEmbeddedMode
	curPID := vlcManagedPID
	movie := vlcMoviePath
	sub := vlcSubPath
	lastT := vlcLastTime
	lastSt := vlcLastState
	vlcMu.RUnlock()

	if curPID == 0 {
		vlcMu.Lock()
		vlcEmbeddedMode = embedded
		vlcMu.Unlock()
		evalUI(fmt.Sprintf("applyVlcModeUI(%t)", embedded))
		refreshVlcHostVisibility()
		if !embedded || movie != "" {
			startManagedVLC(embedded, movie, sub, int(math.Round(lastT)), lastSt == "paused")
		}
		return
	}

	if curEmb == embedded {
		evalUI(fmt.Sprintf("applyVlcModeUI(%t)", embedded))
		refreshVlcHostVisibility()
		return
	}

	if s, err := getVLCStatus(); err == nil {
		lastT = float64(s.Time)
		lastSt = s.State
	}
	if movie == "" {
		if uri := fetchCurrentPlaylistURI(); uri != "" {
			movie = uri
		}
	}

	startManagedVLC(embedded, movie, sub, int(math.Round(lastT)), lastSt == "paused")
}

func showOpenDialog(hwnd uintptr, title string, filterPairs []string) (string, bool) {
	var filterUTF16 []uint16
	for _, s := range filterPairs {
		u, err := windows.UTF16FromString(s)
		if err != nil {
			continue
		}
		filterUTF16 = append(filterUTF16, u...)
	}
	filterUTF16 = append(filterUTF16, 0)

	fileBuf := make([]uint16, 4096)
	titlePtr, _ := windows.UTF16PtrFromString(title)

	var ofn openFileNameW
	ofn.LStructSize = uint32(unsafe.Sizeof(ofn))
	ofn.HwndOwner = hwnd
	ofn.LpstrFilter = &filterUTF16[0]
	ofn.NFilterIndex = 1
	ofn.LpstrFile = &fileBuf[0]
	ofn.NMaxFile = uint32(len(fileBuf))
	ofn.LpstrTitle = titlePtr
	ofn.Flags = ofnExplorer | ofnFileMustExist | ofnPathMustExist | ofnNoChangeDir

	ret, _, _ := getOpenFileName.Call(uintptr(unsafe.Pointer(&ofn)))
	if ret == 0 {
		return "", false
	}
	return windows.UTF16ToString(fileBuf), true
}

var allowedXferExts = map[string]bool{
	".mkv": true, ".mp4": true, ".mov": true, ".m4v": true, ".webm": true, ".avi": true, ".ts": true,
	".srt": true, ".ass": true, ".ssa": true, ".vtt": true, ".sub": true,
}

func sanitizeTransferFilename(raw string) (string, bool) {
	trimmed := strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	if idx := strings.LastIndex(trimmed, "/"); idx >= 0 {
		trimmed = trimmed[idx+1:]
	}
	var b strings.Builder
	for _, r := range trimmed {
		if r < 32 || strings.ContainsRune("<>:\"|?*", r) {
			b.WriteRune('_')
		} else {
			b.WriteRune(r)
		}
	}
	clean := strings.TrimSpace(b.String())
	ext := strings.ToLower(filepath.Ext(clean))
	if clean == "" || !allowedXferExts[ext] {
		return "", false
	}
	stem := strings.ToUpper(strings.TrimSuffix(clean, filepath.Ext(clean)))
	switch stem {
	case "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9", "LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		clean = "file_" + clean
	}
	return trimRunes(clean, 120), true
}

func showSaveDialog(hwnd uintptr, title, defaultName string) (string, bool) {
	filterPairs := []string{
		"Video & Subtitle Files (*.mkv;*.mp4;*.mov;*.webm;*.avi;*.srt;*.vtt;*.ass)",
		"*.mkv;*.mp4;*.mov;*.m4v;*.webm;*.avi;*.ts;*.srt;*.ass;*.ssa;*.vtt;*.sub",
		"All Files (*.*)",
		"*.*",
	}
	var filterUTF16 []uint16
	for _, s := range filterPairs {
		if u, err := windows.UTF16FromString(s); err == nil {
			filterUTF16 = append(filterUTF16, u...)
		}
	}
	filterUTF16 = append(filterUTF16, 0)
	fileBuf := make([]uint16, 4096)
	if defU16, err := windows.UTF16FromString(defaultName); err == nil && len(defU16) < len(fileBuf) {
		copy(fileBuf, defU16)
	}
	titlePtr, _ := windows.UTF16PtrFromString(title)
	var ofn openFileNameW
	ofn.LStructSize = uint32(unsafe.Sizeof(ofn))
	ofn.HwndOwner = hwnd
	ofn.LpstrFilter = &filterUTF16[0]
	ofn.NFilterIndex = 1
	ofn.LpstrFile = &fileBuf[0]
	ofn.NMaxFile = uint32(len(fileBuf))
	ofn.LpstrTitle = titlePtr
	ofn.Flags = ofnExplorer | ofnPathMustExist | ofnNoChangeDir | ofnOverwritePrompt
	ret, _, _ := getSaveFileName.Call(uintptr(unsafe.Pointer(&ofn)))
	if ret == 0 {
		return "", false
	}
	return windows.UTF16ToString(fileBuf), true
}

func beginSaveTransfer(xferID, rawName string, totalSize int64) {
	emit := func(m map[string]any) {
		b, _ := json.Marshal(m)
		evalUI(fmt.Sprintf("window.onGoXferBeginResult && window.onGoXferBeginResult(%s)", jsStr(string(b))))
	}
	safeName, ok := sanitizeTransferFilename(rawName)
	if xferID == "" || totalSize <= 0 || !ok {
		emit(map[string]any{"id": xferID, "ok": false, "error": "unsupported file type"})
		return
	}
	chosen, ok := showSaveDialog(gHWND, "Save Incoming Encrypted Media — CloseBy", safeName)
	if !ok || chosen == "" {
		emit(map[string]any{"id": xferID, "ok": false, "cancelled": true})
		return
	}
	if filepath.Ext(chosen) == "" {
		chosen += filepath.Ext(safeName)
	}
	partPath := chosen + ".part"
	var resumeOffset int64
	var f *os.File
	var err error
	if st, sErr := os.Stat(partPath); sErr == nil && st.Size() > 0 && st.Size() < totalSize {
		f, err = os.OpenFile(partPath, os.O_WRONLY|os.O_APPEND, 0600)
		if err == nil {
			resumeOffset = st.Size()
		}
	}
	if f == nil {
		f, err = os.OpenFile(partPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
		resumeOffset = 0
	}
	if err != nil {
		emit(map[string]any{"id": xferID, "ok": false, "error": err.Error()})
		return
	}
	xferMu.Lock()
	if prev := activeRxMap[xferID]; prev != nil {
		prev.mu.Lock()
		if prev.file != nil {
			_ = prev.file.Close()
			prev.file = nil
		}
		prev.mu.Unlock()
	}
	activeRxMap[xferID] = &goRxTransfer{
		id:        xferID,
		finalPath: chosen,
		partPath:  partPath,
		totalSize: totalSize,
		written:   resumeOffset,
		file:      f,
	}
	xferMu.Unlock()
	emit(map[string]any{"id": xferID, "ok": true, "offset": resumeOffset, "path": chosen})
}

func isLocalTokenMatch(candidate string) bool {
	if gLocalAPIToken == "" || len(candidate) != len(gLocalAPIToken) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(candidate), []byte(gLocalAPIToken)) == 1
}

func isLocalReqAuthed(r *http.Request) bool {
	if isLocalTokenMatch(r.Header.Get("X-CloseBy-Token")) {
		return true
	}
	if ck, err := r.Cookie("closeby_auth"); err == nil && isLocalTokenMatch(ck.Value) {
		return true
	}
	return false
}

func isAllowedLocalOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	return gBridgeOrigin != "" && origin == gBridgeOrigin
}

func handleXferChunkHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || !isLocalReqAuthed(r) || !isAllowedLocalOrigin(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	id := r.URL.Query().Get("id")
	xferMu.Lock()
	rx := activeRxMap[id]
	xferMu.Unlock()
	if rx == nil {
		http.Error(w, "unknown transfer", http.StatusNotFound)
		return
	}
	chunk, err := io.ReadAll(io.LimitReader(r.Body, 2*1024*1024+1))
	if err != nil || len(chunk) > 2*1024*1024 {
		http.Error(w, "bad chunk", http.StatusBadRequest)
		return
	}
	rx.mu.Lock()
	defer rx.mu.Unlock()
	if rx.file == nil || rx.written+int64(len(chunk)) > rx.totalSize {
		http.Error(w, "quota exceeded", http.StatusBadRequest)
		return
	}
	if _, wErr := rx.file.Write(chunk); wErr != nil {
		http.Error(w, "disk write failed", http.StatusInternalServerError)
		return
	}
	rx.written += int64(len(chunk))
	w.WriteHeader(http.StatusOK)
}

func finishSaveTransfer(xferID string, commit bool) string {
	xferMu.Lock()
	rx := activeRxMap[xferID]
	delete(activeRxMap, xferID)
	xferMu.Unlock()
	if rx == nil {
		return "{\"ok\":false}"
	}
	rx.mu.Lock()
	defer rx.mu.Unlock()
	if rx.file != nil {
		_ = rx.file.Sync()
		_ = rx.file.Close()
		rx.file = nil
	}
	if !commit {
		return "{\"ok\":true}"
	}
	if rx.written != rx.totalSize {
		return "{\"ok\":false,\"error\":\"incomplete file\"}"
	}
	_ = os.Remove(rx.finalPath)
	if err := os.Rename(rx.partPath, rx.finalPath); err != nil {
		b, _ := json.Marshal(map[string]any{"ok": false, "error": err.Error()})
		return string(b)
	}
	b, _ := json.Marshal(map[string]any{"ok": true, "path": rx.finalPath})
	return string(b)
}

func closeAllRxTransfers() {
	xferMu.Lock()
	list := make([]*goRxTransfer, 0, len(activeRxMap))
	for k, rx := range activeRxMap {
		list = append(list, rx)
		delete(activeRxMap, k)
	}
	xferMu.Unlock()
	for _, rx := range list {
		rx.mu.Lock()
		if rx.file != nil {
			_ = rx.file.Close()
			rx.file = nil
		}
		rx.mu.Unlock()
	}
}

func loadMovieFile(chosen string) {
	if chosen == "" {
		return
	}
	vlcMu.Lock()
	vlcMoviePath = chosen
	vlcSubPath = ""
	vlcHasMedia = true
	emb := vlcEmbeddedMode
	pid := vlcManagedPID
	vlcMu.Unlock()

	refreshVlcHostVisibility()

	vpMu.Lock()
	inRoomStage := lastVpDomVis
	vpMu.Unlock()

	if pid != 0 {
		if _, err := getVLCStatus(); err == nil {
			fileURI := pathToFileURI(chosen)
			vlcCommand("command=pl_empty")
			time.Sleep(50 * time.Millisecond)
			if !inRoomStage && emb {
				vlcCommand("command=in_enqueue&input=" + url.QueryEscape(fileURI))
				evalUI(fmt.Sprintf("vlcLaunchNotice(true,%s)", jsStr("Preloaded "+filepath.Base(chosen)+" (ready for room)")))
			} else {
				vlcCommand("command=in_play&input=" + url.QueryEscape(fileURI))
				evalUI(fmt.Sprintf("vlcLaunchNotice(true,%s)", jsStr("Loaded "+filepath.Base(chosen))))
			}
			return
		}
	}

	startManagedVLC(emb, chosen, "", 0, !inRoomStage && emb)
}

func loadSubtitleFile(chosen string) {
	if chosen == "" {
		return
	}
	vlcMu.Lock()
	vlcSubPath = chosen
	pid := vlcManagedPID
	vlcMu.Unlock()

	if pid == 0 {
		evalUI("vlcLaunchNotice(true,'Subtitle queued — open a movie file next.')")
		return
	}
	subURI := pathToFileURI(chosen)
	vlcCommand("command=addsubtitle&val=" + url.QueryEscape(subURI))
	evalUI(fmt.Sprintf("vlcLaunchNotice(true,%s)", jsStr("Added subtitle: "+filepath.Base(chosen))))
}

func loadDroppedFile(path string) {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return
	}
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".srt", ".ass", ".ssa", ".vtt", ".sub":
		loadSubtitleFile(path)
		evalUI(fmt.Sprintf("syncNotice(true,%s)", jsStr("Loaded subtitle: "+filepath.Base(path))))
	case ".mkv", ".mp4", ".avi", ".webm", ".mov", ".m4v", ".ts", ".wmv", ".flv", ".mpg", ".mpeg", ".ogm", ".3gp":
		evalUI("switchStageMode('cinema', true)")
		loadMovieFile(path)
		evalUI(fmt.Sprintf("syncNotice(true,%s)", jsStr("Loaded movie: "+filepath.Base(path))))
	}
}

func handleDropFiles(hDrop uintptr) {
	defer dragFinish.Call(hDrop)
	count, _, _ := dragQueryFile.Call(hDrop, ^uintptr(0), 0, 0)
	if count == 0 {
		return
	}
	buf := make([]uint16, 4096)
	copied, _, _ := dragQueryFile.Call(hDrop, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if copied == 0 {
		return
	}
	dropped := windows.UTF16ToString(buf[:copied])
	if dropped != "" {
		go loadDroppedFile(dropped)
	}
}

func pickAndLoadMovie() {
	chosen, ok := showOpenDialog(
		gHWND,
		"Select Local Video File — CloseBy",
		[]string{
			"Video Files (*.mkv;*.mp4;*.avi;*.webm;*.mov;*.m4v;*.ts;*.wmv)",
			"*.mkv;*.mp4;*.avi;*.webm;*.mov;*.m4v;*.ts;*.wmv;*.flv;*.mpg;*.mpeg",
			"All Files (*.*)",
			"*.*",
		},
	)
	if !ok || chosen == "" {
		return
	}
	loadMovieFile(chosen)
}

func pickAndLoadSubtitle() {
	chosen, ok := showOpenDialog(
		gHWND,
		"Select Subtitle File — CloseBy",
		[]string{
			"Subtitle Files (*.srt;*.ass;*.ssa;*.vtt;*.sub)",
			"*.srt;*.ass;*.ssa;*.vtt;*.sub",
			"All Files (*.*)",
			"*.*",
		},
	)
	if !ok || chosen == "" {
		return
	}
	loadSubtitleFile(chosen)
}

func setVlcSubDelay(sec float64) {
	if math.IsNaN(sec) || math.IsInf(sec, 0) {
		sec = 0
	}
	if sec < -15.0 {
		sec = -15.0
	}
	if sec > 15.0 {
		sec = 15.0
	}
	vlcCommand(fmt.Sprintf("command=subdelay&val=%.2f", sec))
}

func pauseVLCIfPlaying() {
	s, err := getVLCStatus()
	if err == nil && s.State == "playing" {
		vlcCommand("command=pl_pause")
	}
}

func setUserVlcVolume(pct int) {
	if pct < 0 {
		pct = 0
	}
	if pct > 125 {
		pct = 125
	}
	rawVol := int(math.Round(float64(pct) * 256.0 / 100.0))

	vlcMu.Lock()
	vlcBaseVolume = rawVol
	ducked := vlcDucked
	vlcMu.Unlock()

	eff := rawVol
	if ducked {
		eff = int(math.Round(float64(rawVol) * 0.32))
	}
	vlcCommand(fmt.Sprintf("command=volume&val=%d", eff))
}

func setVlcDuckState(ducked bool) {
	vlcMu.Lock()
	if vlcDucked == ducked {
		vlcMu.Unlock()
		return
	}
	vlcDucked = ducked
	baseVol := vlcBaseVolume
	vlcMu.Unlock()

	eff := baseVol
	if ducked {
		eff = int(math.Round(float64(baseVol) * 0.32))
	}
	vlcCommand(fmt.Sprintf("command=volume&val=%d", eff))
	evalUI(fmt.Sprintf("applyDuckUI(%t)", ducked))
}

func extractVlcTracks(s *vlcStatus) ([]vlcTrackItem, []vlcTrackItem) {
	audioOut := make([]vlcTrackItem, 0)
	subOut := make([]vlcTrackItem, 0)
	if s == nil || s.Information.Category == nil {
		return audioOut, subOut
	}
	for name, info := range s.Information.Category {
		if !strings.HasPrefix(name, "Stream ") || info == nil {
			continue
		}
		numStr := strings.TrimSpace(strings.TrimPrefix(name, "Stream "))
		idx, err := strconv.Atoi(numStr)
		if err != nil {
			continue
		}
		streamType, _ := info["Type"].(string)
		lang, _ := info["Language"].(string)
		desc, _ := info["Description"].(string)
		codec, _ := info["Codec"].(string)

		labelParts := []string{fmt.Sprintf("#%d", idx)}
		if lang != "" {
			labelParts = append(labelParts, lang)
		}
		if desc != "" {
			labelParts = append(labelParts, desc)
		} else if codec != "" {
			labelParts = append(labelParts, codec)
		}
		label := strings.Join(labelParts, " · ")

		switch streamType {
		case "Audio":
			audioOut = append(audioOut, vlcTrackItem{ID: idx, Label: label})
		case "Subtitle":
			subOut = append(subOut, vlcTrackItem{ID: idx, Label: label})
		}
	}
	sort.Slice(audioOut, func(i, j int) bool { return audioOut[i].ID < audioOut[j].ID })
	sort.Slice(subOut, func(i, j int) bool { return subOut[i].ID < subOut[j].ID })
	return audioOut, subOut
}

func legacyVLCRCPath() string {
	appData := os.Getenv("APPDATA")
	if appData == "" {
		return ""
	}
	return filepath.Join(appData, "vlc", "vlcrc")
}

func hasLegacyVLCRC() bool {
	p := legacyVLCRCPath()
	if p == "" {
		return false
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return false
	}
	return regexp.MustCompile(`(?m)^http-password=togetherly\s*$`).Match(data)
}

func cleanLegacyVLCRC() error {
	p := legacyVLCRCPath()
	if p == "" {
		return errors.New("APPDATA not found")
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	content := string(data)
	passRe := regexp.MustCompile(`(?m)^http-password=togetherly\r?\n?`)
	content = passRe.ReplaceAllString(content, "")

	extraRe := regexp.MustCompile(`(?m)^extraintf=(.*)$`)
	content = extraRe.ReplaceAllStringFunc(content, func(match string) string {
		val := strings.TrimSpace(strings.TrimPrefix(match, "extraintf="))
		parts := strings.Split(val, ":")
		kept := make([]string, 0, len(parts))
		for _, part := range parts {
			if strings.TrimSpace(part) != "" && strings.TrimSpace(part) != "http" {
				kept = append(kept, part)
			}
		}
		if len(kept) == 0 {
			return "#extraintf="
		}
		return "extraintf=" + strings.Join(kept, ":")
	})
	return os.WriteFile(p, []byte(content), 0600)
}

func getVLCStatus() (*vlcStatus, error) {
	base, pass := currentVLCConfig()
	if base == "" || pass == "" {
		return nil, errVLCNotStarted
	}
	req, err := http.NewRequest("GET", base, nil)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth("", pass)
	resp, err := vlcHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("VLC HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxVLCBodyBytes))
	if err != nil {
		return nil, err
	}
	var s vlcStatus
	return &s, json.Unmarshal(body, &s)
}

func mediaFilename(s *vlcStatus) string {
	if s == nil || s.Information.Category == nil {
		return ""
	}
	if meta, ok := s.Information.Category["meta"]; ok {
		if filename, ok := meta["filename"].(string); ok && filename != "" {
			return filepath.Base(filename)
		}
		if title, ok := meta["title"].(string); ok && title != "" {
			return title
		}
	}
	return ""
}

func vlcCommand(cmd string) {
	base, pass := currentVLCConfig()
	if base == "" || pass == "" {
		return
	}
	req, err := http.NewRequest("GET", base+"?"+cmd, nil)
	if err != nil {
		return
	}
	req.SetBasicAuth("", pass)
	resp, err := vlcHTTPClient.Do(req)
	if err != nil {
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()
}

func writeSyncEvent(sess *roomSession, e syncEvent) error {
	if sess == nil || !sess.admitted.Load() {
		return errors.New("not connected")
	}
	e.SID = sess.senderID
	e.Seq = sess.txSeq.Add(1)
	payload, err := encryptSyncEvent(sess, e)
	if err != nil {
		return err
	}
	return sess.writeText(payload)
}

func sendLocalStatus(sess *roomSession) {
	s, err := getVLCStatus()
	if err != nil {
		return
	}
	fname := ""
	if getShareFilename() {
		fname = mediaFilename(s)
	}
	_ = writeSyncEvent(sess, syncEvent{
		Type:     "status",
		Time:     clampMediaTime(float64(s.Time) - getSyncOffset()),
		State:    s.State,
		Duration: int(math.Round(float64(s.Length))),
		Filename: fname,
	})
}

func trimRunes(s string, max int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) > max {
		return string(r[:max])
	}
	return s
}

func sendCurrentPlayback(sess *roomSession) {
	s, err := getVLCStatus()
	if err != nil {
		_ = writeSyncEvent(sess, syncEvent{
			Type: "sync_unavailable",
			Text: "Partner's Safe VLC is not open yet.",
		})
		return
	}
	if s.Length <= 0 && s.State == "stopped" {
		_ = writeSyncEvent(sess, syncEvent{
			Type: "sync_unavailable",
			Text: "Partner has Safe VLC open, but no video is loaded yet.",
		})
		return
	}
	t := "pause"
	if s.State == "playing" {
		t = "play"
	}
	_ = writeSyncEvent(sess, syncEvent{Type: t, Time: clampMediaTime(float64(s.Time) - getSyncOffset())})
}

func toggleLocalPlayPause() {
	s, err := getVLCStatus()
	if err != nil {
		evalUI("syncNotice(false,'Open a movie file first to start playback.')")
		return
	}
	if s.Length <= 0 && s.State == "stopped" {
		vlcMu.RLock()
		hasFile := vlcMoviePath != ""
		vlcMu.RUnlock()
		if !hasFile {
			evalUI("syncNotice(false,'Click Open Movie to load a video file first.')")
			return
		}
		vlcCommand("command=pl_play")
		return
	}
	vlcCommand("command=pl_pause")
}

func seekLocalAndSync(targetSec float64) {
	sec := int(math.Round(clampMediaTime(targetSec)))
	s, err := getVLCStatus()
	if err != nil {
		evalUI("syncNotice(false,'Open a movie file before seeking.')")
		return
	}
	setIgnore()
	if s.State == "stopped" {
		vlcCommand("command=pl_play")
		time.Sleep(150 * time.Millisecond)
		vlcCommand(fmt.Sprintf("command=seek&val=%d", sec))
		time.Sleep(80 * time.Millisecond)
		vlcCommand("command=pl_pause")
	} else {
		vlcCommand(fmt.Sprintf("command=seek&val=%d", sec))
	}
	setIgnore()

	if sess := currentSession(); sess != nil {
		roomSec := clampMediaTime(float64(sec) - getSyncOffset())
		ev := syncEvent{Type: "seek", Time: roomSec}
		if err := writeSyncEvent(sess, ev); err == nil {
			evalUI(fmt.Sprintf("syncEvent('sent','seek',%s)", jsStr(fmtTime(float64(sec)))))
		} else {
			sess.setPendingPlayback(ev)
		}
	}
}

func clampMediaTime(t float64) float64 {
	if math.IsNaN(t) || math.IsInf(t, 0) || t < 0 {
		return 0
	}
	if t > maxMediaSeconds {
		return maxMediaSeconds
	}
	return t
}

func applyEvent(e syncEvent) {
	sec := int(math.Round(clampMediaTime(e.Time + getSyncOffset())))
	setIgnore()
	defer setIgnore()

	cur, curErr := getVLCStatus()
	wasStopped := curErr == nil && cur.State == "stopped"

	switch e.Type {
	case "seek":
		if wasStopped {
			vlcCommand("command=pl_play")
			time.Sleep(160 * time.Millisecond)
			vlcCommand(fmt.Sprintf("command=seek&val=%d", sec))
			time.Sleep(90 * time.Millisecond)
			vlcCommand("command=pl_pause")
		} else {
			vlcCommand(fmt.Sprintf("command=seek&val=%d", sec))
		}
	case "pause":
		if wasStopped {
			vlcCommand("command=pl_play")
			time.Sleep(160 * time.Millisecond)
		}
		vlcCommand(fmt.Sprintf("command=seek&val=%d", sec))
		time.Sleep(90 * time.Millisecond)
		if s, err := getVLCStatus(); err == nil && s.State == "playing" {
			vlcCommand("command=pl_pause")
		}
	case "play":
		if wasStopped {
			vlcCommand("command=pl_play")
			time.Sleep(160 * time.Millisecond)
		}
		vlcCommand(fmt.Sprintf("command=seek&val=%d", sec))
		time.Sleep(90 * time.Millisecond)
		if s, err := getVLCStatus(); err == nil && s.State != "playing" {
			vlcCommand("command=pl_pause")
		}
	default:
		return
	}
	evalUI(fmt.Sprintf("syncEvent('recv',%s,%s)", jsStr(e.Type), jsStr(fmtTime(float64(sec)))))
}

func watchVLC() {
	lastTracksSig := ""
	for {
		if s, err := getVLCStatus(); err == nil {
			fname := mediaFilename(s)
			dur := int(math.Round(float64(s.Length)))
			curSec := float64(s.Time)
			hasMediaNow := dur > 0 || fname != "" || s.State == "playing" || s.State == "paused"

			vlcMu.Lock()
			vlcLastTime = curSec
			vlcLastState = s.State
			prevHasMedia := vlcHasMedia
			if hasMediaNow {
				vlcHasMedia = true
			}
			emb := vlcEmbeddedMode
			baseVol := vlcBaseVolume
			ducked := vlcDucked
			needLookupURI := !emb && hasMediaNow && vlcMoviePath == ""
			vlcMu.Unlock()

			if prevHasMedia != hasMediaNow {
				refreshVlcHostVisibility()
			}
			if needLookupURI {
				if uri := fetchCurrentPlaylistURI(); uri != "" {
					vlcMu.Lock()
					if vlcMoviePath == "" {
						vlcMoviePath = uri
					}
					vlcMu.Unlock()
				}
			}

			volPct := int(math.Round(float64(baseVol) * 100.0 / 256.0))
			aTracks, sTracks := extractVlcTracks(s)
			aJSON, _ := json.Marshal(aTracks)
			sJSON, _ := json.Marshal(sTracks)
			sig := string(aJSON) + "|" + string(sJSON)
			if sig != lastTracksSig {
				lastTracksSig = sig
				evalUI(fmt.Sprintf("updateMediaTracks(%s,%s)", string(aJSON), string(sJSON)))
			}

			label := "Embedded VLC ready"
			if !emb {
				label = "Pop-Out VLC ready"
			}
			evalUI(fmt.Sprintf(
				"localVlcStatus(true,%s,%s,%d,%.1f,%s,%s,%d,%t,%t)",
				jsStr(label),
				jsStr(fname),
				dur,
				curSec,
				jsStr(fmtTime(curSec)),
				jsStr(s.State),
				volPct,
				ducked,
				emb,
			))
			time.Sleep(1 * time.Second)
			continue
		}

		base, _ := currentVLCConfig()
		emb := getEmbeddedMode()
		if base == "" {
			evalUI(fmt.Sprintf("localVlcStatus(false,'Open a movie to start', '', 0, 0, '0:00:00', '', 100, false, %t)", emb))
		} else {
			evalUI(fmt.Sprintf("localVlcStatus(false,'Starting Safe VLC...', '', 0, 0, '0:00:00', '', 100, false, %t)", emb))
		}
		time.Sleep(1200 * time.Millisecond)
	}
}

// ── Sync (E2EE Over Relay, Auto-Reconnect, Keepalive, Leak-Free) ──────────────

func sleepOrStop(stopCh <-chan struct{}, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-stopCh:
		return false
	case <-t.C:
		return true
	}
}

func runVLCPollLoop(sess *roomSession) {
	var lastState string
	var lastTime float64
	var lastTick time.Time
	lastStatusSent := time.Time{}

	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-sess.stopCh:
			return
		case <-ticker.C:
		}

		if !sess.admitted.Load() {
			continue
		}
		s, err := getVLCStatus()
		if err != nil {
			continue
		}
		now := time.Now()
		cur := float64(s.Time)

		if lastState == "" {
			lastState, lastTime, lastTick = s.State, cur, now
			sendLocalStatus(sess)
			lastStatusSent = now
			continue
		}
		if isIgnoring() {
			lastState, lastTime, lastTick = s.State, cur, now
			continue
		}

		elapsed := now.Sub(lastTick).Seconds()
		expected := lastTime
		if lastState == "playing" {
			expected += elapsed
		}
		drift := math.Abs(cur - expected)

		var event *syncEvent
		switch {
		case s.State != lastState:
			t := "play"
			if s.State == "paused" || s.State == "stopped" {
				t = "pause"
			}
			event = &syncEvent{Type: t, Time: clampMediaTime(cur - getSyncOffset())}
		case drift > seekThreshold:
			event = &syncEvent{Type: "seek", Time: clampMediaTime(cur - getSyncOffset())}
		}

		if event != nil {
			if err := writeSyncEvent(sess, *event); err == nil {
				evalUI(fmt.Sprintf("syncEvent('sent',%s,%s)", jsStr(event.Type), jsStr(fmtTime(cur))))
			} else {
				sess.setPendingPlayback(*event)
			}
		}
		if now.Sub(lastStatusSent) > 5*time.Second {
			sendLocalStatus(sess)
			lastStatusSent = now
		}

		lastState, lastTime, lastTick = s.State, cur, now
	}
}

func runPingLoop(sess *roomSession) {
	ticker := time.NewTicker(wsPingInterval)
	defer ticker.Stop()

	for {
		select {
		case <-sess.stopCh:
			return
		case <-ticker.C:
		}
		sess.connMu.Lock()
		c := sess.conn
		sess.connMu.Unlock()
		if c == nil {
			continue
		}
		if err := sess.writePing(); err != nil {
			sess.clearConn(c)
			continue
		}
		if err := sess.writeText([]byte("{\"type\":\"ka\"}")); err != nil {
			sess.clearConn(c)
		}
	}
}

func isAllowedCamDataURL(s string) bool {
	if len(s) == 0 || len(s) > maxCamFrameChars {
		return false
	}
	return strings.HasPrefix(s, "data:image/webp;base64,") || strings.HasPrefix(s, "data:image/jpeg;base64,")
}

func connectAndSync(rawCode string, isHost bool, fromCache bool, savedSeatID string, rawNickname string) {
	normKey, err := normalizeRoomKey(rawCode)
	if err != nil {
		evalUI(fmt.Sprintf("showJoinError(%s)", jsStr(err.Error())))
		return
	}
	displayCode := formatRoomKey(normKey)

	roomID, aead, err := deriveRoomSecrets(normKey)
	if err != nil {
		evalUI(fmt.Sprintf("showError(%s)", jsStr("Failed to initialize room encryption")))
		return
	}

	sidBytes := make([]byte, 16)
	if _, err := rand.Read(sidBytes); err != nil {
		evalUI(fmt.Sprintf("showError(%s)", jsStr("Failed to initialize session nonce")))
		return
	}
	senderID := hex.EncodeToString(sidBytes[:8])
	seatID := strings.TrimSpace(savedSeatID)
	if !isValidSeatID(seatID) {
		seatID = hex.EncodeToString(sidBytes[8:])
	}
	nickname := trimRunes(rawNickname, 32)

	relayURL, err := resolveServerURL()
	if err != nil {
		evalUI(fmt.Sprintf("showError(%s)", jsStr(err.Error())))
		return
	}

	sess := &roomSession{
		roomKey:  normKey,
		display:  displayCode,
		isHost:   isHost,
		roomID:   roomID,
		senderID: senderID,
		seatID:   seatID,
		nickname: nickname,
		aead:     aead,
		stopCh:   make(chan struct{}),
		wakeCh:   make(chan struct{}, 1),
	}
	swapSession(sess)

	enteredRoomUI := false
	if isHost {
		evalUI(fmt.Sprintf("roomCreated(%s,%s,%s)", jsStr(displayCode), jsStr(senderID), jsStr(seatID)))
		enteredRoomUI = true
	} else if !fromCache {
		evalUI(fmt.Sprintf("joinWaitingState(true,%s,%s)", jsStr("☁️ Connecting to encrypted relay..."), jsStr(knockVerifyEmojis(roomID, seatID))))
	}

	go runVLCPollLoop(sess)
	go runPingLoop(sess)

	dialer := websocket.Dialer{
		Proxy:            http.ProxyFromEnvironment,
		HandshakeTimeout: wsHandshakeTimeout,
	}

	var cmdTimestamps []time.Time
	var chatTimestamps []time.Time
	var mediaTimestamps []time.Time
	var gameTimestamps []time.Time
	backoff := 2 * time.Second
	attempt := 0
	hadAdmittedOnce := false

	for !sess.isStopped() {
		for sess.standby.Load() {
			select {
			case <-sess.stopCh:
				return
			case <-sess.wakeCh:
			case <-time.After(400 * time.Millisecond):
			}
		}
		attempt++
		if enteredRoomUI {
			if attempt == 1 {
				evalUI("reconnectingStatus('☁️ Waking relay (1s)...','Free relay servers can take ~25-40s to wake on first connection.')")
			} else {
				evalUI(fmt.Sprintf(
					"reconnectingStatus(%s,%s)",
					jsStr(fmt.Sprintf("Reconnecting automatically (attempt %d)...", attempt)),
					jsStr("Waiting for Wi-Fi or relay server. You will rejoin the same encrypted room automatically."),
				))
			}
		} else if !fromCache {
			evalUI(fmt.Sprintf("joinWaitingState(true,%s,%s)", jsStr(fmt.Sprintf("☁️ Waking relay (attempt %d)...", attempt)), jsStr(knockVerifyEmojis(roomID, seatID))))
		}

		wakeDone := make(chan struct{})
		if attempt == 1 {
			go func(start time.Time, inRoom bool) {
				tk := time.NewTicker(1 * time.Second)
				defer tk.Stop()
				for {
					select {
					case <-wakeDone:
						return
					case <-sess.stopCh:
						return
					case <-tk.C:
						elapsed := int(time.Since(start).Seconds())
						if inRoom {
							evalUI(fmt.Sprintf("reconnectingStatus(%s,'Free relay servers can take ~25-40s to wake.')", jsStr(fmt.Sprintf("☁️ Waking relay (%ds)...", elapsed))))
						} else if !fromCache {
							evalUI(fmt.Sprintf("joinWaitingState(true,%s,%s)", jsStr(fmt.Sprintf("☁️ Waking relay (%ds)...", elapsed)), jsStr(knockVerifyEmojis(roomID, seatID))))
						}
					}
				}
			}(time.Now(), enteredRoomUI)
		}
		conn, _, err := dialer.Dial(relayURL, nil)
		close(wakeDone)
		if err != nil {
			if sess.isStopped() {
				return
			}
			evalUI("relayStatus(false)")
			if !sleepOrStop(sess.stopCh, backoff) {
				return
			}
			backoff = min(backoff*2, maxReconnectDelay)
			continue
		}

		conn.SetReadLimit(maxWSMessageBytes)
		_ = conn.SetReadDeadline(time.Now().Add(wsReadTimeout))
		conn.SetPongHandler(func(string) error {
			_ = conn.SetReadDeadline(time.Now().Add(wsReadTimeout))
			return nil
		})
		sess.setConn(conn)

		reqType := "join"
		if isHost {
			reqType = "create"
		}
		join, _ := json.Marshal(map[string]string{"type": reqType, "room": roomID, "seat": sess.seatID})
		if err := sess.writeText(join); err != nil {
			sess.clearConn(conn)
			evalUI("relayStatus(false)")
			if !sleepOrStop(sess.stopCh, backoff) {
				return
			}
			backoff = min(backoff*2, maxReconnectDelay)
			continue
		}

		joinedAt := time.Now()
		roomFullRetry := false
		stopSession := false
		for !sess.isStopped() {
			_, msg, err := conn.ReadMessage()
			if err != nil {
				break
			}
			_ = conn.SetReadDeadline(time.Now().Add(wsReadTimeout))

			var raw map[string]any
			if json.Unmarshal(msg, &raw) != nil {
				continue
			}
			msgType, _ := raw["type"].(string)
			switch msgType {
			case "ka", "ka_ack":
				backoff = 2 * time.Second
			case "room_joined":
				partnerOnline, _ := raw["partnerOnline"].(bool)
				backoff = 2 * time.Second
				sess.admitted.Store(true)
				evalUI("relayStatus(true)")
				if !enteredRoomUI {
					evalUI("joinWaitingState(false,'','')")
					if isHost {
						evalUI(fmt.Sprintf("roomCreated(%s,%s,%s)", jsStr(displayCode), jsStr(senderID), jsStr(seatID)))
					} else {
						evalUI(fmt.Sprintf("roomJoined(%s,%s,%s)", jsStr(displayCode), jsStr(senderID), jsStr(seatID)))
					}
					enteredRoomUI = true
				} else if hadAdmittedOnce {
					evalUI(fmt.Sprintf("reconnectedNotice(%t)", partnerOnline))
				} else if !partnerOnline {
					evalUI("waitingForPartnerNotice()")
				}
				hadAdmittedOnce = true
				saveRoomCache(displayCode, isHost, seatID, nickname)
				if pend := sess.takePendingPlayback(); pend != nil {
					_ = writeSyncEvent(sess, *pend)
				}
				if partnerOnline {
					sendLocalStatus(sess)
				}
			case "room_not_found":
				stopSession = true
				clearRoomCache()
				evalUI("joinWaitingState(false,'','')")
				if enteredRoomUI {
					evalUI("show('sHome')")
					evalUI("showError('This room no longer exists.')")
				} else if fromCache {
					evalUI("vlcLaunchNotice(false,'Previous room has ended.')")
				} else {
					evalUI("showJoinError('Room not found. Check the 16-character key or ask the host to create the room first.')")
				}
			case "room_closed":
				stopSession = true
				clearRoomCache()
				evalUI("joinWaitingState(false,'','')")
				if enteredRoomUI {
					evalUI("show('sHome')")
					evalUI("showError('Host closed the room.')")
				} else if !fromCache {
					evalUI("showJoinError('Host closed the room before admitting you.')")
				}
			case "join_declined":
				stopSession = true
				clearRoomCache()
				evalUI("joinWaitingState(false,'','')")
				if enteredRoomUI {
					evalUI("show('sHome')")
					evalUI("showError('Host declined your join request.')")
				} else if !fromCache {
					evalUI("showJoinError('Host declined your join request.')")
				}
			case "waiting_for_host":
				hostOnline, _ := raw["hostOnline"].(bool)
				backoff = 2 * time.Second
				statusMsg := "🔒 Waiting for host to admit you..."
				if !hostOnline {
					statusMsg = "⏳ Waiting for host to come online..."
				}
				evalUI(fmt.Sprintf("joinWaitingState(true,%s,%s)", jsStr(statusMsg), jsStr(knockVerifyEmojis(roomID, seatID))))
				if hostOnline {
					_ = sendEncryptedKnock(sess)
				}
			case "knock_retry":
				if !sess.admitted.Load() {
					evalUI(fmt.Sprintf("joinWaitingState(true,%s,%s)", jsStr("🔒 Waiting for host to admit you..."), jsStr(knockVerifyEmojis(roomID, seatID))))
					_ = sendEncryptedKnock(sess)
				}
			case "knock_request":
				if !isHost || !sess.admitted.Load() {
					continue
				}
				var kr struct {
					Seat string            `json:"seat"`
					Env  encryptedEnvelope `json:"env"`
				}
				if json.Unmarshal(msg, &kr) != nil || !isValidSeatID(kr.Seat) {
					continue
				}
				e, decErr := decryptSyncEvent(sess, kr.Env)
				if decErr != nil || e.Type != "knock" {
					continue
				}
				if !sess.acceptEventSeq(e.SID, e.Seq) {
					continue
				}
				guestName := trimRunes(e.Text, 32)
				if guestName == "" {
					guestName = "Partner"
				}
				flashTaskbarIfBackground(gHWND)
				evalUI(fmt.Sprintf("showAdmitPrompt(%s,%s,%s)", jsStr(kr.Seat), jsStr(guestName), jsStr(knockVerifyEmojis(roomID, kr.Seat))))
			case "knock_cancelled":
				if seatStr, _ := raw["seat"].(string); seatStr != "" {
					evalUI(fmt.Sprintf("cancelAdmitPrompt(%s)", jsStr(seatStr)))
				}
			case "partner_joined":
				backoff = 2 * time.Second
				evalUI("partnerJoined()")
				sendLocalStatus(sess)
			case "partner_left":
				evalUI("partnerLeft()")
			case "room_full":
				if !hadAdmittedOnce && !isHost {
					stopSession = true
					clearRoomCache()
					evalUI("joinWaitingState(false,'','')")
					if enteredRoomUI {
						evalUI("show('sHome')")
						evalUI("showError('This room already has 2 participants.')")
					} else if !fromCache {
						evalUI("showJoinError('This room is already full (2 participants max).')")
					}
				} else {
					evalUI("reconnectingStatus('Reclaiming room seat...','Stale network socket clearing on relay — retrying automatically without leaving room...')")
					roomFullRetry = true
				}
			case "enc":
				if !sess.admitted.Load() {
					continue
				}
				var env encryptedEnvelope
				if json.Unmarshal(msg, &env) != nil {
					continue
				}
				e, err := decryptSyncEvent(sess, env)
				if err != nil {
					continue
				}
				if !sess.acceptEventSeq(e.SID, e.Seq) {
					continue
				}
				backoff = 2 * time.Second

				switch e.Type {
				case "ready":
					evalUI("partnerReady()")
				case "status":
					dur := e.Duration
					if dur < 0 || dur > maxMediaSeconds {
						dur = 0
					}
					t := clampMediaTime(e.Time)
					evalUI(fmt.Sprintf(
						"partnerStatus(%s,%d,%s,%s,%s,%s)",
						jsStr(e.Filename),
						dur,
						jsStr(fmtTime(t)),
						jsStr(e.State),
						jsStr(fmtTime(float64(dur))),
						jsStr(e.SID),
					))
				case "sync_request":
					sendCurrentPlayback(sess)
					sendLocalStatus(sess)
				case "sync_unavailable":
					reason := trimRunes(e.Text, 160)
					if reason == "" {
						reason = "Partner's Safe VLC is not ready yet."
					}
					evalUI(fmt.Sprintf("syncNotice(false,%s)", jsStr(reason)))
				case "chat":
					text := trimRunes(e.Text, maxChatRunes)
					if text == "" {
						continue
					}
					now := time.Now()
					cutoff := now.Add(-3 * time.Second)
					kept := chatTimestamps[:0]
					for _, ts := range chatTimestamps {
						if ts.After(cutoff) {
							kept = append(kept, ts)
						}
					}
					if len(kept) >= 12 {
						chatTimestamps = kept
						continue
					}
					chatTimestamps = append(kept, now)
					flashTaskbarIfBackground(gHWND)
					evalUI(fmt.Sprintf("chatMessage('recv',%s,%s)", jsStr(text), jsStr(now.Format("15:04"))))
				case "react":
					emoji := trimRunes(e.Text, maxReactionRunes)
					if emoji == "" {
						continue
					}
					now := time.Now()
					cutoff := now.Add(-3 * time.Second)
					kept := chatTimestamps[:0]
					for _, ts := range chatTimestamps {
						if ts.After(cutoff) {
							kept = append(kept, ts)
						}
					}
					if len(kept) >= 12 {
						chatTimestamps = kept
						continue
					}
					chatTimestamps = append(kept, now)
					evalUI(fmt.Sprintf("showReaction('recv',%s)", jsStr(emoji)))
				case "game":
					if len(e.Payload) == 0 || len(e.Payload) > maxGamePayloadBytes || !json.Valid([]byte(e.Payload)) {
						continue
					}
					now := time.Now()
					cutoff := now.Add(-2 * time.Second)
					kept := gameTimestamps[:0]
					for _, ts := range gameTimestamps {
						if ts.After(cutoff) {
							kept = append(kept, ts)
						}
					}
					if len(kept) >= 45 {
						gameTimestamps = kept
						continue
					}
					gameTimestamps = append(kept, now)
					flashTaskbarIfBackground(gHWND)
					evalUI(fmt.Sprintf("onGameEvent(%s,%s)", jsStr(e.SID), jsStr(e.Payload)))
				case "rtc":
					if len(e.Payload) == 0 || len(e.Payload) > maxRTCPayloadBytes || !json.Valid([]byte(e.Payload)) {
						continue
					}
					now := time.Now()
					cutoff := now.Add(-2 * time.Second)
					kept := mediaTimestamps[:0]
					for _, ts := range mediaTimestamps {
						if ts.After(cutoff) {
							kept = append(kept, ts)
						}
					}
					if len(kept) >= 45 {
						mediaTimestamps = kept
						continue
					}
					mediaTimestamps = append(kept, now)
					evalUI(fmt.Sprintf("onRtcSignal(%s,%s)", jsStr(e.SID), jsStr(e.Payload)))
				case "cam_frame":
					if !isAllowedCamDataURL(e.Payload) {
						continue
					}
					now := time.Now()
					cutoff := now.Add(-2 * time.Second)
					kept := mediaTimestamps[:0]
					for _, ts := range mediaTimestamps {
						if ts.After(cutoff) {
							kept = append(kept, ts)
						}
					}
					if len(kept) >= 45 {
						mediaTimestamps = kept
						continue
					}
					mediaTimestamps = append(kept, now)
					evalUI(fmt.Sprintf("onLiteCamFrame(%s)", jsStr(e.Payload)))
				case "chunk":
					if len(e.Payload) == 0 || len(e.Payload) > maxChunkPayloadBytes || !json.Valid([]byte(e.Payload)) {
						continue
					}
					now := time.Now()
					cutoff := now.Add(-2 * time.Second)
					kept := mediaTimestamps[:0]
					for _, ts := range mediaTimestamps {
						if ts.After(cutoff) {
							kept = append(kept, ts)
						}
					}
					if len(kept) >= 75 {
						mediaTimestamps = kept
						continue
					}
					mediaTimestamps = append(kept, now)
					evalUI(fmt.Sprintf("window.onRelayChunkPacket && window.onRelayChunkPacket(%s)", jsStr(e.Payload)))
				case "play", "pause", "seek":
					now := time.Now()
					cutoff := now.Add(-2 * time.Second)
					kept := cmdTimestamps[:0]
					for _, ts := range cmdTimestamps {
						if ts.After(cutoff) {
							kept = append(kept, ts)
						}
					}
					if len(kept) >= 8 {
						cmdTimestamps = kept
						continue
					}
					cmdTimestamps = append(kept, now)
					applyEvent(e)
				}
			}
			if roomFullRetry || stopSession {
				break
			}
		}

		if stopSession {
			clearSessionIfMatch(sess)
			return
		}
		if !roomFullRetry && time.Since(joinedAt) > 2*time.Second {
			backoff = 2 * time.Second
		}
		sess.clearConn(conn)
		if sess.isStopped() {
			return
		}
		evalUI("relayStatus(false)")
		select {
		case <-sess.stopCh:
			return
		case <-sess.wakeCh:
			backoff = 2 * time.Second
		case <-time.After(backoff):
			backoff = min(backoff*2, maxReconnectDelay)
		}
	}
}

// ── Heart icon (generated at runtime, no .ico file needed) ───────────────────

func makeHeartIcon() (string, error) {
	const sz = 32
	img := image.NewRGBA(image.Rect(0, 0, sz, sz))

	cx, cy := float64(sz)/2-0.5, float64(sz)/2+1
	scale := float64(sz) * 0.40

	for y := 0; y < sz; y++ {
		for x := 0; x < sz; x++ {
			fx := (float64(x) - cx) / scale
			fy := -(float64(y) - cy) / scale
			xx := fx * fx
			v := math.Pow(xx+fy*fy-1, 3) - xx*math.Pow(fy, 3)

			if v < 0 {
				t := (float64(x) + float64(y)) / float64(2*sz)
				r := uint8(236 + (168-236)*t)
				g := uint8(72 + (85-72)*t)
				b := uint8(153 + (247-153)*t)
				img.Set(x, y, color.RGBA{r, g, b, 255})
			}
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return "", err
	}
	pngData := buf.Bytes()

	var ico bytes.Buffer
	_ = binary.Write(&ico, binary.LittleEndian, uint16(0))
	_ = binary.Write(&ico, binary.LittleEndian, uint16(1))
	_ = binary.Write(&ico, binary.LittleEndian, uint16(1))
	ico.WriteByte(sz)
	ico.WriteByte(sz)
	ico.WriteByte(0)
	ico.WriteByte(0)
	_ = binary.Write(&ico, binary.LittleEndian, uint16(1))
	_ = binary.Write(&ico, binary.LittleEndian, uint16(32))
	_ = binary.Write(&ico, binary.LittleEndian, uint32(len(pngData)))
	_ = binary.Write(&ico, binary.LittleEndian, uint32(22))
	ico.Write(pngData)

	icoPath := filepath.Join(appDataDir(), "closeby.ico")
	if err := os.WriteFile(icoPath, ico.Bytes(), 0600); err != nil {
		return "", err
	}
	return icoPath, nil
}

func appDataDir() string {
	dir := filepath.Join(os.Getenv("LOCALAPPDATA"), "closeby")
	_ = os.MkdirAll(dir, 0700)
	return dir
}

func loadIconFromFile(path string) uintptr {
	pathPtr, _ := windows.UTF16PtrFromString(path)
	icon, _, _ := loadImage.Call(
		0,
		uintptr(unsafe.Pointer(pathPtr)),
		imageIcon,
		32, 32,
		lrLoadFromFile,
	)
	return icon
}

func setWindowIcon(hwnd, icon uintptr) {
	if icon == 0 {
		return
	}
	sendMessage.Call(hwnd, wmSetIcon, iconSmall, icon)
	sendMessage.Call(hwnd, wmSetIcon, iconBig, icon)
}

// ── Embedded VLC Win32 Child Surface + Tray + Fullscreen ─────────────────────

func dispatchOnUIThread(fn func()) {
	if fn == nil {
		return
	}
	if gView != nil {
		gView.Dispatch(fn)
		return
	}
	if gBridgeMode.Load() && gVlcHostHWND != 0 {
		gBridgeDispatchMu.Lock()
		gBridgeDispatchQ = append(gBridgeDispatchQ, fn)
		gBridgeDispatchMu.Unlock()
		postMessage.Call(gVlcHostHWND, wmBridgeDispatch, 0, 0)
	}
}

func drainBridgeDispatchOnUIThread() {
	for {
		gBridgeDispatchMu.Lock()
		if len(gBridgeDispatchQ) == 0 {
			gBridgeDispatchMu.Unlock()
			return
		}
		fn := gBridgeDispatchQ[0]
		gBridgeDispatchQ = gBridgeDispatchQ[1:]
		gBridgeDispatchMu.Unlock()
		fn()
	}
}

func winClassName(hwnd uintptr) string {
	var buf [128]uint16
	n, _, _ := getClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

func winWindowTitle(hwnd uintptr) string {
	var buf [256]uint16
	n, _, _ := getWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

func initEnumCallbacks() {
	enumWinOnce.Do(func() {
		enumWinCB = syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
			if hwnd == 0 || hwnd == gVlcHostHWND || hwnd == gReactOverlayHWND {
				return 1
			}
			cls := winClassName(hwnd)
			if cls != "Chrome_WidgetWin_1" {
				return 1
			}
			title := winWindowTitle(hwnd)
			if title == "" {
				return 1
			}
			if enumWantTitle != "" && title == enumWantTitle {
				enumExactHWND = hwnd
				return 0
			}
			if enumPrefixHWND == 0 && (strings.Contains(title, "CloseBy · theater") || strings.EqualFold(title, "CloseBy")) {
				enumPrefixHWND = hwnd
			}
			return 1
		})
		enumChildCB = syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
			if hwnd == 0 {
				return 1
			}
			if winClassName(hwnd) == "Chrome_RenderWidgetHostHWND" {
				vis, _, _ := isWindowVisible.Call(hwnd)
				if vis != 0 {
					enumRenderHWND = hwnd
					return 0
				}
			}
			return 1
		})
	})
}

func findBrowserAppWindow(windowTitle string) uintptr {
	if windowTitle != "" {
		if titlePtr, err := windows.UTF16PtrFromString(windowTitle); err == nil {
			if clsPtr, cErr := windows.UTF16PtrFromString("Chrome_WidgetWin_1"); cErr == nil {
				if h, _, _ := findWindow.Call(uintptr(unsafe.Pointer(clsPtr)), uintptr(unsafe.Pointer(titlePtr))); h != 0 {
					return h
				}
			}
		}
	}
	initEnumCallbacks()
	enumSearchMu.Lock()
	defer enumSearchMu.Unlock()
	enumWantTitle = windowTitle
	enumExactHWND = 0
	enumPrefixHWND = 0
	enumWindows.Call(enumWinCB, 0)
	if enumExactHWND != 0 {
		return enumExactHWND
	}
	return enumPrefixHWND
}

func getBridgeContentScreenRect(browserHWND uintptr, viewW, viewH, dpr float64) (int32, int32, int32, int32, bool) {
	if browserHWND == 0 || viewW <= 0 || viewH <= 0 {
		return 0, 0, 0, 0, false
	}
	if dpr <= 0 || math.IsNaN(dpr) || math.IsInf(dpr, 0) {
		dpr = 1.0
	}
	var crc winRect
	getClientRect.Call(browserHWND, uintptr(unsafe.Pointer(&crc)))
	clW := crc.Right - crc.Left
	clH := crc.Bottom - crc.Top
	if clW < 64 || clH < 64 {
		return 0, 0, 0, 0, false
	}
	pt := point{X: crc.Left, Y: crc.Top}
	clientToScreen.Call(browserHWND, uintptr(unsafe.Pointer(&pt)))

	expW := math.Round(viewW * dpr)
	expH := math.Round(viewH * dpr)

	// Prefer exact Chromium render child HWND when its dimensions match the web viewport.
	initEnumCallbacks()
	enumSearchMu.Lock()
	enumRenderHWND = 0
	enumChildWindows.Call(browserHWND, enumChildCB, 0)
	renderHWND := enumRenderHWND
	enumSearchMu.Unlock()
	if renderHWND != 0 {
		var rw winRect
		getWindowRect.Call(renderHWND, uintptr(unsafe.Pointer(&rw)))
		rwW := rw.Right - rw.Left
		rwH := rw.Bottom - rw.Top
		if rwW > 64 && rwH > 64 && math.Abs(float64(rwW)-expW) <= 8 && math.Abs(float64(rwH)-expH) <= 8 {
			return rw.Left, rw.Top, rwW, rwH, true
		}
	}

	// Exact bottom-aligned subtraction removes the Edge/Chrome --app title bar at any DPI/zoom.
	contentW := int32(expW)
	contentH := int32(expH)
	if contentW <= 0 || contentW > clW {
		contentW = clW
	}
	if contentH <= 0 || contentH > clH {
		contentH = clH
	}
	contentLeft := pt.X + (clW-contentW)/2
	contentTop := pt.Y + (clH - contentH)
	return contentLeft, contentTop, contentW, contentH, true
}

func syncBridgeHostWindowOnUIThread() {
	if !gBridgeMode.Load() || gVlcHostHWND == 0 {
		return
	}
	if gHWND != 0 {
		if ok, _, _ := isWindow.Call(gHWND); ok == 0 {
			gHWND = 0
			gBridgeOwnerHWND = 0
			setWinLong.Call(gVlcHostHWND, gwlpHwndParent, 0)
			if gReactOverlayHWND != 0 {
				setWinLong.Call(gReactOverlayHWND, gwlpHwndParent, 0)
			}
			if gBridgeLastShown {
				showWin.Call(gVlcHostHWND, swHide)
				gBridgeLastShown = false
			}
			hideReactionOverlayOnUIThread()
			if gBridgeWindowSeen.Load() {
				quitApp(0)
				return
			}
		}
	}
	if gHWND == 0 {
		gHWND = findBrowserAppWindow(gBridgeTitle)
	}
	if gHWND != 0 {
		if _, had := bridgeClientCount(); had {
			gBridgeWindowSeen.Store(true)
		}
	}
	if gHWND == 0 {
		if gBridgeLastShown {
			showWin.Call(gVlcHostHWND, swHide)
			gBridgeLastShown = false
		}
		hideReactionOverlayOnUIThread()
		return
	}
	if gHWND != gBridgeOwnerHWND {
		setWinLong.Call(gVlcHostHWND, gwlpHwndParent, gHWND)
		if gReactOverlayHWND != 0 {
			setWinLong.Call(gReactOverlayHWND, gwlpHwndParent, gHWND)
		}
		gBridgeOwnerHWND = gHWND
		gBridgeLastShown = false
	}

	vis, _, _ := isWindowVisible.Call(gHWND)
	ico, _, _ := isIconic.Call(gHWND)

	vlcMu.RLock()
	emb := vlcEmbeddedMode
	pid := vlcManagedPID
	hasMedia := vlcHasMedia
	vlcMu.RUnlock()

	vpMu.Lock()
	cssX, cssY, cssW, cssH := lastVpX, lastVpY, lastVpW, lastVpH
	viewW, viewH, dpr, domVis := lastVpViewW, lastVpViewH, lastVpDpr, lastVpDomVis
	vpMu.Unlock()

	contentLeft, contentTop, contentW, contentH, okRect := getBridgeContentScreenRect(gHWND, viewW, viewH, dpr)
	if vis == 0 || ico != 0 || !okRect || cssW < 32 || cssH < 32 {
		if gBridgeLastShown {
			showWin.Call(gVlcHostHWND, swHide)
			gBridgeLastShown = false
		}
		hideReactionOverlayOnUIThread()
		return
	}

	sx := float64(contentW) / viewW
	sy := float64(contentH) / viewH
	px := contentLeft + int32(math.Round(cssX*sx))
	py := contentTop + int32(math.Round(cssY*sy))
	pw := int32(math.Round(cssW * sx))
	ph := int32(math.Round(cssH * sy))

	if px < contentLeft {
		pw -= contentLeft - px
		px = contentLeft
	}
	if py < contentTop {
		ph -= contentTop - py
		py = contentTop
	}
	if px+pw > contentLeft+contentW {
		pw = (contentLeft + contentW) - px
	}
	if py+ph > contentTop+contentH {
		ph = (contentTop + contentH) - py
	}

	shouldShow := domVis && emb && pid != 0 && hasMedia && pw >= 32 && ph >= 32
	if !shouldShow {
		if pw >= 32 && ph >= 32 && (px != gBridgeLastX || py != gBridgeLastY || pw != gBridgeLastW || ph != gBridgeLastH) {
			setWinPos.Call(gVlcHostHWND, 0, uintptr(px), uintptr(py), uintptr(pw), uintptr(ph), swpNoZOrder|swpNoActivate)
			gBridgeLastX, gBridgeLastY, gBridgeLastW, gBridgeLastH = px, py, pw, ph
		}
		if gBridgeLastShown {
			showWin.Call(gVlcHostHWND, swHide)
			gBridgeLastShown = false
		}
		hideReactionOverlayOnUIThread()
		return
	}

	posChanged := px != gBridgeLastX || py != gBridgeLastY || pw != gBridgeLastW || ph != gBridgeLastH
	if !gBridgeLastShown {
		prev, _, _ := getWindow.Call(gHWND, gwHwndPrev)
		if prev == gVlcHostHWND || prev == gReactOverlayHWND {
			setWinPos.Call(gVlcHostHWND, 0, uintptr(px), uintptr(py), uintptr(pw), uintptr(ph), swpNoZOrder|swpNoActivate|swpShowWindow)
		} else if prev == 0 {
			setWinPos.Call(gVlcHostHWND, hwndTop, uintptr(px), uintptr(py), uintptr(pw), uintptr(ph), swpNoActivate|swpShowWindow|swpNoOwnerZOrder)
		} else {
			setWinPos.Call(gVlcHostHWND, prev, uintptr(px), uintptr(py), uintptr(pw), uintptr(ph), swpNoActivate|swpShowWindow|swpNoOwnerZOrder)
		}
		gBridgeLastX, gBridgeLastY, gBridgeLastW, gBridgeLastH = px, py, pw, ph
		gBridgeLastShown = true
		return
	}
	if posChanged {
		setWinPos.Call(gVlcHostHWND, 0, uintptr(px), uintptr(py), uintptr(pw), uintptr(ph), swpNoZOrder|swpNoActivate)
		gBridgeLastX, gBridgeLastY, gBridgeLastW, gBridgeLastH = px, py, pw, ph
		if gReactShown {
			renderReactionOverlayOnUIThread()
		}
	}
}

func startBridgeHostLoop(windowTitle string) func() {
	gBridgeTitle = windowTitle
	readyCh := make(chan struct{})
	doneCh := make(chan struct{})

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(doneCh)
		_, _, _ = coInitializeEx.Call(0, coInitApartmentThreaded|coInitDisableOle1DDE)

		hInst, _, _ := getModuleHandle.Call(0)
		clsName, _ := windows.UTF16PtrFromString("CloseByVlcHost")
		brush, _, _ := getStockObject.Call(blackBrush)

		var wc wndClassExW
		wc.CbSize = uint32(unsafe.Sizeof(wc))
		wc.LpfnWndProc = syscall.NewCallback(vlcHostWndProc)
		wc.HInstance = hInst
		wc.HbrBackground = brush
		wc.LpszClassName = clsName
		registerClassEx.Call(uintptr(unsafe.Pointer(&wc)))

		winName, _ := windows.UTF16PtrFromString("")
		hwnd, _, _ := createWindowEx.Call(
			wsExToolWindow|wsExNoActivate,
			uintptr(unsafe.Pointer(clsName)),
			uintptr(unsafe.Pointer(winName)),
			wsPopup|wsClipChildren|wsClipSiblings,
			0, 0, 320, 180,
			0,
			0,
			hInst,
			0,
		)
		gVlcHostHWND = hwnd
		if hwnd != 0 {
			dragAcceptFiles.Call(hwnd, 1)
			initReactionOverlay(hwnd)
			setTimer.Call(hwnd, bridgeTrackTimerID, 25, 0)
		}
		close(readyCh)
		if hwnd == 0 {
			return
		}

		var m winMsg
		for {
			r, _, _ := getMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(r) <= 0 {
				break
			}
			translateMessage.Call(uintptr(unsafe.Pointer(&m)))
			dispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}

		killTimer.Call(hwnd, bridgeTrackTimerID)
		cleanupReactionOverlayOnUIThread()
		destroyWindow.Call(hwnd)
		gVlcHostHWND = 0
		gBridgeLastShown = false
	}()

	<-readyCh
	var stopOnce sync.Once
	return func() {
		stopOnce.Do(func() {
			dispatchOnUIThread(func() {
				postQuitMessage.Call(0)
			})
			select {
			case <-doneCh:
			case <-time.After(1500 * time.Millisecond):
			}
		})
	}
}

func restoreWebViewFocusOnUIThread() {
	if gHWND == 0 {
		return
	}
	if gBridgeMode.Load() {
		setForeground.Call(gHWND)
		return
	}
	child, _, _ := getWindow.Call(gHWND, gwChild)
	for child != 0 {
		if child != gVlcHostHWND {
			setFocus.Call(child)
			return
		}
		child, _, _ = getWindow.Call(child, gwHwndNext)
	}
}

func vlcHostWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmBridgeDispatch:
		drainBridgeDispatchOnUIThread()
		return 0
	case wmTimer:
		if wParam == bridgeTrackTimerID && gBridgeMode.Load() {
			syncBridgeHostWindowOnUIThread()
			return 0
		}
	case wmMouseActivate:
		if gBridgeMode.Load() {
			if gHWND != 0 {
				setForeground.Call(gHWND)
			}
			return maNoActivate
		}
	case wmClose:
		if gBridgeMode.Load() {
			quitApp(0)
			return 0
		}
	case wmDropFiles:
		handleDropFiles(wParam)
		return 0
	case wmLButtonDown:
		restoreWebViewFocusOnUIThread()
	case wmParentNotify:
		if wParam&0xFFFF == wmLButtonDown {
			dispatchOnUIThread(restoreWebViewFocusOnUIThread)
		}
	}
	r, _, _ := defWinProc.Call(hwnd, msg, wParam, lParam)
	return r
}

func ensureSiblingClipping(parent uintptr) {
	if parent == 0 {
		return
	}
	st, _, _ := getWinLong.Call(parent, gwlStyle)
	if st&wsClipChildren == 0 {
		setWinLong.Call(parent, gwlStyle, st|wsClipChildren)
	}
	child, _, _ := getWindow.Call(parent, gwChild)
	for child != 0 {
		if child != gVlcHostHWND {
			cst, _, _ := getWinLong.Call(child, gwlStyle)
			if cst&wsClipSiblings == 0 {
				setWinLong.Call(child, gwlStyle, cst|wsClipSiblings)
			}
		}
		child, _, _ = getWindow.Call(child, gwHwndNext)
	}
}

func initEmbeddedVLCHost(parent uintptr) {
	if parent == 0 || gVlcHostHWND != 0 {
		return
	}
	ensureSiblingClipping(parent)

	hInst, _, _ := getModuleHandle.Call(0)
	clsName, _ := windows.UTF16PtrFromString("CloseByVlcHost")
	brush, _, _ := getStockObject.Call(blackBrush)

	var wc wndClassExW
	wc.CbSize = uint32(unsafe.Sizeof(wc))
	wc.LpfnWndProc = syscall.NewCallback(vlcHostWndProc)
	wc.HInstance = hInst
	wc.HbrBackground = brush
	wc.LpszClassName = clsName
	registerClassEx.Call(uintptr(unsafe.Pointer(&wc)))

	winName, _ := windows.UTF16PtrFromString("")
	hwnd, _, _ := createWindowEx.Call(
		0,
		uintptr(unsafe.Pointer(clsName)),
		uintptr(unsafe.Pointer(winName)),
		wsChild|wsClipChildren|wsClipSiblings,
		0, 0, 320, 180,
		parent,
		0,
		hInst,
		0,
	)
	gVlcHostHWND = hwnd
	if hwnd != 0 {
		dragAcceptFiles.Call(hwnd, 1)
	}
}

func applyVlcViewportOnUIThread(cssX, cssY, cssW, cssH, viewW, viewH float64, domVis bool) {
	if gBridgeMode.Load() {
		syncBridgeHostWindowOnUIThread()
		return
	}
	if gHWND == 0 || gVlcHostHWND == 0 {
		return
	}
	ensureSiblingClipping(gHWND)

	vlcMu.RLock()
	emb := vlcEmbeddedMode
	pid := vlcManagedPID
	hasMedia := vlcHasMedia
	vlcMu.RUnlock()

	var rc winRect
	getClientRect.Call(gHWND, uintptr(unsafe.Pointer(&rc)))
	clientW := float64(rc.Right - rc.Left)
	clientH := float64(rc.Bottom - rc.Top)

	if viewW > 0 && viewH > 0 && clientW > 0 && clientH > 0 && cssW >= 32 && cssH >= 32 {
		sx := clientW / viewW
		sy := clientH / viewH
		px := max(int32(0), int32(math.Round(cssX*sx)))
		py := max(int32(0), int32(math.Round(cssY*sy)))
		pw := int32(math.Round(cssW * sx))
		ph := int32(math.Round(cssH * sy))

		shouldShow := domVis && emb && pid != 0 && hasMedia
		if shouldShow {
			setWinPos.Call(
				gVlcHostHWND,
				hwndTop,
				uintptr(px),
				uintptr(py),
				uintptr(pw),
				uintptr(ph),
				swpNoActivate|swpShowWindow,
			)
			return
		}
		setWinPos.Call(
			gVlcHostHWND,
			hwndTop,
			uintptr(px),
			uintptr(py),
			uintptr(pw),
			uintptr(ph),
			swpNoActivate,
		)
	}
	showWin.Call(gVlcHostHWND, swHide)
	hideReactionOverlayOnUIThread()
}

func randUnitFloat() float64 {
	var b [2]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 0.5
	}
	return float64(binary.LittleEndian.Uint16(b[:])) / 65535.0
}

func initReactionOverlay(parent uintptr) {
	if parent == 0 || gReactOverlayHWND != 0 {
		return
	}
	hInst, _, _ := getModuleHandle.Call(0)
	clsName, _ := windows.UTF16PtrFromString("CloseByReactOverlay")

	var wc wndClassExW
	wc.CbSize = uint32(unsafe.Sizeof(wc))
	wc.LpfnWndProc = syscall.NewCallback(vlcHostWndProc)
	wc.HInstance = hInst
	wc.LpszClassName = clsName
	registerClassEx.Call(uintptr(unsafe.Pointer(&wc)))

	winName, _ := windows.UTF16PtrFromString("")
	hwnd, _, _ := createWindowEx.Call(
		wsExLayered|wsExTransparent|wsExToolWindow|wsExNoActivate,
		uintptr(unsafe.Pointer(clsName)),
		uintptr(unsafe.Pointer(winName)),
		wsPopup,
		0, 0, 220, 260,
		parent,
		0,
		hInst,
		0,
	)
	gReactOverlayHWND = hwnd
}

func freeReactionDIBOnUIThread() {
	if gReactMemDC != 0 && gReactOldBmp != 0 {
		selectObject.Call(gReactMemDC, gReactOldBmp)
		gReactOldBmp = 0
	}
	if gReactDIB != 0 {
		deleteObject.Call(gReactDIB)
		gReactDIB = 0
	}
	if gReactMemDC != 0 {
		deleteDC.Call(gReactMemDC)
		gReactMemDC = 0
	}
	gReactBits = nil
	gReactW = 0
	gReactH = 0
}

func cleanupReactionOverlayOnUIThread() {
	hideReactionOverlayOnUIThread()
	freeReactionDIBOnUIThread()
	if gReactOverlayHWND != 0 {
		destroyWindow.Call(gReactOverlayHWND)
		gReactOverlayHWND = 0
	}
}

func hideReactionOverlayOnUIThread() {
	if gReactOverlayHWND != 0 && gReactShown {
		showWin.Call(gReactOverlayHWND, swHide)
		gReactShown = false
	}
}

func ensureReactionDIBOnUIThread(w, h int32) bool {
	if w <= 0 || h <= 0 {
		return false
	}
	if gReactMemDC != 0 && gReactDIB != 0 && gReactBits != nil && gReactW == w && gReactH == h {
		return true
	}
	freeReactionDIBOnUIThread()

	screenDC, _, _ := getDC.Call(0)
	memDC, _, _ := createCompatibleDC.Call(screenDC)
	if screenDC != 0 {
		releaseDC.Call(0, screenDC)
	}
	if memDC == 0 {
		return false
	}

	var bmi bitmapInfo
	bmi.BmiHeader.BiSize = uint32(unsafe.Sizeof(bmi.BmiHeader))
	bmi.BmiHeader.BiWidth = w
	bmi.BmiHeader.BiHeight = -h
	bmi.BmiHeader.BiPlanes = 1
	bmi.BmiHeader.BiBitCount = 32
	bmi.BmiHeader.BiCompression = 0

	var bits unsafe.Pointer
	dib, _, _ := createDIBSection.Call(
		memDC,
		uintptr(unsafe.Pointer(&bmi)),
		0,
		uintptr(unsafe.Pointer(&bits)),
		0,
		0,
	)
	if dib == 0 || bits == nil {
		deleteDC.Call(memDC)
		return false
	}
	oldBmp, _, _ := selectObject.Call(memDC, dib)
	gReactMemDC = memDC
	gReactDIB = dib
	gReactOldBmp = oldBmp
	gReactBits = bits
	gReactW = w
	gReactH = h
	return true
}

func isEmbeddedStageVisible() bool {
	if gHWND == 0 || gVlcHostHWND == 0 {
		return false
	}
	vis, _, _ := isWindowVisible.Call(gHWND)
	ico, _, _ := isIconic.Call(gHWND)
	if vis == 0 || ico != 0 {
		return false
	}
	vlcMu.RLock()
	emb := vlcEmbeddedMode
	pid := vlcManagedPID
	hasMedia := vlcHasMedia
	vlcMu.RUnlock()
	if !emb || pid == 0 || !hasMedia {
		return false
	}
	vpMu.Lock()
	dVis := lastVpDomVis && lastVpW >= 64 && lastVpH >= 64 && lastVpViewW > 0 && lastVpViewH > 0
	vpMu.Unlock()
	return dVis
}

func spawnScreenReaction(w, h int, bgraB64 string) {
	if w <= 0 || h <= 0 || w > 240 || h > 96 || len(bgraB64) == 0 || len(bgraB64) > maxReactSpriteBytes {
		return
	}
	if !isEmbeddedStageVisible() {
		return
	}
	raw, err := base64.StdEncoding.DecodeString(bgraB64)
	if err != nil || len(raw) != w*h*4 {
		return
	}
	p := reactParticle{
		w:       w,
		h:       h,
		bgra:    raw,
		born:    time.Now(),
		dur:     time.Duration(2350+int(randUnitFloat()*500)) * time.Millisecond,
		laneX:   0.08 + randUnitFloat()*0.84,
		swayAmp: 7.0 + randUnitFloat()*10.0,
		swayHz:  0.8 + randUnitFloat()*0.7,
		phase:   randUnitFloat() * 2 * math.Pi,
	}
	reactMu.Lock()
	if len(reactParticles) >= 18 {
		reactParticles = reactParticles[1:]
	}
	reactParticles = append(reactParticles, p)
	reactMu.Unlock()

	select {
	case reactWakeCh <- struct{}{}:
	default:
	}
}

func renderReactionOverlayOnUIThread() {
	if !isEmbeddedStageVisible() || gReactOverlayHWND == 0 {
		reactMu.Lock()
		reactParticles = nil
		reactMu.Unlock()
		hideReactionOverlayOnUIThread()
		return
	}

	vpMu.Lock()
	cssX, cssY, cssW, cssH := lastVpX, lastVpY, lastVpW, lastVpH
	viewW, viewH, dpr := lastVpViewW, lastVpViewH, lastVpDpr
	vpMu.Unlock()

	var originX, originY int32
	var clientW, clientH float64
	if gBridgeMode.Load() {
		cLeft, cTop, cW, cH, ok := getBridgeContentScreenRect(gHWND, viewW, viewH, dpr)
		if !ok {
			hideReactionOverlayOnUIThread()
			return
		}
		originX, originY = cLeft, cTop
		clientW, clientH = float64(cW), float64(cH)
	} else {
		var rc winRect
		getClientRect.Call(gHWND, uintptr(unsafe.Pointer(&rc)))
		clientW = float64(rc.Right - rc.Left)
		clientH = float64(rc.Bottom - rc.Top)
	}
	if clientW <= 0 || clientH <= 0 || viewW <= 0 || viewH <= 0 {
		hideReactionOverlayOnUIThread()
		return
	}

	sx := clientW / viewW
	sy := clientH / viewH
	vpLeft := max(int32(0), int32(math.Round(cssX*sx)))
	vpTop := max(int32(0), int32(math.Round(cssY*sy)))
	vpW := int32(math.Round(cssW * sx))
	vpH := int32(math.Round(cssH * sy))

	ovW := min(vpW-16, max(int32(180), int32(math.Round(240*sx))))
	ovH := min(vpH-16, max(int32(160), int32(math.Round(285*sy))))
	if ovW < 80 || ovH < 80 || !ensureReactionDIBOnUIThread(ovW, ovH) {
		hideReactionOverlayOnUIThread()
		return
	}

	now := time.Now()
	reactMu.Lock()
	kept := reactParticles[:0]
	for _, p := range reactParticles {
		if now.Sub(p.born) < p.dur {
			kept = append(kept, p)
		}
	}
	reactParticles = kept
	snapshot := make([]reactParticle, len(reactParticles))
	copy(snapshot, reactParticles)
	reactMu.Unlock()

	if len(snapshot) == 0 {
		hideReactionOverlayOnUIThread()
		return
	}

	buf := unsafe.Slice((*byte)(gReactBits), int(ovW)*int(ovH)*4)
	clear(buf)

	for _, p := range snapshot {
		prog := now.Sub(p.born).Seconds() / p.dur.Seconds()
		if prog < 0 || prog >= 1 {
			continue
		}
		alpha := 1.0
		if prog < 0.12 {
			alpha = prog / 0.12
		} else if prog > 0.62 {
			t := (1.0 - prog) / 0.38
			alpha = t * t
		}
		fade := uint32(math.Round(alpha * 255.0))
		if fade == 0 {
			continue
		}

		availX := max(1, int(ovW)-p.w-16)
		baseX := 8 + int(math.Round(p.laneX*float64(availX)))
		sway := int(math.Round(p.swayAmp * math.Sin(prog*p.swayHz*2*math.Pi+p.phase)))
		drawX := max(0, min(int(ovW)-p.w, baseX+sway))

		startY := max(0, int(ovH)-p.h-4)
		endY := 6
		ease := 1.0 - math.Pow(1.0-prog, 1.35)
		drawY := int(math.Round(float64(startY) + float64(endY-startY)*ease))

		for syIdx := 0; syIdx < p.h; syIdx++ {
			dy := drawY + syIdx
			if dy < 0 || dy >= int(ovH) {
				continue
			}
			srcRow := syIdx * p.w * 4
			dstRow := dy * int(ovW) * 4
			for sxIdx := 0; sxIdx < p.w; sxIdx++ {
				dx := drawX + sxIdx
				if dx < 0 || dx >= int(ovW) {
					continue
				}
				si := srcRow + sxIdx*4
				sa := uint32(p.bgra[si+3])
				if sa == 0 {
					continue
				}
				pa := (sa * fade) / 255
				if pa == 0 {
					continue
				}
				pb := (uint32(p.bgra[si+0]) * fade) / 255
				pg := (uint32(p.bgra[si+1]) * fade) / 255
				pr := (uint32(p.bgra[si+2]) * fade) / 255

				di := dstRow + dx*4
				inv := 255 - pa
				buf[di+0] = uint8(min(uint32(255), pb+(uint32(buf[di+0])*inv)/255))
				buf[di+1] = uint8(min(uint32(255), pg+(uint32(buf[di+1])*inv)/255))
				buf[di+2] = uint8(min(uint32(255), pr+(uint32(buf[di+2])*inv)/255))
				buf[di+3] = uint8(min(uint32(255), pa+(uint32(buf[di+3])*inv)/255))
			}
		}
	}

	ptScreen := point{
		X: originX + vpLeft + int32(math.Round(14*sx)),
		Y: originY + vpTop + vpH - ovH - int32(math.Round(10*sy)),
	}
	if !gBridgeMode.Load() {
		clientToScreen.Call(gHWND, uintptr(unsafe.Pointer(&ptScreen)))
	}

	screenDC, _, _ := getDC.Call(0)
	sz := winSize{CX: ovW, CY: ovH}
	srcPt := point{X: 0, Y: 0}
	blend := blendFunction{
		BlendOp:             acSrcOver,
		BlendFlags:          0,
		SourceConstantAlpha: 255,
		AlphaFormat:         acSrcAlpha,
	}
	updateLayeredWindow.Call(
		gReactOverlayHWND,
		screenDC,
		uintptr(unsafe.Pointer(&ptScreen)),
		uintptr(unsafe.Pointer(&sz)),
		gReactMemDC,
		uintptr(unsafe.Pointer(&srcPt)),
		0,
		uintptr(unsafe.Pointer(&blend)),
		ulwAlpha,
	)
	if screenDC != 0 {
		releaseDC.Call(0, screenDC)
	}
	if !gReactShown {
		showWin.Call(gReactOverlayHWND, swShowNoActivate)
		gReactShown = true
	}
}

func runReactionOverlayLoop() {
	for range reactWakeCh {
		ticker := time.NewTicker(32 * time.Millisecond)
		for {
			<-ticker.C
			reactMu.Lock()
			n := len(reactParticles)
			reactMu.Unlock()
			if gView == nil && (!gBridgeMode.Load() || gVlcHostHWND == 0) {
				ticker.Stop()
				break
			}
			if n == 0 {
				ticker.Stop()
				dispatchOnUIThread(hideReactionOverlayOnUIThread)
				break
			}
			if reactFramePending.CompareAndSwap(false, true) {
				dispatchOnUIThread(func() {
					defer reactFramePending.Store(false)
					renderReactionOverlayOnUIThread()
				})
			}
		}
	}
}

func updateVlcViewport(cssX, cssY, cssW, cssH, viewW, viewH float64, domVis bool, dpr float64) {
	if dpr <= 0 || math.IsNaN(dpr) || math.IsInf(dpr, 0) {
		dpr = 1.0
	}
	vpMu.Lock()
	lastVpX, lastVpY, lastVpW, lastVpH = cssX, cssY, cssW, cssH
	lastVpViewW, lastVpViewH, lastVpDpr, lastVpDomVis = viewW, viewH, dpr, domVis
	vpMu.Unlock()

	dispatchOnUIThread(func() {
		applyVlcViewportOnUIThread(cssX, cssY, cssW, cssH, viewW, viewH, domVis)
	})
}

func refreshVlcHostVisibility() {
	vpMu.Lock()
	x, y, w, h := lastVpX, lastVpY, lastVpW, lastVpH
	vw, vh, vis := lastVpViewW, lastVpViewH, lastVpDomVis
	vpMu.Unlock()

	dispatchOnUIThread(func() {
		applyVlcViewportOnUIThread(x, y, w, h, vw, vh, vis)
	})
}

func fitWindowToWorkArea(hwnd uintptr, desiredW, desiredH int) {
	if hwnd == 0 {
		return
	}
	mon, _, _ := monitorFromWindow.Call(hwnd, monitorDefaultToNearest)
	if mon == 0 {
		if gView != nil {
			gView.SetSize(desiredW, desiredH, webview.HintNone)
		}
		return
	}
	var mi monitorInfo
	mi.CbSize = uint32(unsafe.Sizeof(mi))
	ret, _, _ := getMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi)))
	if ret == 0 {
		if gView != nil {
			gView.SetSize(desiredW, desiredH, webview.HintNone)
		}
		return
	}
	workW := int(mi.RcWork.Right - mi.RcWork.Left)
	workH := int(mi.RcWork.Bottom - mi.RcWork.Top)
	w := min(desiredW, max(760, workW-32))
	h := min(desiredH, max(540, workH-28))
	x := int(mi.RcWork.Left) + max(0, (workW-w)/2)
	y := int(mi.RcWork.Top) + max(0, (workH-h)/2)
	setWinPos.Call(hwnd, 0, uintptr(x), uintptr(y), uintptr(w), uintptr(h), swpNoOwnerZOrder|swpNoActivate)
}

func setBorderlessFullscreen(hwnd uintptr, enable bool) bool {
	if hwnd == 0 {
		return false
	}
	winStateMu.Lock()
	defer winStateMu.Unlock()

	if enable == isFullscreen {
		return isFullscreen
	}
	if enable {
		st, _, _ := getWinLong.Call(hwnd, gwlStyle)
		savedWinStyle = st
		getWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&savedWinRect)))

		mon, _, _ := monitorFromWindow.Call(hwnd, monitorDefaultToNearest)
		var mi monitorInfo
		mi.CbSize = uint32(unsafe.Sizeof(mi))
		if mon != 0 {
			getMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi)))
		}
		mw := mi.RcMonitor.Right - mi.RcMonitor.Left
		mh := mi.RcMonitor.Bottom - mi.RcMonitor.Top
		if mw <= 0 || mh <= 0 {
			return isFullscreen
		}
		setWinLong.Call(hwnd, gwlStyle, (st & ^uintptr(wsOverlappedWindow))|wsClipChildren)
		setWinPos.Call(
			hwnd,
			hwndTop,
			uintptr(mi.RcMonitor.Left),
			uintptr(mi.RcMonitor.Top),
			uintptr(mw),
			uintptr(mh),
			swpNoOwnerZOrder|swpFrameChanged|swpShowWindow,
		)
		isFullscreen = true
		return true
	}

	prefMu.RLock()
	pinned := userPinned
	prefMu.RUnlock()
	z := hwndNoTopmost
	if pinned {
		z = hwndTopmost
	}

	setWinLong.Call(hwnd, gwlStyle, savedWinStyle|wsClipChildren)
	w := savedWinRect.Right - savedWinRect.Left
	h := savedWinRect.Bottom - savedWinRect.Top
	if w < 400 || h < 300 {
		w, h = theaterWinWidth, theaterWinHeight
	}
	setWinPos.Call(
		hwnd,
		z,
		uintptr(savedWinRect.Left),
		uintptr(savedWinRect.Top),
		uintptr(w),
		uintptr(h),
		swpNoOwnerZOrder|swpFrameChanged|swpShowWindow,
	)
	isFullscreen = false
	return false
}

func addTrayIcon(hwnd uintptr) {
	icon := gAppIcon
	if icon == 0 {
		icon, _, _ = loadIcon.Call(0, idiApp)
	}
	var nid notifyIconData
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = hwnd
	nid.UID = 1
	nid.UFlags = nifMessage | nifIcon | nifTip
	nid.UCallbackMessage = wmTrayIcon
	nid.HIcon = icon
	tip := windows.StringToUTF16("CloseBy - left-click to open, right-click to quit")
	copy(nid.SzTip[:], tip)
	shellNotify.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
}

func removeTrayIcon(hwnd uintptr) {
	var nid notifyIconData
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = hwnd
	nid.UID = 1
	shellNotify.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
}

func quitApp(hwnd uintptr) {
	if !gQuitting.CompareAndSwap(false, true) {
		return
	}
	if gBridgeMode.Load() {
		dispatchOnUIThread(func() {
			hideReactionOverlayOnUIThread()
			if gVlcHostHWND != 0 {
				showWin.Call(gVlcHostHWND, swHide)
				setWinLong.Call(gVlcHostHWND, gwlpHwndParent, 0)
				gBridgeLastShown = false
			}
			if gReactOverlayHWND != 0 {
				setWinLong.Call(gReactOverlayHWND, gwlpHwndParent, 0)
			}
			if gHWND != 0 {
				postMessage.Call(gHWND, wmClose, 0, 0)
			}
		})
		go func() {
			swapSession(nil)
			closeAllRxTransfers()
			stopManagedVLC()
			gBridgeBrowserMu.Lock()
			cmd := gBridgeBrowserCmd
			gBridgeBrowserMu.Unlock()
			if cmd != nil && cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
			gBridgeStopOnce.Do(func() { close(gBridgeStopCh) })
		}()
		return
	}

	targetHWND := hwnd
	if targetHWND == 0 {
		targetHWND = gHWND
	}
	hideReactionOverlayOnUIThread()
	if gVlcHostHWND != 0 {
		showWin.Call(gVlcHostHWND, swHide)
	}
	if targetHWND != 0 {
		showWin.Call(targetHWND, swHide)
		removeTrayIcon(targetHWND)
	}
	cleanupReactionOverlayOnUIThread()

	go func() {
		swapSession(nil)
		closeAllRxTransfers()
		stopManagedVLC()
		if gView != nil {
			gView.Dispatch(func() {
				if gView != nil {
					gView.Terminate()
				}
				postQuitMessage.Call(0)
			})
			if targetHWND != 0 {
				postMessage.Call(targetHWND, wmNull, 0, 0)
			}
		} else {
			os.Exit(0)
		}
		time.Sleep(2 * time.Second)
		os.Exit(0)
	}()
}

func showTrayMenu(hwnd uintptr) {
	menu, _, _ := createPopup.Call()
	if menu == 0 {
		return
	}
	defer destroyMenu.Call(menu)

	quitText := windows.StringToUTF16("Quit CloseBy")
	appendMenu.Call(menu, mfString, trayQuitID, uintptr(unsafe.Pointer(&quitText[0])))

	var pt point
	getCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	setForeground.Call(hwnd)
	cmd, _, _ := trackPopup.Call(
		menu,
		tpmRightButton|tpmReturnCmd,
		uintptr(pt.X),
		uintptr(pt.Y),
		0,
		hwnd,
		0,
	)
	postMessage.Call(hwnd, wmNull, 0, 0)

	if cmd == trayQuitID {
		quitApp(hwnd)
	}
}

func wndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmDropFiles:
		handleDropFiles(wParam)
		return 0
	case wmMove:
		r, _, _ := callWinProc.Call(origWndProc, hwnd, msg, wParam, lParam)
		if gReactShown {
			renderReactionOverlayOnUIThread()
		}
		return r
	case wmSize:
		r, _, _ := callWinProc.Call(origWndProc, hwnd, msg, wParam, lParam)
		if gWindowReady.Load() {
			evalUI("window.reportVlcViewport && window.reportVlcViewport()")
		}
		return r
	case wmClose:
		quitApp(hwnd)
		return 0
	case wmCommand:
		if wParam&0xffff == trayQuitID {
			quitApp(hwnd)
			return 0
		}
	case wmTrayIcon:
		if lParam == wmLButtonUp {
			showWin.Call(hwnd, swRestore)
			setForeground.Call(hwnd)
		}
		if lParam == wmRButtonUp {
			showTrayMenu(hwnd)
		}
		return 0
	}
	r, _, _ := callWinProc.Call(origWndProc, hwnd, msg, wParam, lParam)
	return r
}

func hookWindow(hwnd uintptr) {
	setWindowIcon(hwnd, gAppIcon)
	addTrayIcon(hwnd)
	dragAcceptFiles.Call(hwnd, 1)
	initEmbeddedVLCHost(hwnd)
	initReactionOverlay(hwnd)
	cb := syscall.NewCallback(wndProc)
	r, _, _ := getWinLong.Call(hwnd, gwlpWndProc)
	origWndProc = r
	setWinLong.Call(hwnd, gwlpWndProc, cb)
}

func setWindowTopmost(hwnd uintptr, topmost bool) {
	if hwnd == 0 {
		return
	}
	insertAfter := hwndNoTopmost
	if topmost {
		insertAfter = hwndTopmost
	}
	setWinPos.Call(hwnd, insertAfter, 0, 0, 0, 0, swpNoMove|swpNoSize|swpShowWindow)
}

func flashTaskbarIfBackground(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	fg, _, _ := getForeground.Call()
	if fg == hwnd {
		return
	}
	fwi := flashWInfo{
		CbSize:  uint32(unsafe.Sizeof(flashWInfo{})),
		HWnd:    hwnd,
		DwFlags: flashwTray | flashwTimerNoFg,
		UCount:  3,
	}
	flashWinEx.Call(uintptr(unsafe.Pointer(&fwi)))
}

func acquireSingleInstance(windowTitle string) (windows.Handle, bool) {
	namePtr, err := windows.UTF16PtrFromString(singleInstanceName)
	if err != nil {
		return 0, true
	}
	h, err := windows.CreateMutex(nil, false, namePtr)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		if h != 0 {
			_ = windows.CloseHandle(h)
		}
		for _, candidate := range []string{windowTitle, "CloseBy"} {
			if titlePtr, tErr := windows.UTF16PtrFromString(candidate); tErr == nil {
				if existing, _, _ := findWindow.Call(0, uintptr(unsafe.Pointer(titlePtr))); existing != 0 {
					showWin.Call(existing, swRestore)
					setForeground.Call(existing)
					break
				}
			}
		}
		return 0, false
	}
	return h, true
}

// ── Startup Diagnostics, Shared UI Bindings & Tier-3 Browser Bridge ───────────

func logStartup(msg string) {
	p := filepath.Join(appDataDir(), "startup.log")
	if st, err := os.Stat(p); err == nil && st.Size() > 64*1024 {
		_ = os.Remove(p)
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return
	}
	_, _ = f.WriteString(fmt.Sprintf("[%s] %s\n", time.Now().Format(time.RFC3339), msg))
	_ = f.Close()
}

func showNativeErrorDialog(title, msg string) {
	tPtr, _ := windows.UTF16PtrFromString(title)
	mPtr, _ := windows.UTF16PtrFromString(msg)
	_, _, _ = messageBoxW.Call(0, uintptr(unsafe.Pointer(mPtr)), uintptr(unsafe.Pointer(tPtr)), mbOK|mbIconError)
}

func createNativeWebView(dataPath string) (w webview.WebView) {
	_ = os.MkdirAll(dataPath, 0700)
	prevGC := debug.SetGCPercent(-1)
	defer debug.SetGCPercent(prevGC)
	defer func() {
		if r := recover(); r != nil {
			logStartup(fmt.Sprintf("panic during webview.NewWithOptions: %v", r))
			w = nil
		}
	}()
	return webview.NewWithOptions(webview.WebViewOptions{
		Debug:    false,
		DataPath: dataPath,
	})
}

func actionSetFullscreen(enable bool) {
	if gView != nil {
		gView.Dispatch(func() {
			fs := setBorderlessFullscreen(gHWND, enable)
			if gView != nil {
				gView.Eval(fmt.Sprintf("applyFullscreenUI(%t)", fs))
			}
		})
		return
	}
	evalUI(fmt.Sprintf("applyFullscreenUI(%t)", enable))
}

func actionCleanLegacyVLCRC() {
	go func() {
		if err := cleanLegacyVLCRC(); err != nil {
			evalUI(fmt.Sprintf("legacyVlcNotice(true,%s)", jsStr("Could not clean vlcrc: "+err.Error())))
			return
		}
		evalUI("legacyVlcNotice(false,'Legacy VLC HTTP password removed. Restart VLC if open.')")
	}()
}

func actionSetShareFilename(enabled bool) {
	setShareFilename(enabled)
	if sess := currentSession(); sess != nil {
		go sendLocalStatus(sess)
	}
}

func actionCreateRoom() {
	code, err := generateRoomKey()
	if err != nil {
		evalUI(fmt.Sprintf("showError(%s)", jsStr("Failed to generate secure room code")))
		return
	}
	go connectAndSync(code, true, false, "", "")
}

func actionCancelJoin() {
	if sess := currentSession(); sess != nil && !sess.admitted.Load() {
		_ = sess.writeText([]byte(`{"type":"leave"}`))
		clearSessionIfMatch(sess)
	}
	evalUI("joinWaitingState(false,'','')")
}

func actionAdmitGuest(seatID string) {
	go func() {
		if sess := currentSession(); sess != nil {
			_ = sendHostDecision(sess, true, seatID)
		}
	}()
}

func actionDeclineGuest(seatID string) {
	go func() {
		if sess := currentSession(); sess != nil {
			_ = sendHostDecision(sess, false, seatID)
		}
	}()
}

func actionLeaveRoom() {
	clearRoomCache()
	if sess := currentSession(); sess != nil {
		_ = sess.writeText([]byte(`{"type":"leave"}`))
	}
	swapSession(nil)
	closeAllRxTransfers()
	setVlcDuckState(false)
	prefMu.Lock()
	userPinned = false
	prefMu.Unlock()
	dispatchOnUIThread(func() {
		if gView != nil {
			_ = setBorderlessFullscreen(gHWND, false)
		}
		if gHWND != 0 {
			setWindowTopmost(gHWND, false)
			fitWindowToWorkArea(gHWND, theaterWinWidth, theaterWinHeight)
		}
	})
	evalUI("applyFullscreenUI(false)")
	evalUI("applyMiniMode(false)")
	evalUI("relayStatus(false)")
	evalUI("show('sHome')")
}

func actionReady() {
	if sess := currentSession(); sess != nil {
		if err := writeSyncEvent(sess, syncEvent{Type: "ready"}); err != nil {
			evalUI("syncNotice(false,'Offline — reconnecting to relay server...')")
		}
	}
}

func actionSyncNow() {
	go func() {
		sess := currentSession()
		if sess == nil {
			evalUI("syncNotice(false,'Join or create a room first.')")
			return
		}
		if err := writeSyncEvent(sess, syncEvent{Type: "sync_request"}); err != nil {
			evalUI("syncNotice(false,'Cannot sync yet — reconnecting to relay server...')")
			return
		}
		evalUI("syncPending()")
		sendLocalStatus(sess)
	}()
}

func actionSendChat(rawText string) {
	go func() {
		text := trimRunes(rawText, maxChatRunes)
		if text == "" {
			return
		}
		sess := currentSession()
		if sess == nil {
			evalUI("chatNotice('Join or create a room before chatting.')")
			return
		}
		if err := writeSyncEvent(sess, syncEvent{Type: "chat", Text: text}); err != nil {
			evalUI("chatNotice('Offline — message not sent while reconnecting.')")
			return
		}
		evalUI(fmt.Sprintf("chatMessage('sent',%s,%s)", jsStr(text), jsStr(time.Now().Format("15:04"))))
	}()
}

func actionSendReaction(rawEmoji string) {
	go func() {
		emoji := trimRunes(rawEmoji, maxReactionRunes)
		if emoji == "" {
			return
		}
		sess := currentSession()
		if sess == nil {
			evalUI(fmt.Sprintf("showReaction('sent',%s)", jsStr(emoji)))
			return
		}
		if err := writeSyncEvent(sess, syncEvent{Type: "react", Text: emoji}); err != nil {
			evalUI("chatNotice('Offline — reaction not sent while reconnecting.')")
			return
		}
		evalUI(fmt.Sprintf("showReaction('sent',%s)", jsStr(emoji)))
	}()
}

func actionSendGame(rawJSON string) {
	go func() {
		if len(rawJSON) == 0 || len(rawJSON) > maxGamePayloadBytes || !json.Valid([]byte(rawJSON)) {
			return
		}
		sess := currentSession()
		if sess == nil {
			evalUI("gameNotice('Join or create a room first to play with your partner.')")
			return
		}
		if err := writeSyncEvent(sess, syncEvent{Type: "game", Payload: rawJSON}); err != nil {
			evalUI("gameNotice('Offline — move not sent while reconnecting.')")
		}
	}()
}

func actionSendRTC(rawJSON string) {
	go func() {
		if len(rawJSON) == 0 || len(rawJSON) > maxRTCPayloadBytes || !json.Valid([]byte(rawJSON)) {
			return
		}
		sess := currentSession()
		if sess == nil {
			return
		}
		_ = writeSyncEvent(sess, syncEvent{Type: "rtc", Payload: rawJSON})
	}()
}

func actionSendCamFrame(dataURL string) {
	go func() {
		if !isAllowedCamDataURL(dataURL) {
			return
		}
		sess := currentSession()
		if sess == nil {
			return
		}
		_ = writeSyncEvent(sess, syncEvent{Type: "cam_frame", Payload: dataURL})
	}()
}

func actionUpdateWindowLayout(mini bool) {
	prefMu.Lock()
	userPinned = mini
	pinned := userPinned
	prefMu.Unlock()

	dispatchOnUIThread(func() {
		if mini {
			if gView != nil {
				_ = setBorderlessFullscreen(gHWND, false)
			}
			if gVlcHostHWND != 0 {
				showWin.Call(gVlcHostHWND, swHide)
				gBridgeLastShown = false
			}
			if gView != nil {
				gView.SetSize(miniWinWidth, miniWinHeight, webview.HintNone)
			} else if gHWND != 0 {
				fitWindowToWorkArea(gHWND, miniWinWidth, miniWinHeight)
			}
			if gHWND != 0 {
				setWindowTopmost(gHWND, true)
			}
		} else if gHWND != 0 {
			setWindowTopmost(gHWND, pinned)
			fitWindowToWorkArea(gHWND, theaterWinWidth, theaterWinHeight)
		}
	})
	evalUI("applyFullscreenUI(false)")
	evalUI(fmt.Sprintf("applyMiniMode(%t)", mini))
}

func actionSetAlwaysOnTop(pinned bool) {
	prefMu.Lock()
	userPinned = pinned
	prefMu.Unlock()
	dispatchOnUIThread(func() {
		if gHWND != 0 {
			setWindowTopmost(gHWND, pinned)
		}
	})
	evalUI(fmt.Sprintf("applyPinState(%t)", pinned))
}

func actionSendChunk(rawJSON string) {
	go func() {
		if len(rawJSON) == 0 || len(rawJSON) > maxChunkPayloadBytes || !json.Valid([]byte(rawJSON)) {
			return
		}
		sess := currentSession()
		if sess == nil {
			return
		}
		_ = writeSyncEvent(sess, syncEvent{Type: "chunk", Payload: rawJSON})
	}()
}

func registerNativeBindings(w webview.WebView) {
	w.Bind("go_launchVLC", func() { go launchSafeVLC() })
	w.Bind("go_pickMovieFile", func() { go pickAndLoadMovie() })
	w.Bind("go_pickSubtitleFile", func() { go pickAndLoadSubtitle() })
	w.Bind("go_setVlcMode", func(embedded bool) { go switchVLCMode(embedded) })
	w.Bind("go_seekLocal", func(sec float64) { go seekLocalAndSync(sec) })
	w.Bind("go_setVlcVolume", func(pct int) { go setUserVlcVolume(pct) })
	w.Bind("go_setVlcDuck", func(ducked bool) { go setVlcDuckState(ducked) })
	w.Bind("go_setAudioTrack", func(trackID int) { go vlcCommand(fmt.Sprintf("command=audio_track&val=%d", trackID)) })
	w.Bind("go_setSubtitleTrack", func(trackID int) { go vlcCommand(fmt.Sprintf("command=subtitle_track&val=%d", trackID)) })
	w.Bind("go_setSubDelay", func(sec float64) { go setVlcSubDelay(sec) })
	w.Bind("go_setSyncOffset", func(sec float64) { setSyncOffset(sec) })
	w.Bind("go_pauseVLC", func() { go pauseVLCIfPlaying() })
	w.Bind("go_syncViewport", func(x, y, width, height, vw, vh float64, vis bool) { updateVlcViewport(x, y, width, height, vw, vh, vis, 1.0) })
	w.Bind("go_setFullscreen", actionSetFullscreen)
	w.Bind("go_cleanLegacyVLCRC", actionCleanLegacyVLCRC)
	w.Bind("go_setShareFilename", actionSetShareFilename)
	w.Bind("go_setCacheRoom", func(enabled bool) { setCacheRoomEnabled(enabled) })
	w.Bind("go_createRoom", actionCreateRoom)
	w.Bind("go_joinRoom", func(code, nickname string) { go connectAndSync(code, false, false, "", nickname) })
	w.Bind("go_cancelJoin", actionCancelJoin)
	w.Bind("go_admitGuest", actionAdmitGuest)
	w.Bind("go_declineGuest", actionDeclineGuest)
	w.Bind("go_leaveRoom", actionLeaveRoom)
	w.Bind("go_quit", func() { quitApp(gHWND) })
	w.Bind("go_ready", actionReady)
	w.Bind("go_syncNow", actionSyncNow)
	w.Bind("go_togglePlayPause", func() { go toggleLocalPlayPause() })
	w.Bind("go_sendChat", actionSendChat)
	w.Bind("go_sendReaction", actionSendReaction)
	w.Bind("go_spawnScreenReaction", func(w, h int, bgraB64 string) { go spawnScreenReaction(w, h, bgraB64) })
	w.Bind("go_sendGame", actionSendGame)
	w.Bind("go_sendRTC", actionSendRTC)
	w.Bind("go_sendCamFrame", actionSendCamFrame)
	w.Bind("go_updateWindowLayout", actionUpdateWindowLayout)
	w.Bind("go_setAlwaysOnTop", actionSetAlwaysOnTop)
	w.Bind("go_reconnectRelay", func() {
		if sess := currentSession(); sess != nil {
			go sess.forceReconnect()
		}
	})
	w.Bind("go_setHandoffStandby", func(standby bool) {
		if sess := currentSession(); sess != nil {
			go sess.setStandby(standby)
		}
	})
	w.Bind("go_sendChunk", actionSendChunk)
	w.Bind("go_getXferToken", func() string { return gLocalAPIToken })
	w.Bind("go_xferBeginSave", func(xferID, rawName string, totalSize float64) {
		go beginSaveTransfer(xferID, rawName, int64(math.Round(totalSize)))
	})
	w.Bind("go_xferFinishSave", func(xferID string, commit bool) string { return finishSaveTransfer(xferID, commit) })
	w.Bind("go_loadSavedMedia", func(path string) { go loadDroppedFile(path) })
}

func rpcArgString(args []json.RawMessage, idx int) string {
	if idx < 0 || idx >= len(args) {
		return ""
	}
	var v string
	if json.Unmarshal(args[idx], &v) == nil {
		return v
	}
	return ""
}

func rpcArgBool(args []json.RawMessage, idx int) bool {
	if idx < 0 || idx >= len(args) {
		return false
	}
	var v bool
	if json.Unmarshal(args[idx], &v) == nil {
		return v
	}
	return false
}

func rpcArgFloat(args []json.RawMessage, idx int) float64 {
	if idx < 0 || idx >= len(args) {
		return 0
	}
	var v float64
	if json.Unmarshal(args[idx], &v) == nil {
		return v
	}
	return 0
}

func rpcArgInt(args []json.RawMessage, idx int) int {
	return int(math.Round(rpcArgFloat(args, idx)))
}

func dispatchGoBinding(fn string, args []json.RawMessage) (any, bool) {
	switch fn {
	case "go_launchVLC":
		go launchSafeVLC()
	case "go_pickMovieFile":
		go pickAndLoadMovie()
	case "go_pickSubtitleFile":
		go pickAndLoadSubtitle()
	case "go_setVlcMode":
		go switchVLCMode(rpcArgBool(args, 0))
	case "go_seekLocal":
		go seekLocalAndSync(rpcArgFloat(args, 0))
	case "go_setVlcVolume":
		go setUserVlcVolume(rpcArgInt(args, 0))
	case "go_setVlcDuck":
		go setVlcDuckState(rpcArgBool(args, 0))
	case "go_setAudioTrack":
		go vlcCommand(fmt.Sprintf("command=audio_track&val=%d", rpcArgInt(args, 0)))
	case "go_setSubtitleTrack":
		go vlcCommand(fmt.Sprintf("command=subtitle_track&val=%d", rpcArgInt(args, 0)))
	case "go_setSubDelay":
		go setVlcSubDelay(rpcArgFloat(args, 0))
	case "go_setSyncOffset":
		setSyncOffset(rpcArgFloat(args, 0))
	case "go_pauseVLC":
		go pauseVLCIfPlaying()
	case "go_syncViewport":
		dpr := rpcArgFloat(args, 7)
		if dpr <= 0 {
			dpr = 1.0
		}
		updateVlcViewport(
			rpcArgFloat(args, 0), rpcArgFloat(args, 1), rpcArgFloat(args, 2), rpcArgFloat(args, 3),
			rpcArgFloat(args, 4), rpcArgFloat(args, 5), rpcArgBool(args, 6), dpr,
		)
	case "go_setFullscreen":
		actionSetFullscreen(rpcArgBool(args, 0))
	case "go_cleanLegacyVLCRC":
		actionCleanLegacyVLCRC()
	case "go_setShareFilename":
		actionSetShareFilename(rpcArgBool(args, 0))
	case "go_setCacheRoom":
		setCacheRoomEnabled(rpcArgBool(args, 0))
	case "go_createRoom":
		actionCreateRoom()
	case "go_joinRoom":
		go connectAndSync(rpcArgString(args, 0), false, false, "", rpcArgString(args, 1))
	case "go_cancelJoin":
		actionCancelJoin()
	case "go_admitGuest":
		actionAdmitGuest(rpcArgString(args, 0))
	case "go_declineGuest":
		actionDeclineGuest(rpcArgString(args, 0))
	case "go_leaveRoom":
		actionLeaveRoom()
	case "go_quit":
		quitApp(0)
	case "go_ready":
		actionReady()
	case "go_syncNow":
		actionSyncNow()
	case "go_togglePlayPause":
		go toggleLocalPlayPause()
	case "go_sendChat":
		actionSendChat(rpcArgString(args, 0))
	case "go_sendReaction":
		actionSendReaction(rpcArgString(args, 0))
	case "go_spawnScreenReaction":
		go spawnScreenReaction(rpcArgInt(args, 0), rpcArgInt(args, 1), rpcArgString(args, 2))
	case "go_sendGame":
		actionSendGame(rpcArgString(args, 0))
	case "go_sendRTC":
		actionSendRTC(rpcArgString(args, 0))
	case "go_sendCamFrame":
		actionSendCamFrame(rpcArgString(args, 0))
	case "go_updateWindowLayout":
		actionUpdateWindowLayout(rpcArgBool(args, 0))
	case "go_setAlwaysOnTop":
		actionSetAlwaysOnTop(rpcArgBool(args, 0))
	case "go_reconnectRelay":
		if sess := currentSession(); sess != nil {
			go sess.forceReconnect()
		}
	case "go_setHandoffStandby":
		if sess := currentSession(); sess != nil {
			go sess.setStandby(rpcArgBool(args, 0))
		}
	case "go_sendChunk":
		actionSendChunk(rpcArgString(args, 0))
	case "go_getXferToken":
		return gLocalAPIToken, true
	case "go_xferBeginSave":
		go beginSaveTransfer(rpcArgString(args, 0), rpcArgString(args, 1), int64(math.Round(rpcArgFloat(args, 2))))
	case "go_xferFinishSave":
		return finishSaveTransfer(rpcArgString(args, 0), rpcArgBool(args, 1)), true
	case "go_loadSavedMedia":
		go loadDroppedFile(rpcArgString(args, 0))
	default:
		return nil, false
	}
	return nil, true
}

const bridgeClientJS = `(function(){
  try {
    if (window.location && window.location.search && window.location.search.indexOf('tok=') !== -1) {
      history.replaceState(null, '', '/');
    }
  } catch (_) {}

  var names = [
    'go_launchVLC','go_pickMovieFile','go_pickSubtitleFile','go_setVlcMode','go_seekLocal',
    'go_setVlcVolume','go_setVlcDuck','go_setAudioTrack','go_setSubtitleTrack','go_setSubDelay',
    'go_setSyncOffset','go_pauseVLC','go_syncViewport','go_setFullscreen','go_cleanLegacyVLCRC',
    'go_setShareFilename','go_setCacheRoom','go_createRoom','go_joinRoom','go_cancelJoin',
    'go_admitGuest','go_declineGuest','go_leaveRoom',
    'go_quit','go_ready','go_syncNow','go_togglePlayPause','go_sendChat','go_sendReaction',
    'go_spawnScreenReaction','go_sendGame','go_sendRTC','go_sendCamFrame','go_updateWindowLayout',
    'go_setAlwaysOnTop','go_reconnectRelay','go_setHandoffStandby','go_sendChunk','go_getXferToken',
    'go_xferBeginSave','go_xferFinishSave','go_loadSavedMedia'
  ];

  function callRpc(fn, args) {
    return fetch('/api/ui-rpc', {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ fn: fn, args: args })
    }).then(function(r) {
      if (!r.ok) return undefined;
      return r.json().then(function(d) { return d ? d.res : undefined; });
    }).catch(function() { return undefined; });
  }

  for (var i = 0; i < names.length; i++) {
    (function(fn) {
      window[fn] = function() {
        var args = Array.prototype.slice.call(arguments);
        if (fn === 'go_syncViewport') {
          args.push(window.devicePixelRatio || 1);
        }
        if (fn === 'go_setFullscreen') {
          try {
            if (args[0]) {
              if (!document.fullscreenElement && document.documentElement.requestFullscreen) {
                document.documentElement.requestFullscreen().catch(function(){});
              }
            } else if (document.fullscreenElement && document.exitFullscreen) {
              document.exitFullscreen().catch(function(){});
            }
          } catch (_) {}
        }
        return callRpc(fn, args);
      };
    })(names[i]);
  }

  function runGlobalJS(code) {
    if (!code) return;
    try {
      var s = document.createElement('script');
      s.textContent = 'try{' + String(code) + '}catch(_){}';
      (document.head || document.documentElement).appendChild(s);
      s.remove();
    } catch (_) {}
  }

  function connectBridgeWS() {
    var proto = window.location.protocol === 'https:' ? 'wss://' : 'ws://';
    var ws;
    try {
      ws = new WebSocket(proto + window.location.host + '/api/ui-ws');
    } catch (_) {
      setTimeout(connectBridgeWS, 800);
      return;
    }
    ws.onmessage = function(ev) {
      runGlobalJS(ev.data);
    };
    ws.onclose = function() {
      setTimeout(connectBridgeWS, 700);
    };
  }

  function nudgeViewport() {
    if (typeof window.reportVlcViewport === 'function') {
      requestAnimationFrame(window.reportVlcViewport);
    }
  }
  document.addEventListener('fullscreenchange', nudgeViewport);
  document.addEventListener('visibilitychange', nudgeViewport);
  window.addEventListener('focus', nudgeViewport);

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', connectBridgeWS, { once: true });
  } else {
    connectBridgeWS();
  }
})();`

func handleBridgeJS(w http.ResponseWriter, r *http.Request) {
	if !gBridgeMode.Load() || r.Method != http.MethodGet || !isLocalReqAuthed(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write([]byte(bridgeClientJS))
}

func handleUIRPC(w http.ResponseWriter, r *http.Request) {
	if !gBridgeMode.Load() || r.Method != http.MethodPost || !isLocalReqAuthed(r) || !isAllowedLocalOrigin(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxUIRPCBytes+1))
	if err != nil || len(body) > maxUIRPCBytes {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var req struct {
		Fn   string            `json:"fn"`
		Args []json.RawMessage `json:"args"`
	}
	if json.Unmarshal(body, &req) != nil || req.Fn == "" {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	res, ok := dispatchGoBinding(req.Fn, req.Args)
	if !ok {
		http.Error(w, "unknown binding", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "res": res})
}

func handleUIWS(w http.ResponseWriter, r *http.Request) {
	if !gBridgeMode.Load() || !isLocalReqAuthed(r) || !isAllowedLocalOrigin(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	upgrader := websocket.Upgrader{
		ReadBufferSize:  4096,
		WriteBufferSize: 4096,
		CheckOrigin:     isAllowedLocalOrigin,
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	bc := &bridgeClient{conn: conn}

	gBridgeMu.Lock()
	gBridgeClients[bc] = struct{}{}
	gBridgeHadClient = true
	initScripts := append([]string(nil), gBridgeInitJS...)
	queued := append([]string(nil), gBridgeQueue...)
	gBridgeQueue = nil
	gBridgeMu.Unlock()

	for _, js := range initScripts {
		if err := bc.sendJS(js); err != nil {
			break
		}
	}
	for _, js := range queued {
		if err := bc.sendJS(js); err != nil {
			break
		}
	}

	defer func() {
		gBridgeMu.Lock()
		delete(gBridgeClients, bc)
		gBridgeMu.Unlock()
		_ = conn.Close()
	}()

	conn.SetReadLimit(4096)
	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			return
		}
	}
}

func buildLocalServer(bridge bool, windowTitle string) (string, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	port := listener.Addr().(*net.TCPAddr).Port
	uiURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	gBridgeOrigin = uiURL

	tokBytes := make([]byte, 32)
	_, _ = rand.Read(tokBytes)
	gLocalAPIToken = hex.EncodeToString(tokBytes)

	bridgeHTML := strings.Replace(htmlUI, "<title>CloseBy</title>", "<title>"+windowTitle+"</title>", 1)
	bridgeHTML = strings.Replace(bridgeHTML, "</head>", `<script src="/api/bridge.js"></script></head>`, 1)

	mux := http.NewServeMux()
	mux.HandleFunc("/api/xfer/chunk", handleXferChunkHTTP)
	if bridge {
		mux.HandleFunc("/api/bridge.js", handleBridgeJS)
		mux.HandleFunc("/api/ui-rpc", handleUIRPC)
		mux.HandleFunc("/api/ui-ws", handleUIWS)
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if bridge {
			if tok := r.URL.Query().Get("tok"); isLocalTokenMatch(tok) {
				http.SetCookie(w, &http.Cookie{
					Name:     "closeby_auth",
					Value:    gLocalAPIToken,
					Path:     "/",
					HttpOnly: true,
					SameSite: http.SameSiteStrictMode,
				})
			} else if !isLocalReqAuthed(r) {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if bridge {
			w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; media-src 'self' data: blob: mediastream:; connect-src 'self' ws://127.0.0.1:*; worker-src 'self' blob:;")
			_, _ = w.Write([]byte(bridgeHTML))
			return
		}
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; img-src 'self' data: blob:; media-src 'self' data: blob: mediastream:; connect-src 'self'; worker-src 'self' blob:;")
		_, _ = w.Write([]byte(htmlUI))
	})
	go func() { _ = http.Serve(listener, mux) }()
	return uiURL, nil
}

func findChromiumAppBrowser() (string, error) {
	candidates := []string{
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Google", "Chrome", "Application", "chrome.exe"),
	}
	for _, c := range candidates {
		if c == "" {
			continue
		}
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c, nil
		}
	}
	for _, exeName := range []string{"msedge.exe", "chrome.exe"} {
		if p, err := exec.LookPath(exeName); err == nil {
			return p, nil
		}
		for _, root := range []registry.Key{registry.LOCAL_MACHINE, registry.CURRENT_USER} {
			k, err := registry.OpenKey(root, `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\`+exeName, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			val, _, gErr := k.GetStringValue("")
			_ = k.Close()
			if gErr == nil && val != "" {
				if info, sErr := os.Stat(val); sErr == nil && !info.IsDir() {
					return val, nil
				}
			}
		}
	}
	return "", errors.New("neither Microsoft Edge nor Google Chrome was found")
}

func runNativeWebViewApp(windowTitle string) {
	initEnvVLCConfig()

	if icoPath, err := makeHeartIcon(); err == nil {
		gAppIcon = loadIconFromFile(icoPath)
	}

	uiURL, err := buildLocalServer(false, windowTitle)
	if err != nil {
		logStartup("local server listen error: " + err.Error())
		os.Exit(1)
	}

	profileDir := filepath.Join(appDataDir(), webviewProfileDirName)
	w := createNativeWebView(profileDir)
	if w == nil {
		logStartup("webview.NewWithOptions returned nil (DataPath=" + profileDir + ")")
		os.Exit(1)
	}
	defer func() {
		gView = nil
		swapSession(nil)
		closeAllRxTransfers()
		stopManagedVLC()
		cleanupReactionOverlayOnUIThread()
		if gHWND != 0 {
			removeTrayIcon(gHWND)
		}
		w.Destroy()
	}()
	gView = w

	w.SetTitle(windowTitle)
	w.SetSize(theaterWinWidth, theaterWinHeight, webview.HintNone)

	iceConfigJSON := buildICEServersJSON()
	registerNativeBindings(w)

	w.Navigate(uiURL)

	w.Dispatch(func() {
		gHWND = uintptr(w.Window())
		hookWindow(gHWND)
		fitWindowToWorkArea(gHWND, theaterWinWidth, theaterWinHeight)
		gWindowReady.Store(true)
		if readyPath := strings.TrimSpace(os.Getenv("CLOSEBY_READY_FILE")); readyPath != "" {
			_ = os.WriteFile(readyPath, []byte("ok"), 0600)
		}
		evalUI(fmt.Sprintf("setIceConfig(%s)", jsStr(iceConfigJSON)))
		evalUI(fmt.Sprintf("applyVlcModeUI(%t)", getEmbeddedMode()))
		if hasLegacyVLCRC() {
			evalUI("legacyVlcNotice(true,'Old insecure VLC password found in vlcrc.')")
		}
	})

	go func() {
		time.Sleep(850 * time.Millisecond)
		if cached, ok := loadRoomCache(); ok {
			connectAndSync(cached.RoomKey, cached.IsHost, true, cached.SeatID, cached.Nickname)
		}
	}()

	go watchVLC()
	go runReactionOverlayLoop()

	w.Run()
}

func runSupervisedNativeChild(modeArg string) bool {
	exePath, err := os.Executable()
	if err != nil {
		logStartup("os.Executable failed: " + err.Error())
		return false
	}
	readyPath := filepath.Join(appDataDir(), fmt.Sprintf(".ready-%d-%s", os.Getpid(), strings.TrimLeft(modeArg, "-")))
	_ = os.Remove(readyPath)
	defer func() { _ = os.Remove(readyPath) }()

	var errBuf bytes.Buffer
	cmd := exec.Command(exePath, modeArg)
	cmd.Env = append(os.Environ(), "CLOSEBY_READY_FILE="+readyPath)
	cmd.Stderr = &errBuf

	startedAt := time.Now()
	if err := cmd.Start(); err != nil {
		logStartup(fmt.Sprintf("failed to start %s child: %v", modeArg, err))
		return false
	}

	waitDone := make(chan error, 1)
	go func() {
		waitDone <- cmd.Wait()
	}()

	watchdog := time.NewTimer(12 * time.Second)
	defer watchdog.Stop()

	var waitErr error
	timedOut := false
	for {
		select {
		case waitErr = <-waitDone:
			goto done
		case <-watchdog.C:
			if _, stErr := os.Stat(readyPath); stErr == nil {
				// Child initialized cleanly; wait normally until user closes it.
				waitErr = <-waitDone
				goto done
			}
			timedOut = true
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
			waitErr = <-waitDone
			goto done
		}
	}

done:
	_, readyErr := os.Stat(readyPath)
	wasReady := readyErr == nil
	if !timedOut && wasReady && (waitErr == nil || time.Since(startedAt) >= 4*time.Second) {
		return true
	}

	stderrSnippet := strings.TrimSpace(errBuf.String())
	if len(stderrSnippet) > 1500 {
		stderrSnippet = stderrSnippet[:1500]
	}
	logStartup(fmt.Sprintf(
		"child %s failed (ready=%t, timedOut=%t, elapsed=%s, err=%v): %s",
		modeArg, wasReady, timedOut, time.Since(startedAt).Round(time.Millisecond), waitErr, stderrSnippet,
	))
	return false
}

func runBrowserAppFallback(windowTitle string) {
	gBridgeMode.Store(true)
	initEnvVLCConfig()

	stopBridgeHost := startBridgeHostLoop(windowTitle)
	defer stopBridgeHost()

	uiURL, err := buildLocalServer(true, windowTitle)
	if err != nil {
		logStartup("bridge server listen error: " + err.Error())
		showNativeErrorDialog("CloseBy — Startup Error", "Could not start local UI server:\n"+err.Error())
		return
	}

	iceConfigJSON := buildICEServersJSON()
	initScripts := []string{
		fmt.Sprintf("document.title=%s", jsStr(windowTitle)),
		fmt.Sprintf("setIceConfig(%s)", jsStr(iceConfigJSON)),
		fmt.Sprintf("applyVlcModeUI(%t)", getEmbeddedMode()),
	}
	if hasLegacyVLCRC() {
		initScripts = append(initScripts, "legacyVlcNotice(true,'Old insecure VLC password found in vlcrc.')")
	}
	gBridgeMu.Lock()
	gBridgeInitJS = initScripts
	gBridgeMu.Unlock()

	browserPath, err := findChromiumAppBrowser()
	if err != nil {
		msg := "WebView2 could not start and neither Microsoft Edge nor Google Chrome was found.\n\nInstall Microsoft Edge WebView2 Runtime or Microsoft Edge, then relaunch CloseBy.\n\nDiagnostics: " + filepath.Join(appDataDir(), "startup.log")
		logStartup("Tier 3 browser fallback unavailable: " + err.Error())
		showNativeErrorDialog("CloseBy — Startup Error", msg)
		return
	}

	browserProfile := filepath.Join(appDataDir(), appBrowserProfileName)
	_ = os.MkdirAll(browserProfile, 0700)
	launchURL := uiURL + "/?tok=" + gLocalAPIToken

	cmd := exec.Command(
		browserPath,
		"--app="+launchURL,
		"--user-data-dir="+browserProfile,
		fmt.Sprintf("--window-size=%d,%d", theaterWinWidth, theaterWinHeight),
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-extensions",
		"--disable-background-mode",
	)
	if err := cmd.Start(); err != nil {
		logStartup("Tier 3 browser launch failed: " + err.Error())
		showNativeErrorDialog("CloseBy — Startup Error", "Failed to launch desktop window:\n"+err.Error())
		return
	}

	gBridgeBrowserMu.Lock()
	gBridgeBrowserCmd = cmd
	gBridgeBrowserMu.Unlock()

	defer func() {
		swapSession(nil)
		closeAllRxTransfers()
		stopManagedVLC()
	}()

	go func() {
		for i := 0; i < 40; i++ {
			time.Sleep(150 * time.Millisecond)
			if cnt, _ := bridgeClientCount(); cnt > 0 {
				break
			}
		}
		if cached, ok := loadRoomCache(); ok {
			connectAndSync(cached.RoomKey, cached.IsHost, true, cached.SeatID, cached.Nickname)
		}
	}()

	go watchVLC()
	go runReactionOverlayLoop()

	procDone := make(chan struct{})
	startedAt := time.Now()
	go func() {
		_ = cmd.Wait()
		close(procDone)
	}()

	// Unified shutdown watcher: exits immediately on quitApp, normal browser exit,
	// tracked window destruction, or UI WebSocket disconnect (even if Edge stays in background).
	var lastDisconnect time.Time
	deadline := time.Now().Add(20 * time.Second)
	tk := time.NewTicker(250 * time.Millisecond)
	defer tk.Stop()
	for {
		select {
		case <-gBridgeStopCh:
			return
		case <-procDone:
			procDone = nil
			if time.Since(startedAt) >= 2*time.Second {
				return
			}
		case <-tk.C:
			cnt, had := bridgeClientCount()
			if cnt > 0 {
				lastDisconnect = time.Time{}
				continue
			}
			if !had {
				if time.Now().After(deadline) {
					return
				}
				continue
			}
			if lastDisconnect.IsZero() {
				lastDisconnect = time.Now()
			} else if time.Since(lastDisconnect) >= 2*time.Second {
				return
			}
		}
	}
}

// ── Main ──────────────────────────────────────────────────────────────────────

func main() {
	runtime.LockOSThread()

	isChildNative := false
	for _, a := range os.Args[1:] {
		if a == argNativeWV2 || a == argNativeWV2Fresh {
			isChildNative = true
			break
		}
	}

	windowTitle := "CloseBy · theater (" + appVersion + ")"
	if isChildNative {
		runNativeWebViewApp(windowTitle)
		return
	}

	mutexHandle, ok := acquireSingleInstance(windowTitle)
	if !ok {
		return
	}
	if mutexHandle != 0 {
		defer func() { _ = windows.CloseHandle(mutexHandle) }()
	}

	if strings.EqualFold(strings.TrimSpace(os.Getenv("CLOSEBY_UI_MODE")), "browser") {
		runBrowserAppFallback(windowTitle)
		return
	}

	// Tier 1: Crash-isolated native WebView2 child
	if runSupervisedNativeChild(argNativeWV2) {
		return
	}

	// Tier 2: Wipe %LOCALAPPDATA%\CloseBy\webview2-profile and retry once
	profileDir := filepath.Join(appDataDir(), webviewProfileDirName)
	logStartup("Tier 1 native WebView2 failed; wiping profile and retrying Tier 2: " + profileDir)
	_ = os.RemoveAll(profileDir)
	if runSupervisedNativeChild(argNativeWV2Fresh) {
		return
	}

	// Tier 3: Borderless Edge/Chrome --app desktop window bridged to Go backend
	logStartup("Tier 2 native WebView2 failed; launching Tier 3 borderless Edge/Chrome fallback")
	runBrowserAppFallback(windowTitle)
}

func fmtTime(secs float64) string {
	s := int(math.Round(clampMediaTime(secs)))
	return fmt.Sprintf("%d:%02d:%02d", s/3600, (s%3600)/60, s%60)
}

// ── HTML UI (Google Meet-Style Dark Theater + Anti-Echo Pipeline) ─────────────

const htmlUI = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="UTF-8">
<title>CloseBy</title>
<style>
  * { margin:0; padding:0; box-sizing:border-box; -webkit-tap-highlight-color:transparent; }
  html, body { width:100%; height:100%; overflow:hidden; }

  :root {
    --bg-root:     #0f1117;
    --bg-surface:  #181b24;
    --bg-elevated: #202431;
    --bg-tile:     #0a0c12;
    --border:      rgba(255, 255, 255, 0.09);
    --border-soft: rgba(255, 255, 255, 0.06);
    --text:        #f3f4f6;
    --text-muted:  #9ca3af;
    --pink:        #ec4899;
    --pink-dark:   #db2777;
    --purple:      #a855f7;
    --purple-dark: #7e22ce;
    --green:       #22c55e;
    --amber:       #f59e0b;
    --red:         #ef4444;
    --teal:        #14b8a6;
    --sidebar-w:   360px;
		--tiles-h:     260px;
  }

  /* Room Theme 2: Warm Cinema Amber */
  body.theme-amber {
    --bg-root:     #14100d;
    --bg-surface:  #1d1713;
    --bg-elevated: #271f19;
    --bg-tile:     #0d0a08;
    --pink:        #f59e0b;
    --pink-dark:   #d97706;
    --purple:      #fb7185;
    --purple-dark: #be123c;
  }

  /* Room Theme 3: Pure OLED Black */
  body.theme-oled {
    --bg-root:     #000000;
    --bg-surface:  #08090c;
    --bg-elevated: #12141b;
    --bg-tile:     #000000;
    --border:      rgba(255, 255, 255, 0.11);
    --border-soft: rgba(255, 255, 255, 0.07);
  }

  body {
    font-family: 'Segoe UI', -apple-system, BlinkMacSystemFont, sans-serif;
    background: var(--bg-root);
    color: var(--text);
    display: flex;
    flex-direction: column;
    user-select: none;
    -webkit-user-select: none;
  }

  button, select, input { font-family: inherit; }

  .dot { width: 8px; height: 8px; border-radius: 50%; background: #6b7280; flex: 0 0 auto; }
  .ok .dot  { background: var(--green); box-shadow: 0 0 8px rgba(34,197,94,0.55); }
  .err .dot { background: var(--amber); animation: pulse 1.6s infinite; }

  @keyframes pulse { 0%,100%{opacity:1} 50%{opacity:.45} }
  .pulse { animation: pulse 2s infinite; }

  /* Screens */
  .screen { display: none; width: 100%; height: 100%; }
  .screen.on { display: flex; }

  /* Lobby & Join Centered Card Layout */
  .lobby-shell {
    width: 100%;
    height: 100%;
    overflow-y: auto;
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 20px;
    background: radial-gradient(circle at 50% 0%, rgba(168,85,247,0.16), var(--bg-root) 62%);
  }
  .lobby-card {
    width: 100%;
    max-width: 440px;
    background: var(--bg-surface);
    border: 1px solid var(--border);
    border-radius: 20px;
    padding: 22px 24px 18px;
    display: flex;
    flex-direction: column;
    align-items: center;
    position: relative;
    box-shadow: 0 24px 60px rgba(0, 0, 0, 0.5);
  }
  .sec-badge {
    position: absolute;
    top: 16px;
    left: 18px;
    font-size: 9px;
    font-weight: 800;
    color: #4ade80;
    background: rgba(34, 197, 94, 0.14);
    border: 1px solid rgba(34, 197, 94, 0.28);
    padding: 4px 8px;
    border-radius: 999px;
    letter-spacing: 0.4px;
  }
  .help-trigger {
    position: absolute;
    top: 14px;
    right: 16px;
    width: 28px;
    height: 28px;
    border-radius: 50%;
    border: 1px solid var(--border);
    background: var(--bg-elevated);
    color: #e9d5ff;
    font-weight: 800;
    font-size: 13px;
    cursor: pointer;
    display: grid;
    place-items: center;
  }
  .help-trigger:hover { background: rgba(168, 85, 247, 0.28); }

  .logo {
    width: 44px;
    height: 44px;
    margin-top: 8px;
    margin-bottom: 6px;
    filter: drop-shadow(0 6px 14px rgba(236, 72, 153, 0.28));
  }
  .brand-title {
    font-size: 27px;
    font-weight: 800;
    background: linear-gradient(135deg, var(--pink) 0%, var(--purple) 100%);
    -webkit-background-clip: text;
    -webkit-text-fill-color: transparent;
    background-clip: text;
    letter-spacing: -0.8px;
  }
  .tagline {
    font-size: 11px;
    color: var(--text-muted);
    margin-top: 2px;
    margin-bottom: 12px;
    font-weight: 600;
  }

  .pill {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    padding: 5px 13px;
    border-radius: 999px;
    background: var(--bg-elevated);
    border: 1px solid var(--border);
    font-size: 11px;
    font-weight: 700;
    color: var(--text-muted);
    margin-bottom: 12px;
  }
  .pill.ok  { background: rgba(34,197,94,0.12); color: #4ade80; border-color: rgba(34,197,94,0.28); }
  .pill.err { background: rgba(245,158,11,0.12); color: #fbbf24; border-color: rgba(245,158,11,0.28); }

  .warn-banner {
    display: none;
    width: 100%;
    padding: 8px 11px;
    border-radius: 12px;
    background: rgba(245, 158, 11, 0.14);
    border: 1px solid rgba(245, 158, 11, 0.35);
    color: #fcd34d;
    font-size: 11px;
    font-weight: 700;
    margin-bottom: 10px;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }
  .warn-banner.show { display: flex; }
  .warn-btn {
    border: none;
    background: #d97706;
    color: #fff;
    font-size: 10px;
    font-weight: 800;
    padding: 5px 9px;
    border-radius: 8px;
    cursor: pointer;
    flex: 0 0 auto;
  }

  .btn {
    width: 100%;
    padding: 11px 14px;
    border-radius: 12px;
    border: none;
    font-size: 13px;
    font-weight: 700;
    cursor: pointer;
    transition: all 0.15s;
    margin-bottom: 8px;
    color: #fff;
  }
  .btn:active { transform: scale(0.98); }
  .btn-pink {
    background: linear-gradient(135deg, var(--pink) 0%, var(--pink-dark) 100%);
    box-shadow: 0 8px 22px rgba(236, 72, 153, 0.22);
  }
  .btn-pink:hover { filter: brightness(1.07); }
  .btn-purple {
    background: linear-gradient(135deg, var(--purple) 0%, var(--purple-dark) 100%);
    box-shadow: 0 8px 22px rgba(168, 85, 247, 0.22);
  }
  .btn-purple:hover { filter: brightness(1.07); }
  .btn-vlc {
    background: linear-gradient(135deg, #0d9488 0%, #115e59 100%);
  }
  .btn-vlc:hover { filter: brightness(1.07); }
  .btn-ghost {
    background: none;
    color: var(--text-muted);
    font-size: 11px;
    font-weight: 700;
    padding: 6px;
    margin: 2px 0 0;
  }
  .btn-ghost:hover { color: var(--pink); }

  .toggle-row {
    width: 100%;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    padding: 8px 12px;
    border-radius: 11px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-soft);
    margin-bottom: 7px;
    font-size: 11px;
    font-weight: 600;
    color: var(--text);
    cursor: pointer;
  }
  .toggle-row input { accent-color: var(--pink); cursor: pointer; }

  .setup-card {
    width: 100%;
    background: var(--bg-elevated);
    border: 1px solid var(--border-soft);
    border-radius: 13px;
    padding: 10px 12px;
    margin-top: 2px;
    margin-bottom: 6px;
  }
  .setup-title {
    font-size: 10px;
    font-weight: 800;
    letter-spacing: 0.8px;
    color: var(--text-muted);
    text-transform: uppercase;
    margin-bottom: 7px;
    display: flex;
    justify-content: space-between;
  }
  .check-list { display: grid; gap: 6px; }
  .check-item {
    display: flex;
    align-items: center;
    justify-content: space-between;
    font-size: 11px;
    font-weight: 700;
  }
  .check-dot {
    display: inline-block;
    width: 8px;
    height: 8px;
    border-radius: 50%;
    background: #4b5563;
    margin-right: 6px;
  }
  .check-item.ok .check-dot { background: var(--green); box-shadow: 0 0 8px rgba(34,197,94,0.45); }
  .check-item.warn .check-dot { background: var(--amber); }
  .check-value { color: var(--text-muted); font-weight: 700; }

  .code-input {
    width: 100%;
    padding: 13px 10px;
    border: 1.5px solid rgba(236, 72, 153, 0.35);
    border-radius: 12px;
    font-size: 17px;
    font-weight: 800;
    font-family: Consolas, 'Courier New', monospace;
    text-align: center;
    letter-spacing: 1.5px;
    color: #f9a8d4;
    background: var(--bg-elevated);
    outline: none;
    margin-bottom: 8px;
    text-transform: uppercase;
  }
  .code-input:focus { border-color: var(--purple); }
  .join-error {
    min-height: 16px;
    font-size: 11px;
    font-weight: 700;
    color: #fca5a5;
    margin-bottom: 8px;
    text-align: center;
  }

  /* ── Dual-Mode Theater + Full-Screen Game Arena (#sRoom) ────────────────── */
  #sRoom.screen.on {
    flex-direction: column;
    width: 100%;
    height: 100%;
    overflow: hidden;
  }

  .room-topbar {
    height: 44px;
    width: 100%;
    background: var(--bg-surface);
    border-bottom: 1px solid var(--border);
    padding: 0 10px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
    flex: 0 0 auto;
  }
  .topbar-left, .topbar-right {
    display: flex;
    align-items: center;
    gap: 5px;
    min-width: 0;
  }
  .brand-chip {
    font-weight: 900;
    font-size: 14px;
    background: linear-gradient(135deg, var(--pink), var(--purple));
    -webkit-background-clip: text;
    -webkit-text-fill-color: transparent;
    background-clip: text;
    margin-right: 2px;
    flex: 0 0 auto;
  }

  /* Primary Top-Bar Mode Switcher: Cinema <-> Game Arena */
  .stage-mode-switch {
    display: inline-flex;
    background: var(--bg-elevated);
    border: 1px solid var(--border);
    border-radius: 9px;
    padding: 2px;
    gap: 2px;
    flex: 0 0 auto;
  }
  .mode-tab {
    border: none;
    background: transparent;
    color: var(--text-muted);
    font-size: 11px;
    font-weight: 800;
    padding: 4px 10px;
    border-radius: 7px;
    cursor: pointer;
    display: inline-flex;
    align-items: center;
    gap: 5px;
    white-space: nowrap;
  }
  .mode-tab:hover { color: var(--text); }
  .mode-tab.active {
    background: linear-gradient(135deg, var(--pink) 0%, var(--purple-dark) 100%);
    color: #fff;
  }

  .room-key-badge {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    background: var(--bg-elevated);
    border: 1px solid rgba(236, 72, 153, 0.28);
    color: #fbcfe8;
    padding: 4px 7px;
    border-radius: 8px;
    font-family: Consolas, monospace;
    font-size: 10.5px;
    font-weight: 800;
    cursor: pointer;
    flex: 0 0 auto;
  }
  .room-key-badge:hover { background: rgba(236, 72, 153, 0.16); }

  .health-strip {
    display: flex;
    align-items: center;
    gap: 5px;
    min-width: 0;
    overflow: hidden;
  }
  .h-pill {
    font-size: 10px;
    font-weight: 700;
    padding: 4px 8px;
    border-radius: 999px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-soft);
    color: var(--text-muted);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    max-width: 170px;
  }
  .h-pill.good { color: #4ade80; border-color: rgba(34,197,94,0.26); background: rgba(34,197,94,0.1); }
  .h-pill.warn { color: #fbbf24; border-color: rgba(245,158,11,0.28); background: rgba(245,158,11,0.1); }
  .h-pill.break-pill {
    display: none;
    color: #fde68a;
    border-color: rgba(245,158,11,0.45);
    background: rgba(245,158,11,0.18);
    cursor: pointer;
  }
  .h-pill.break-pill.show { display: inline-flex; align-items: center; gap: 4px; }
  .h-pill.invite-pill {
    display: none;
    color: #fff;
    background: linear-gradient(135deg, var(--pink) 0%, var(--purple-dark) 100%);
    border-color: transparent;
    cursor: pointer;
    max-width: 220px;
  }
  .h-pill.invite-pill.show { display: inline-flex; align-items: center; gap: 5px; }

  .layout-presets {
    display: inline-flex;
    background: var(--bg-elevated);
    border: 1px solid var(--border);
    border-radius: 8px;
    padding: 2px;
    gap: 2px;
  }
  .preset-chip {
    border: none;
    background: transparent;
    color: var(--text-muted);
    font-size: 10px;
    font-weight: 800;
    padding: 3px 6px;
    border-radius: 6px;
    cursor: pointer;
    white-space: nowrap;
  }
  .preset-chip:hover { color: var(--text); }
  .preset-chip.active {
    background: rgba(168, 85, 247, 0.28);
    color: #f3e8ff;
  }

  .top-btn {
    border: 1px solid var(--border);
    background: var(--bg-elevated);
    color: var(--text);
    font-size: 10.5px;
    font-weight: 700;
    padding: 5px 7px;
    border-radius: 8px;
    cursor: pointer;
    white-space: nowrap;
  }
  .top-btn:hover { background: #2b3042; }
  .top-btn.active {
    background: linear-gradient(135deg, var(--purple) 0%, var(--purple-dark) 100%);
    border-color: transparent;
    color: #fff;
  }
  .top-btn.mode-btn {
    border-color: rgba(20, 184, 166, 0.35);
    color: #5eead4;
  }
  .top-btn.danger {
    color: #fca5a5;
    border-color: rgba(239, 68, 68, 0.28);
  }
  .top-btn.danger:hover { background: rgba(239, 68, 68, 0.18); }

  /* Split Theater Workspace */
  .theater-workspace {
    flex: 1;
    min-height: 0;
    width: 100%;
    display: flex;
    overflow: hidden;
  }

  /* Left Main Stage: Holds Cinema Pane OR Full-Screen Game Arena */
  .main-stage-pane {
    flex: 1;
    min-width: 280px;
    height: 100%;
    display: flex;
    flex-direction: column;
    background: #050609;
    position: relative;
    overflow: hidden;
  }

  .vlc-pane {
    flex: 1;
    min-height: 0;
    width: 100%;
    display: flex;
    flex-direction: column;
    position: relative;
  }
  body.arena-mode .vlc-pane { display: none; }

  .vlc-viewport {
    flex: 1;
    min-height: 0;
    width: 100%;
    position: relative;
    display: flex;
    align-items: center;
    justify-content: center;
    background: radial-gradient(circle at 50% 50%, #131622 0%, #050609 75%);
    overflow: hidden;
  }
  .stage-card {
    max-width: 410px;
    padding: 22px 24px;
    border-radius: 18px;
    background: rgba(24, 27, 36, 0.92);
    border: 1px solid var(--border);
    text-align: center;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 10px;
    box-shadow: 0 20px 50px rgba(0,0,0,0.6);
    z-index: 2;
  }
  .stage-card.hidden { display: none; }
  .stage-card h3 { font-size: 16px; font-weight: 800; color: #fff; }
  .stage-card p { font-size: 12px; color: var(--text-muted); line-height: 1.45; }
  .stage-actions {
    display: flex;
    gap: 8px;
    flex-wrap: wrap;
    justify-content: center;
    margin-top: 4px;
  }
  .stage-cta {
    border: none;
    padding: 10px 16px;
    border-radius: 11px;
    font-size: 12px;
    font-weight: 800;
    cursor: pointer;
    color: #fff;
    background: linear-gradient(135deg, var(--pink) 0%, var(--pink-dark) 100%);
  }
  .stage-cta.alt {
    background: var(--bg-elevated);
    border: 1px solid var(--border);
    color: #e5e7eb;
  }

  /* ── Full-Screen Game Arena Pane ────────────────────────────────────────── */
  .arena-pane {
    display: none;
    flex: 1;
    min-height: 0;
    width: 100%;
    flex-direction: column;
    background: radial-gradient(circle at 30% 0%, rgba(168,85,247,0.14), var(--bg-root) 60%);
    position: relative;
    overflow: hidden;
  }
  body.arena-mode .arena-pane { display: flex; }

  .arena-header {
    flex: 0 0 auto;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 8px 14px;
    background: var(--bg-surface);
    border-bottom: 1px solid var(--border);
  }
  .arena-title-row {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
  }
  .arena-title {
    font-size: 14px;
    font-weight: 800;
    color: #fff;
    white-space: nowrap;
  }
  .arena-sub {
    font-size: 11px;
    color: var(--text-muted);
    font-weight: 600;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .arena-body {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding: 14px;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 12px;
  }
  .arena-launcher-grid {
    width: 100%;
    max-width: 780px;
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(210px, 1fr));
    gap: 11px;
  }
  .arena-card {
    background: var(--bg-surface);
    border: 1px solid var(--border);
    border-radius: 15px;
    padding: 14px 13px;
    cursor: pointer;
    display: flex;
    flex-direction: column;
    gap: 6px;
    text-align: left;
    transition: transform 0.14s, border-color 0.14s, background 0.14s;
  }
  .arena-card:hover {
    transform: translateY(-2px);
    border-color: var(--pink);
    background: var(--bg-elevated);
  }
  .arena-card-top {
    display: flex;
    align-items: center;
    justify-content: space-between;
  }
  .arena-card-icon { font-size: 26px; line-height: 1; }
  .arena-card-tag {
    font-size: 9px;
    font-weight: 800;
    padding: 2px 7px;
    border-radius: 999px;
    background: rgba(168,85,247,0.2);
    color: #e9d5ff;
  }
  .arena-card-name { font-size: 14px; font-weight: 800; color: #fff; }
  .arena-card-desc { font-size: 11px; color: var(--text-muted); line-height: 1.4; }

  .arena-game-wrap {
    width: 100%;
    max-width: 820px;
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  .arena-footer-bar {
    flex: 0 0 auto;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 6px 12px;
    background: var(--bg-surface);
    border-top: 1px solid var(--border);
  }

  /* Game-Specific Full-Stage Components */
  .g-bar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    flex-wrap: wrap;
    background: var(--bg-surface);
    border: 1px solid var(--border);
    border-radius: 11px;
    padding: 7px 11px;
  }
  .g-score-pill {
    font-size: 11px;
    font-weight: 800;
    padding: 3px 9px;
    border-radius: 999px;
    background: var(--bg-elevated);
    color: #f9a8d4;
    border: 1px solid rgba(236,72,153,0.28);
  }
  .g-status-banner {
    font-size: 12.5px;
    font-weight: 700;
    color: #f3f4f6;
    background: var(--bg-surface);
    border: 1px solid var(--border);
    border-radius: 10px;
    padding: 9px 12px;
    text-align: center;
  }
  .g-btn {
    border: 1px solid var(--border);
    background: var(--bg-elevated);
    color: var(--text);
    font-size: 11px;
    font-weight: 800;
    padding: 6px 11px;
    border-radius: 8px;
    cursor: pointer;
    white-space: nowrap;
  }
  .g-btn:hover { background: #2c3144; }
  .g-btn.primary {
    background: linear-gradient(135deg, var(--pink) 0%, var(--purple-dark) 100%);
    border-color: transparent;
    color: #fff;
  }
  .g-btn.active {
    border-color: var(--pink);
    background: rgba(236,72,153,0.22);
    color: #fff;
  }
  .g-input {
    padding: 7px 10px;
    border-radius: 8px;
    border: 1px solid var(--border);
    background: var(--bg-elevated);
    color: var(--text);
    font-size: 12px;
    outline: none;
  }
  .g-input:focus { border-color: var(--pink); }

  /* Draw & Guess Full-Stage Canvas */
  .draw-tools {
    display: flex;
    align-items: center;
    gap: 6px;
    flex-wrap: wrap;
  }
  .swatch-btn {
    width: 22px;
    height: 22px;
    border-radius: 50%;
    border: 2px solid rgba(255,255,255,0.2);
    cursor: pointer;
  }
  .swatch-btn.active {
    border-color: #fff;
    transform: scale(1.18);
  }
  .draw-canvas-box {
    flex: 1;
    min-height: 290px;
    width: 100%;
    background: #10131c;
    border: 1.5px solid var(--border);
    border-radius: 14px;
    overflow: hidden;
    display: flex;
    align-items: center;
    justify-content: center;
    position: relative;
  }
  .draw-canvas {
    width: 100%;
    height: 100%;
    max-height: 460px;
    display: block;
    touch-action: none;
    cursor: crosshair;
  }
  .word-choices {
    display: flex;
    gap: 8px;
    flex-wrap: wrap;
    justify-content: center;
  }

  /* Battleship Dual 8x8 Ocean Grids */
  .bs-boards {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 14px;
    width: 100%;
  }
  .bs-panel {
    background: var(--bg-surface);
    border: 1px solid var(--border);
    border-radius: 13px;
    padding: 10px;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 7px;
  }
  .bs-panel-title {
    font-size: 11px;
    font-weight: 800;
    color: var(--text-muted);
    text-transform: uppercase;
    letter-spacing: 0.7px;
  }
  .bs-grid {
    display: grid;
    grid-template-columns: repeat(8, 1fr);
    gap: 3px;
    width: 100%;
    max-width: 310px;
    aspect-ratio: 1 / 1;
  }
  .bs-cell {
    border: 1px solid rgba(56, 189, 248, 0.22);
    background: #0c192c;
    border-radius: 5px;
    cursor: pointer;
    display: grid;
    place-items: center;
    font-size: 13px;
    color: #fff;
  }
  .bs-cell:hover { background: #152b4a; }
  .bs-cell.ship { background: #334155; border-color: #94a3b8; }
  .bs-cell.hit  { background: rgba(239, 68, 68, 0.35); border-color: #ef4444; }
  .bs-cell.miss { background: rgba(148, 163, 184, 0.16); color: #94a3b8; }

  /* Connect 4 Large 7x6 Board */
  .c4-board {
    display: grid;
    grid-template-columns: repeat(7, 1fr);
    gap: 7px;
    width: 100%;
    max-width: 470px;
    margin: 0 auto;
    padding: 12px;
    border-radius: 16px;
    background: linear-gradient(160deg, #1d2948 0%, #131b31 100%);
    border: 2px solid rgba(168,85,247,0.3);
  }
  .c4-cell {
    aspect-ratio: 1 / 1;
    border-radius: 50%;
    border: 2px solid rgba(255,255,255,0.08);
    background: #0a0e18;
    cursor: pointer;
    transition: transform 0.12s, background 0.16s;
  }
  .c4-cell:hover { transform: scale(1.06); }
  .c4-cell.p1 {
    background: radial-gradient(circle at 35% 30%, #f9a8d4, #ec4899 55%, #9d174d);
    border-color: #fbcfe8;
  }
  .c4-cell.p2 {
    background: radial-gradient(circle at 35% 30%, #fde68a, #f59e0b 55%, #b45309);
    border-color: #fef3c7;
  }
  .c4-cell.win {
    box-shadow: 0 0 16px #4ade80;
    border-color: #4ade80;
  }

  /* Wordle Duel 6x5 Grid + QWERTY Keyboard */
  .wd-grid {
    display: grid;
    grid-template-rows: repeat(6, 1fr);
    gap: 6px;
    width: 100%;
    max-width: 295px;
    margin: 0 auto;
  }
  .wd-row {
    display: grid;
    grid-template-columns: repeat(5, 1fr);
    gap: 6px;
  }
  .wd-tile {
    height: 46px;
    border-radius: 8px;
    border: 1.5px solid var(--border);
    background: var(--bg-surface);
    display: grid;
    place-items: center;
    font-size: 19px;
    font-weight: 900;
    color: #fff;
    text-transform: uppercase;
  }
  .wd-tile.g { background: #15803d; border-color: #22c55e; }
  .wd-tile.y { background: #b45309; border-color: #f59e0b; }
  .wd-tile.x { background: #272b38; border-color: #374151; color: #9ca3af; }
  .wd-kb {
    display: flex;
    flex-direction: column;
    gap: 5px;
    width: 100%;
    max-width: 470px;
    margin: 0 auto;
  }
  .wd-kb-row {
    display: flex;
    justify-content: center;
    gap: 4px;
  }
  .wd-key {
    flex: 1;
    max-width: 42px;
    height: 36px;
    border: 1px solid var(--border);
    background: var(--bg-elevated);
    color: #fff;
    border-radius: 7px;
    font-size: 11px;
    font-weight: 800;
    cursor: pointer;
  }
  .wd-key.wide { max-width: 66px; flex: 1.5; }
  .wd-key.g { background: #15803d; border-color: #22c55e; }
  .wd-key.y { background: #b45309; border-color: #f59e0b; }
  .wd-key.x { background: #181b24; color: #6b7280; }

  /* Checkers 8x8 Board */
  .chk-board {
    display: grid;
    grid-template-columns: repeat(8, 1fr);
    width: 100%;
    max-width: 416px;
    aspect-ratio: 1 / 1;
    margin: 0 auto;
    border-radius: 12px;
    overflow: hidden;
    border: 2px solid var(--border);
  }
  .chk-sq {
    display: grid;
    place-items: center;
    cursor: pointer;
    border: none;
    position: relative;
  }
  .chk-sq.light { background: #2a2f42; }
  .chk-sq.dark  { background: #141824; }
  .chk-sq.sel   { box-shadow: inset 0 0 0 3px var(--pink); }
  .chk-sq.hint::after {
    content: '';
    width: 14px;
    height: 14px;
    border-radius: 50%;
    background: rgba(34, 197, 94, 0.72);
  }
  .chk-piece {
    width: 74%;
    height: 74%;
    border-radius: 50%;
    display: grid;
    place-items: center;
    font-size: 13px;
    font-weight: 900;
    color: #fff;
    box-shadow: 0 4px 10px rgba(0,0,0,0.5);
  }
  .chk-piece.p1 { background: radial-gradient(circle at 32% 30%, #f9a8d4, #ec4899 55%, #9d174d); border: 2px solid #fbcfe8; }
  .chk-piece.p2 { background: radial-gradient(circle at 32% 30%, #d8b4fe, #9333ea 55%, #581c87); border: 2px solid #e9d5ff; }

  /* Who Picks / Prompts / Scene Bets Full-Stage Cards */
  .rps-choices {
    display: grid;
    grid-template-columns: repeat(3, 1fr);
    gap: 10px;
    max-width: 440px;
    width: 100%;
    margin: 0 auto;
  }
  .rps-btn {
    border: 1px solid var(--border);
    background: var(--bg-surface);
    color: var(--text);
    border-radius: 13px;
    padding: 16px 8px;
    cursor: pointer;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 5px;
    font-size: 12px;
    font-weight: 800;
  }
  .rps-btn:hover { background: var(--bg-elevated); }
  .rps-btn.picked { border-color: var(--pink); background: rgba(236,72,153,0.2); }
  .rps-emo { font-size: 28px; }

  .ttt-grid {
    display: grid;
    grid-template-columns: repeat(3, 1fr);
    gap: 8px;
    max-width: 260px;
    width: 100%;
    margin: 0 auto;
  }
  .ttt-cell {
    height: 76px;
    border-radius: 12px;
    border: 1px solid var(--border);
    background: var(--bg-surface);
    font-size: 30px;
    cursor: pointer;
    display: grid;
    place-items: center;
  }
  .ttt-cell:hover { background: var(--bg-elevated); }
  .ttt-cell.win { border-color: var(--green); background: rgba(34,197,94,0.18); }

  .prompt-card {
    background: linear-gradient(145deg, rgba(236,72,153,0.14), rgba(168,85,247,0.16));
    border: 1px solid rgba(236,72,153,0.3);
    border-radius: 16px;
    padding: 28px 22px;
    font-size: 16px;
    font-weight: 700;
    color: #fff;
    line-height: 1.5;
    text-align: center;
    min-height: 140px;
    display: grid;
    place-items: center;
  }
  .bet-options {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 10px;
  }
  .bet-opt-btn {
    border: 1px solid var(--border);
    background: var(--bg-surface);
    color: var(--text);
    font-size: 12.5px;
    font-weight: 800;
    padding: 13px 10px;
    border-radius: 11px;
    cursor: pointer;
    word-break: break-word;
  }
  .bet-opt-btn.picked {
    border-color: var(--pink);
    background: rgba(236, 72, 153, 0.22);
    color: #fff;
  }
  .g-chip-wrap {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    justify-content: center;
  }

  /* GMeet Floating Screen Reactions (HTML layer for non-HWND states + Arena + Mini Mode) */
  .stage-reactions, .mini-reactions {
    position: absolute;
    left: 14px;
    bottom: 12px;
    width: 220px;
    height: 260px;
    pointer-events: none;
    overflow: hidden;
    z-index: 25;
  }
  .mini-reactions {
    left: 10px;
    bottom: 58px;
    width: 190px;
    height: 210px;
  }
  .gmeet-float-bubble {
    position: absolute;
    bottom: 4px;
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 5px 11px;
    border-radius: 999px;
    background: rgba(15, 17, 23, 0.84);
    border: 1px solid rgba(236, 72, 153, 0.42);
    box-shadow: 0 8px 20px rgba(0, 0, 0, 0.45);
    color: #f9fafb;
    font-size: 11px;
    font-weight: 800;
    white-space: nowrap;
    animation: gmeetFloatUp 2.45s cubic-bezier(0.22, 0.8, 0.32, 1) forwards;
  }
  .gmeet-float-bubble .emo { font-size: 20px; line-height: 1; }
  @keyframes gmeetFloatUp {
    0%   { opacity: 0; transform: translate(0, 12px) scale(0.8); }
    12%  { opacity: 1; transform: translate(-5px, -22px) scale(1); }
    45%  { opacity: 1; transform: translate(7px, -105px) scale(1); }
    75%  { opacity: 0.86; transform: translate(-5px, -175px) scale(0.97); }
    100% { opacity: 0; transform: translate(4px, -225px) scale(0.9); }
  }

  /* Bottom Theater Player Control Bar */
  .player-bar {
    flex: 0 0 auto;
    width: 100%;
    background: var(--bg-surface);
    border-top: 1px solid var(--border);
    padding: 6px 12px 8px;
    display: flex;
    flex-direction: column;
    gap: 6px;
    position: relative;
  }
  .scrub-row {
    display: flex;
    align-items: center;
    gap: 9px;
    width: 100%;
  }
  .time-lbl {
    font-family: Consolas, monospace;
    font-size: 11px;
    font-weight: 700;
    color: var(--text-muted);
    min-width: 48px;
  }
  .time-lbl.right { text-align: right; }
  .scrub-slider {
    flex: 1;
    accent-color: var(--pink);
    height: 5px;
    cursor: pointer;
  }

  .controls-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
    flex-wrap: wrap;
  }
  .ctrl-group {
    display: flex;
    align-items: center;
    gap: 4px;
    flex-wrap: wrap;
  }
  .p-btn {
    border: 1px solid var(--border);
    background: var(--bg-elevated);
    color: var(--text);
    font-size: 10.5px;
    font-weight: 800;
    padding: 5px 8px;
    border-radius: 8px;
    cursor: pointer;
    white-space: nowrap;
  }
  .p-btn:hover { background: #2b3042; }
  .p-btn.primary {
    background: linear-gradient(135deg, var(--pink) 0%, var(--pink-dark) 100%);
    border-color: transparent;
    color: #fff;
    min-width: 68px;
  }
  .p-btn.accent {
    border-color: rgba(236,72,153,0.45);
    color: #f9a8d4;
  }

  /* Compact Sync Offset & Subtitle Delay Popover above Player Bar */
  .sync-popover {
    display: none;
    position: absolute;
    left: 12px;
    bottom: 76px;
    z-index: 40;
    width: 310px;
    background: var(--bg-surface);
    border: 1px solid rgba(168, 85, 247, 0.35);
    border-radius: 13px;
    padding: 10px 12px;
    box-shadow: 0 14px 36px rgba(0, 0, 0, 0.65);
    flex-direction: column;
    gap: 9px;
  }
  .sync-popover.open { display: flex; }
  .pop-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
    font-size: 11px;
    font-weight: 700;
  }
  .nudge-group {
    display: inline-flex;
    align-items: center;
    gap: 4px;
  }
  .nudge-val {
    font-family: Consolas, monospace;
    font-size: 11px;
    font-weight: 800;
    min-width: 48px;
    text-align: center;
    color: #f9a8d4;
  }

  /* GMeet On-Screen Reaction Bar */
  .stage-react-strip {
    display: inline-flex;
    align-items: center;
    gap: 2px;
    background: var(--bg-elevated);
    border: 1px solid rgba(236, 72, 153, 0.24);
    border-radius: 999px;
    padding: 2px 5px;
  }
  .s-react-btn {
    border: none;
    background: transparent;
    font-size: 14px;
    line-height: 1;
    padding: 4px 4px;
    border-radius: 999px;
    cursor: pointer;
    transition: transform 0.12s, background 0.12s;
    color: var(--text);
    font-weight: 800;
  }
  .s-react-btn:hover {
    transform: translateY(-2px) scale(1.18);
    background: rgba(255, 255, 255, 0.08);
  }
  .s-react-btn.more {
    font-size: 12px;
    color: #f9a8d4;
    padding: 3px 6px;
  }

  .vol-wrap {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-soft);
    padding: 4px 7px;
    border-radius: 8px;
    font-size: 10px;
    font-weight: 800;
    color: var(--text-muted);
  }
  .vol-slider {
    width: 58px;
    accent-color: var(--teal);
    cursor: pointer;
  }
  .duck-pill {
    display: none;
    font-size: 9px;
    font-weight: 900;
    padding: 2px 6px;
    border-radius: 999px;
    background: rgba(20, 184, 166, 0.2);
    color: #5eead4;
    border: 1px solid rgba(20, 184, 166, 0.35);
  }
  .duck-pill.on { display: inline-block; }

  .track-select {
    max-width: 102px;
    padding: 4px 5px;
    border-radius: 8px;
    border: 1px solid var(--border);
    background: var(--bg-elevated);
    color: var(--text);
    font-size: 10px;
    font-weight: 700;
    outline: none;
  }

  /* ── Interactive Drag Resizers (Stage ↔ Sidebar & Tiles ↕ Chat) ──────── */
  .split-resizer-v {
    width: 7px;
    flex: 0 0 7px;
    height: 100%;
    background: var(--bg-surface);
    border-left: 1px solid var(--border);
    cursor: col-resize;
    display: flex;
    align-items: center;
    justify-content: center;
    touch-action: none;
    z-index: 15;
  }
  .split-resizer-v::after {
    content: '';
    width: 3px;
    height: 38px;
    border-radius: 999px;
    background: rgba(255, 255, 255, 0.16);
    transition: background 0.15s, height 0.15s;
  }
  .split-resizer-v:hover::after, .split-resizer-v.dragging::after {
    background: var(--pink);
    height: 56px;
  }
  body.sidebar-collapsed .split-resizer-v { display: none; }

  .split-resizer-h {
    width: 100%;
    height: 8px;
    flex: 0 0 8px;
    cursor: row-resize;
    display: flex;
    align-items: center;
    justify-content: center;
    touch-action: none;
  }
  .split-resizer-h::after {
    content: '';
    width: 42px;
    height: 3px;
    border-radius: 999px;
    background: rgba(255, 255, 255, 0.16);
    transition: background 0.15s, width 0.15s;
  }
  .split-resizer-h:hover::after, .split-resizer-h.dragging::after {
    background: var(--purple);
    width: 68px;
  }

  /* ── Right Sidebar (100% Dedicated to 4:3 Video Tiles + Chat + Settings) ─ */
  .gmeet-sidebar {
    width: var(--sidebar-w);
    flex: 0 0 var(--sidebar-w);
    height: 100%;
    background: var(--bg-surface);
    display: flex;
    flex-direction: column;
    padding: 7px 9px;
    gap: 4px;
    overflow: hidden;
    position: relative;
  }
  body.sidebar-collapsed .gmeet-sidebar { display: none; }

  .mini-bar {
    display: none;
    width: 100%;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
    padding: 5px 8px;
    border-radius: 10px;
    background: var(--bg-elevated);
    border: 1px solid var(--border);
    flex: 0 0 auto;
  }
  .mini-status {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
    flex: 1;
    font-size: 11px;
    font-weight: 800;
  }
  .mini-status-txt { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .mini-actions { display: flex; gap: 4px; flex: 0 0 auto; }

  /* Media + Anti-Echo Controls Header + Settings Gear */
  .media-toolbar {
    display: flex;
    flex-direction: column;
    gap: 4px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-soft);
    border-radius: 11px;
    padding: 6px 7px;
    flex: 0 0 auto;
    position: relative;
  }
  .media-row-1 {
    display: grid;
    grid-template-columns: auto auto 1fr auto auto auto;
    gap: 4px;
    align-items: center;
  }
  .media-row-2 {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 4px;
  }
  .m-btn {
    border: 1px solid var(--border);
    background: var(--bg-surface);
    color: var(--text);
    font-size: 10px;
    font-weight: 800;
    padding: 4px 7px;
    border-radius: 7px;
    cursor: pointer;
    white-space: nowrap;
  }
  .m-btn:hover { background: #262b3b; }
  .m-btn.on {
    background: linear-gradient(135deg, #0d9488 0%, #115e59 100%);
    border-color: transparent;
    color: #fff;
  }
  .m-chip {
    flex: 1;
    border: 1px solid var(--border);
    background: var(--bg-surface);
    color: var(--text-muted);
    font-size: 9px;
    font-weight: 800;
    padding: 4px 5px;
    border-radius: 7px;
    cursor: pointer;
    text-align: center;
    white-space: nowrap;
  }
  .m-chip.on {
    background: rgba(168, 85, 247, 0.22);
    border-color: rgba(168, 85, 247, 0.45);
    color: #e9d5ff;
  }
  .cam-select {
    width: 100%;
    min-width: 0;
    padding: 4px 5px;
    border-radius: 7px;
    border: 1px solid var(--border);
    background: var(--bg-surface);
    color: var(--text);
    font-size: 10px;
    font-weight: 700;
    outline: none;
  }

  /* Device, Anti-Echo Gate Meter, Low-Light, Chimes & Theme Settings Popover */
  .settings-popover {
    display: none;
    position: absolute;
    left: 9px;
    right: 9px;
    top: 74px;
    z-index: 45;
    background: var(--bg-surface);
    border: 1px solid rgba(168,85,247,0.42);
    border-radius: 13px;
    padding: 10px;
    box-shadow: 0 18px 44px rgba(0, 0, 0, 0.72);
    flex-direction: column;
    gap: 8px;
  }
  .settings-popover.open { display: flex; }
  .set-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    font-size: 11px;
    font-weight: 800;
    color: #fff;
  }
  .set-field {
    display: flex;
    flex-direction: column;
    gap: 3px;
    font-size: 10px;
    font-weight: 700;
    color: var(--text-muted);
  }
  .mic-meter-track {
    position: relative;
    width: 100%;
    height: 10px;
    border-radius: 999px;
    background: var(--bg-elevated);
    overflow: hidden;
    border: 1px solid var(--border-soft);
  }
  .mic-meter-fill {
    height: 100%;
    width: 0%;
    background: linear-gradient(90deg, #22c55e, #f59e0b);
    transition: width 0.05s linear;
  }
  .mic-gate-marker {
    position: absolute;
    top: 0;
    bottom: 0;
    width: 2px;
    background: #f472b6;
    left: 28%;
  }
  .set-toggles {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 5px;
  }
  .theme-row {
    display: grid;
    grid-template-columns: repeat(3, 1fr);
    gap: 4px;
  }

	/* Stacked Vertical Camera Tiles (Partner Top, You Bottom) + Partner Spotlight Option */
  .tiles-area {
    position: relative;
    width: 100%;
    height: var(--tiles-h);
    flex: 0 0 var(--tiles-h);
		min-height: 156px;
	}
	.tiles-area.spotlight { min-height: 110px; }
  .tiles-grid {
    width: 100%;
    height: 100%;
    display: grid;
		grid-template-columns: 1fr;
		grid-template-rows: 1fr 1fr;
    gap: 6px;
  }
  .gmeet-tile {
    position: relative;
    width: 100%;
    height: 100%;
    min-width: 0;
    min-height: 0;
    border-radius: 11px;
    background: var(--bg-tile);
    border: 1.5px solid var(--border-soft);
    overflow: hidden;
    display: flex;
    align-items: center;
    justify-content: center;
    transition: border-color 0.15s, box-shadow 0.15s;
  }
  .gmeet-tile.speaking {
    border-color: var(--green);
    box-shadow: 0 0 0 1px rgba(34, 197, 94, 0.35);
  }

  .tile-video, .tile-lite {
    width: 100%;
    height: 100%;
    object-fit: contain;
    background: #07080d;
    display: none;
  }
  .tiles-area.cover-fit .tile-video,
  .tiles-area.cover-fit .tile-lite { object-fit: cover; }
  .tiles-area.low-light-boost .tile-video,
  .tiles-area.low-light-boost .tile-lite {
    filter: brightness(1.32) contrast(1.12) saturate(1.06);
  }
  .tile-video.mirror { transform: scaleX(-1); }
  .tile-video.show, .tile-lite.show { display: block; }

  .tiles-area.spotlight .tiles-grid { display: block; }
  .tiles-area.spotlight .partner-tile { width: 100%; height: 100%; }
  .tiles-area.spotlight .self-tile {
    position: absolute;
    right: 8px;
    bottom: 28px;
    width: 104px;
    height: 78px;
    z-index: 8;
    border-color: rgba(255, 255, 255, 0.25);
    box-shadow: 0 8px 22px rgba(0, 0, 0, 0.6);
  }
  .tiles-area.spotlight .self-tile.pip-tucked { width: 58px; height: 24px; }
  .tiles-area.spotlight .self-tile.pip-tucked .tile-video,
  .tiles-area.spotlight .self-tile.pip-tucked .tile-avatar { display: none !important; }
  .pip-tuck-btn {
    display: none;
    position: absolute;
    top: 3px;
    right: 4px;
    border: none;
    background: rgba(15, 17, 23, 0.78);
    color: #e5e7eb;
    font-size: 9px;
    font-weight: 900;
    padding: 1px 5px;
    border-radius: 5px;
    cursor: pointer;
    z-index: 9;
  }
  .tiles-area.spotlight .pip-tuck-btn { display: inline-block; }

  .tile-avatar {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 4px;
    text-align: center;
    padding: 0 8px;
  }
  .tile-avatar.hidden { display: none; }
  .avatar-circle {
    width: 32px;
    height: 32px;
    border-radius: 50%;
    background: linear-gradient(135deg, rgba(236,72,153,0.25), rgba(168,85,247,0.3));
    border: 1px solid rgba(255,255,255,0.14);
    display: grid;
    place-items: center;
    font-size: 11px;
    font-weight: 900;
    color: #fbcfe8;
  }
  .avatar-sub {
    font-size: 9px;
    font-weight: 600;
    color: var(--text-muted);
    max-width: 145px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .tile-label {
    position: absolute;
    left: 6px;
    bottom: 5px;
    background: rgba(10, 12, 18, 0.76);
    backdrop-filter: blur(4px);
    padding: 2px 6px;
    border-radius: 6px;
    font-size: 9px;
    font-weight: 700;
    color: #f3f4f6;
    display: inline-flex;
    align-items: center;
    gap: 4px;
    max-width: 66%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .tile-badge-top {
    position: absolute;
    top: 5px;
    left: 6px;
    font-size: 8.5px;
    font-weight: 800;
    padding: 2px 6px;
    border-radius: 999px;
    background: rgba(10, 12, 18, 0.76);
    color: var(--text-muted);
  }
  .tile-badge-top.live { color: #4ade80; }
  .tile-badge-top.lite { color: #fbbf24; }
  .partner-vol-box {
    position: absolute;
    right: 5px;
    bottom: 4px;
    background: rgba(10, 12, 18, 0.78);
    padding: 2px 5px;
    border-radius: 6px;
    display: inline-flex;
    align-items: center;
    gap: 3px;
    font-size: 9px;
    font-weight: 800;
    color: var(--text-muted);
  }
  .spk-mute-btn {
    border: none;
    background: transparent;
    color: #e5e7eb;
    font-size: 9px;
    font-weight: 800;
    cursor: pointer;
    padding: 0 2px;
  }
  .spk-mute-btn.muted { color: #fca5a5; text-decoration: line-through; }
  .partner-vol-slider { width: 42px; accent-color: var(--purple); cursor: pointer; }
  .ptt-hold-btn {
    display: none;
    position: absolute;
    right: 5px;
    bottom: 5px;
    border: 1px solid rgba(236, 72, 153, 0.45);
    background: rgba(236, 72, 153, 0.24);
    color: #fbcfe8;
    font-size: 9px;
    font-weight: 800;
    padding: 2px 6px;
    border-radius: 6px;
    cursor: pointer;
  }
  .ptt-hold-btn.visible { display: inline-block; }
  .ptt-hold-btn.talking { background: var(--green); border-color: var(--green); color: #052e16; }
  .gate-dot {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: #6b7280;
    display: inline-block;
    flex: 0 0 auto;
  }
  .gate-dot.open { background: var(--green); box-shadow: 0 0 6px var(--green); }

  .mini-play-row {
    display: none;
    flex-direction: column;
    gap: 4px;
    flex: 0 0 auto;
  }
  .mini-play-btns { display: grid; grid-template-columns: 1fr 1fr; gap: 5px; }
  .mini-react-row {
    display: flex;
    justify-content: space-between;
    background: var(--bg-elevated);
    border: 1px solid var(--border-soft);
    border-radius: 9px;
    padding: 2px 6px;
  }

  /* ── 100% Dedicated Encrypted Chat + Gboard Emoji Picker Card ─────────── */
  .chat-card {
    flex: 1;
    min-height: 0;
    background: var(--bg-elevated);
    border: 1px solid var(--border-soft);
    border-radius: 12px;
    padding: 7px 8px;
    display: flex;
    flex-direction: column;
    gap: 5px;
    position: relative;
  }
  .chat-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
    flex: 0 0 auto;
    border-bottom: 1px solid var(--border-soft);
    padding-bottom: 4px;
    font-size: 10px;
    font-weight: 800;
    text-transform: uppercase;
    letter-spacing: 0.6px;
    color: var(--text-muted);
  }
  .chat-feed {
    flex: 1;
    min-height: 54px;
    overflow-y: auto;
    display: flex;
    flex-direction: column;
    gap: 5px;
    padding: 2px 2px;
    user-select: text;
    -webkit-user-select: text;
  }
  .chat-empty {
    margin: auto;
    font-size: 10px;
    color: var(--text-muted);
    font-weight: 600;
    text-align: center;
    padding: 0 8px;
  }
  .chat-msg {
    max-width: 88%;
    padding: 5px 9px;
    border-radius: 11px;
    font-size: 11.5px;
    line-height: 1.38;
    word-break: break-word;
  }
  .chat-msg.sent {
    align-self: flex-end;
    background: linear-gradient(135deg, var(--pink-dark) 0%, var(--purple-dark) 100%);
    color: #fff;
    border-bottom-right-radius: 3px;
  }
  .chat-msg.recv {
    align-self: flex-start;
    background: #2a2f42;
    color: var(--text);
    border-bottom-left-radius: 3px;
  }
  .chat-msg.sys {
    align-self: center;
    max-width: 96%;
    background: rgba(245, 158, 11, 0.14);
    border: 1px solid rgba(245, 158, 11, 0.25);
    color: #fcd34d;
    font-weight: 700;
    font-size: 10px;
    text-align: center;
  }
  .chat-meta { font-size: 9px; opacity: 0.72; margin-top: 2px; display: block; }

  .gboard-picker {
    display: none;
    flex-direction: column;
    gap: 5px;
    background: var(--bg-surface);
    border: 1px solid rgba(168, 85, 247, 0.35);
    border-radius: 11px;
    padding: 6px;
    height: 196px;
    flex: 0 0 196px;
    box-shadow: 0 -8px 24px rgba(0, 0, 0, 0.45);
  }
  .gboard-picker.open { display: flex; }
  .emo-top { display: flex; align-items: center; gap: 5px; }
  .emo-search {
    flex: 1;
    min-width: 0;
    padding: 4px 8px;
    border-radius: 7px;
    border: 1px solid var(--border);
    background: var(--bg-elevated);
    color: var(--text);
    font-size: 11px;
    outline: none;
  }
  .emo-search:focus { border-color: var(--pink); }
  .emo-mode-tag {
    font-size: 9px;
    font-weight: 800;
    padding: 3px 6px;
    border-radius: 6px;
    background: rgba(236, 72, 153, 0.18);
    color: #f9a8d4;
    white-space: nowrap;
  }
  .emo-close-btn {
    border: none;
    background: var(--bg-elevated);
    color: var(--text-muted);
    width: 22px;
    height: 22px;
    border-radius: 6px;
    font-size: 10px;
    font-weight: 900;
    cursor: pointer;
  }
  .emo-cats {
    display: grid;
    grid-template-columns: repeat(8, 1fr);
    gap: 2px;
    border-bottom: 1px solid var(--border-soft);
    padding-bottom: 3px;
  }
  .emo-cat-btn {
    border: none;
    background: transparent;
    font-size: 13px;
    padding: 3px 0;
    border-radius: 6px;
    cursor: pointer;
    opacity: 0.65;
  }
  .emo-cat-btn:hover { opacity: 1; background: rgba(255,255,255,0.05); }
  .emo-cat-btn.active { opacity: 1; background: rgba(168, 85, 247, 0.25); }
  .emo-grid {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    display: grid;
    grid-template-columns: repeat(8, 1fr);
    gap: 2px;
    align-content: start;
  }
  .emo-cell {
    border: none;
    background: transparent;
    font-size: 17px;
    line-height: 1.25;
    padding: 3px 0;
    border-radius: 6px;
    cursor: pointer;
    text-align: center;
  }
  .emo-cell:hover { background: rgba(255, 255, 255, 0.1); transform: scale(1.14); }
  .emo-empty {
    grid-column: 1 / -1;
    text-align: center;
    font-size: 10px;
    color: var(--text-muted);
    padding: 16px 4px;
  }

  .chat-form { display: flex; gap: 5px; width: 100%; flex: 0 0 auto; align-items: center; }
  .emo-trigger {
    border: 1px solid var(--border);
    background: var(--bg-surface);
    font-size: 15px;
    width: 32px;
    height: 31px;
    border-radius: 9px;
    cursor: pointer;
    display: grid;
    place-items: center;
    flex: 0 0 auto;
  }
  .emo-trigger.active { border-color: var(--pink); background: rgba(236, 72, 153, 0.18); }
  .chat-input {
    flex: 1;
    min-width: 0;
    padding: 7px 9px;
    border-radius: 9px;
    border: 1px solid var(--border);
    background: var(--bg-surface);
    color: var(--text);
    font-size: 12px;
    outline: none;
  }
  .chat-input:focus { border-color: var(--purple); }
  .chat-send {
    border: none;
    border-radius: 9px;
    height: 31px;
    padding: 0 12px;
    background: linear-gradient(135deg, var(--purple) 0%, var(--purple-dark) 100%);
    color: #fff;
    font-size: 11px;
    font-weight: 800;
    cursor: pointer;
    flex: 0 0 auto;
  }

  /* Mini Overlay Mode Overrides */
  body.mini-mode .room-topbar,
  body.mini-mode .main-stage-pane,
  body.mini-mode .split-resizer-v,
  body.mini-mode .split-resizer-h { display: none !important; }
  body.mini-mode .gmeet-sidebar { display: flex !important; width: 100% !important; flex: 1 !important; }
  body.mini-mode .mini-bar { display: flex; }
  body.mini-mode .mini-play-row { display: flex; }
	body.mini-mode .tiles-area { height: 216px !important; flex: 0 0 216px !important; }

  /* Modals (Help + Secret Movie Rating Journal) */
  .modal-backdrop {
    display: none;
    position: fixed;
    inset: 0;
    background: rgba(5, 6, 10, 0.78);
    z-index: 90;
    padding: 16px;
    align-items: center;
    justify-content: center;
  }
  .modal-backdrop.open { display: flex; }
  .modal-card {
    width: 100%;
    max-width: 460px;
    max-height: 90vh;
    overflow-y: auto;
    background: var(--bg-surface);
    border: 1px solid var(--border);
    border-radius: 18px;
    padding: 16px;
    box-shadow: 0 24px 60px rgba(0, 0, 0, 0.65);
  }
  .modal-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    margin-bottom: 10px;
  }
  .modal-head h2 { font-size: 15px; font-weight: 800; color: #fff; }
  .modal-close {
    border: 1px solid var(--border);
    background: var(--bg-elevated);
    color: var(--pink);
    width: 26px;
    height: 26px;
    border-radius: 8px;
    font-weight: 900;
    cursor: pointer;
  }
  .help-tabs { display: grid; grid-template-columns: repeat(4, 1fr); gap: 5px; margin-bottom: 12px; }
  .help-tab {
    border: 1px solid var(--border);
    background: var(--bg-elevated);
    color: var(--text-muted);
    font-size: 10px;
    font-weight: 800;
    padding: 6px 4px;
    border-radius: 8px;
    cursor: pointer;
  }
  .help-tab.active { background: var(--purple-dark); color: #fff; border-color: var(--purple-dark); }
  .help-pane { display: none; font-size: 12px; line-height: 1.55; color: #e5e7eb; }
  .help-pane.active { display: block; }
  .help-pane p { margin-bottom: 8px; }
  .help-pane ul { padding-left: 17px; margin-bottom: 8px; }
  .help-pane li { margin-bottom: 5px; }

  .rate-nums {
    display: grid;
    grid-template-columns: repeat(5, 1fr);
    gap: 6px;
    margin: 8px 0;
  }
  .rate-num-btn {
    border: 1px solid var(--border);
    background: var(--bg-elevated);
    color: #fff;
    font-size: 13px;
    font-weight: 800;
    padding: 8px 0;
    border-radius: 9px;
    cursor: pointer;
  }
  .rate-num-btn.picked {
    border-color: var(--pink);
    background: linear-gradient(135deg, var(--pink) 0%, var(--purple-dark) 100%);
  }
  .journal-list {
    margin-top: 10px;
    display: flex;
    flex-direction: column;
    gap: 5px;
    max-height: 140px;
    overflow-y: auto;
  }
  .journal-item {
    font-size: 11px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-soft);
    border-radius: 8px;
    padding: 6px 8px;
    color: var(--text);
  }
  .key-wrap { display: inline-flex; align-items: center; gap: 3px; flex: 0 0 auto; }
  #roomStatus { cursor: pointer; }
  .share-banner { display: none; width: 100%; padding: 5px 12px; background: linear-gradient(90deg, rgba(220,38,38,0.92), rgba(185,28,28,0.92)); color: #fff; font-size: 11px; font-weight: 800; align-items: center; justify-content: space-between; gap: 8px; flex: 0 0 auto; z-index: 30; }
  .share-banner.show { display: flex; }
  .share-stop-btn { border: 1px solid rgba(255,255,255,0.45); background: rgba(0,0,0,0.3); color: #fff; padding: 3px 10px; border-radius: 7px; font-size: 10.5px; font-weight: 800; cursor: pointer; }
  .stage-share-video { width: 100%; height: 100%; object-fit: contain; background: #000; display: none; z-index: 5; }
  .stage-share-video.show { display: block; }
  .laser-canvas { position: absolute; inset: 0; width: 100%; height: 100%; pointer-events: none; z-index: 18; }
  .laser-canvas.interactive { pointer-events: auto; cursor: crosshair; }
  .media-row-1 { display: flex !important; align-items: center; gap: 4px; flex-wrap: nowrap; }
  .cam-select { flex: 1; }
  .m-btn.sharing { background: linear-gradient(135deg, #dc2626, #991b1b); border-color: transparent; color: #fff; }
  .tile-badge-top { cursor: pointer; border: none; }
  .tile-top-actions { position: absolute; top: 5px; right: 5px; display: inline-flex; gap: 3px; z-index: 7; }
  .tile-mini-btn { border: none; background: rgba(10,12,18,0.78); color: #e5e7eb; font-size: 10px; font-weight: 800; padding: 2px 5px; border-radius: 6px; cursor: pointer; }
  .tile-mini-btn.active { background: var(--pink-dark); color: #fff; }
  .xfer-bar { display: none; flex: 0 0 auto; background: var(--bg-elevated); border: 1px solid rgba(20,184,166,0.38); border-radius: 10px; padding: 6px 8px; flex-direction: column; gap: 4px; }
  .xfer-bar.show { display: flex; }
  .xfer-top { display: flex; align-items: center; justify-content: space-between; gap: 6px; font-size: 10px; font-weight: 800; }
  .xfer-prog-track { width: 100%; height: 6px; border-radius: 999px; background: var(--bg-surface); overflow: hidden; }
  .xfer-prog-fill { height: 100%; width: 0%; background: linear-gradient(90deg, var(--teal), var(--pink)); transition: width 0.12s; }
  .chat-img { max-width: 210px; max-height: 180px; border-radius: 8px; display: block; margin-top: 3px; cursor: pointer; }
  .chat-audio { width: 205px; height: 32px; margin-top: 3px; display: block; }
  .emo-trigger.rec { border-color: var(--red); background: rgba(239,68,68,0.25); animation: pulse 1s infinite; }
  .qr-box { display: flex; justify-content: center; padding: 8px 0; }
  .share-opt-btn { width: 100%; text-align: left; padding: 10px 12px; border-radius: 12px; border: 1px solid var(--border); background: var(--bg-elevated); color: var(--text); cursor: pointer; display: flex; flex-direction: column; gap: 3px; margin-bottom: 7px; }
  .share-opt-btn:hover { border-color: var(--pink); }
  .share-opt-title { font-size: 12.5px; font-weight: 800; color: #fff; }
  .share-opt-sub { font-size: 10.5px; color: var(--text-muted); }
  .warn-note { font-size: 11px; line-height: 1.45; color: #fde68a; background: rgba(245,158,11,0.12); border: 1px solid rgba(245,158,11,0.3); border-radius: 10px; padding: 8px 10px; margin-bottom: 8px; }
  .turn-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 4px; }
	@media (max-width: 899px) { .layout-presets, #sidebarBtn, .split-resizer-v, .split-resizer-h { display: none !important; } .theater-workspace { flex-direction: column; } .main-stage-pane { flex: 0 0 42%; min-width: 100%; width: 100%; height: 42%; border-bottom: 1px solid var(--border); } .gmeet-sidebar { width: 100% !important; flex: 1 !important; min-height: 0; } .tiles-area { height: 204px !important; flex: 0 0 204px !important; } }
</style>
</head>
<body>

<!-- Screen 1: Home / Lobby -->
<div class="screen on" id="sHome">
  <div class="lobby-shell">
    <div class="lobby-card">
      <div class="sec-badge">E2EE · CINEMA · GAME ARENA</div>
      <button class="help-trigger" id="helpBtn" type="button" onclick="toggleHelp(true)" title="Help (?)">?</button>

      <svg class="logo" viewBox="0 0 100 100" xmlns="http://www.w3.org/2000/svg">
        <defs>
          <linearGradient id="heartGrad" x1="0%" y1="0%" x2="100%" y2="100%">
            <stop offset="0%" stop-color="#ec4899"/>
            <stop offset="50%" stop-color="#d946ef"/>
            <stop offset="100%" stop-color="#a855f7"/>
          </linearGradient>
        </defs>
        <path d="M50,86 C22,64 8,42 22,26 C32,15 46,20 50,32 C54,20 68,15 78,26 C92,42 78,64 50,86 Z" fill="url(#heartGrad)"/>
        <path d="M42,40 L42,62 L62,51 Z" fill="#ffffff"/>
      </svg>

      <div class="brand-title">CloseBy</div>
      <p class="tagline">private VLC cinema + full-screen game arena with video chat</p>

      <div class="pill" id="pill">
        <div class="dot"></div>
        <span id="pillTxt">Create or join a room to watch movies or play games</span>
      </div>

      <div class="warn-banner" id="legacyBanner">
        <span id="legacyBannerTxt">Old insecure VLC password found in vlcrc.</span>
        <button class="warn-btn" type="button" onclick="cleanLegacyVlc()">Clean</button>
      </div>

      <button class="btn btn-pink"   type="button" onclick="createRoom()">Create encrypted room</button>
      <button class="btn btn-purple" type="button" onclick="showJoin()">Join room</button>
      <button class="btn btn-vlc"    type="button" onclick="pickMovie()">Preload local movie file</button>

      <label class="toggle-row">
        <span>Cache room for auto-rejoin (Wi-Fi / restart)</span>
        <input type="checkbox" id="cacheRoomToggle" checked onchange="toggleCacheRoom(this.checked)">
      </label>
      <label class="toggle-row">
        <span>Share video filename with partner (E2EE)</span>
        <input type="checkbox" id="shareTitleToggle" onchange="toggleShareTitle(this.checked)">
      </label>

      <div class="setup-card">
        <div class="setup-title"><span>hangout readiness</span><span>v1.0.8</span></div>
        <div class="check-list">
          <div class="check-item warn" id="setupVlc"><span><span class="check-dot"></span> Safe VLC engine</span><span class="check-value" id="setupVlcTxt">standby</span></div>
          <div class="check-item warn" id="setupMedia"><span><span class="check-dot"></span> Local movie</span><span class="check-value" id="setupMediaTxt">choose or drag</span></div>
          <div class="check-item warn" id="setupRelay"><span><span class="check-dot"></span> Encrypted room</span><span class="check-value" id="setupRelayTxt">not joined</span></div>
        </div>
      </div>

      <button class="btn btn-ghost" type="button" onclick="quitApp()">Quit CloseBy</button>
    </div>
  </div>
</div>

<!-- Screen 2: Join Room -->
<div class="screen" id="sJoin">
  <div class="lobby-shell">
    <div class="lobby-card">
      <div class="brand-title">Join Encrypted Room</div>
      <p class="tagline">Paste the host's 16-character room key (host must admit you)</p>
      <input class="code-input" id="codeIn" type="text" maxlength="32" placeholder="XXXX-XXXX-XXXX-XXXX" autocomplete="off" spellcheck="false">
      <input class="g-input" id="nickIn" type="text" maxlength="32" placeholder="Your name (optional, encrypted)" autocomplete="off" style="width:100%;text-align:center;margin-bottom:8px">
      <div class="warn-note" id="joinWaitBox" style="display:none;text-align:center">
        <div id="joinWaitMsg">🔒 Waiting for host to admit you...</div>
        <div id="joinWaitCode" style="margin-top:4px;font-size:15px;letter-spacing:3px"></div>
      </div>
      <div class="join-error" id="joinError"></div>
      <button class="btn btn-purple" id="joinSubmitBtn" type="button" onclick="joinRoom()">Request to Join Room</button>
      <button class="btn btn-ghost" id="joinCancelBtn" type="button" onclick="cancelJoinRequest()" style="display:none;color:#fca5a5">Cancel Join Request</button>
      <button class="btn btn-ghost" id="joinBackBtn" type="button" onclick="backFromJoin()">Back to lobby</button>
    </div>
  </div>
</div>

<!-- Screen 3: Dual-Mode Cinema + Full-Screen Game Arena -->
<div class="screen" id="sRoom">
  <!-- Top Compact Header with Cinema / Games Switcher -->
  <header class="room-topbar">
    <div class="topbar-left">
      <span class="brand-chip">CloseBy</span>
      <div class="stage-mode-switch" title="Switch main stage between Movie Cinema and Full-Screen Game Arena">
        <button class="mode-tab active" id="modeCinemaBtn" type="button" onclick="switchStageMode('cinema', false)">🎬 Cinema</button>
        <button class="mode-tab" id="modeArenaBtn" type="button" onclick="switchStageMode('arena', false)">🎮 Games</button>
      </div>
      <div class="key-wrap">
        <button class="room-key-badge" id="codeBox" type="button" onclick="copyInvite()" title="Click to copy room invite">
          <span>KEY:</span>
          <span id="codeDigits">••••-••••</span>
        </button>
        <button class="top-btn" id="keyPeekBtn" type="button" onclick="toggleKeyPeek()" title="Show or hide room key">👁</button>
      </div>
      <div class="health-strip">
        <span class="h-pill warn" id="roomStatus" onclick="manualReconnectRelay()" title="Click to force a clean sync/chat WebSocket reconnect">Waiting for partner...</span>
        <span class="h-pill" id="matchHealth">Match: Unknown</span>
        <span class="h-pill" id="partnerHealth">Partner: Waiting</span>
        <button class="h-pill break-pill" id="breakPill" type="button" onclick="stopBreakTimer(true)" title="Click to end break timer">☕ Break 05:00</button>
        <button class="h-pill invite-pill" id="arenaInvitePill" type="button" onclick="acceptArenaInvite()">🎮 Join Game</button>
      </div>
    </div>
    <div class="topbar-right">
      <div class="layout-presets" title="Quick resize presets (or drag divider bars)">
        <button class="preset-chip" id="presetCinema" type="button" onclick="setLayoutPreset('cinema')">Cinema</button>
        <button class="preset-chip active" id="presetBalanced" type="button" onclick="setLayoutPreset('balanced')">Balanced</button>
        <button class="preset-chip" id="presetCall" type="button" onclick="setLayoutPreset('call')">Call</button>
      </div>
      <button class="top-btn" type="button" onclick="openQrModal()" title="Offline QR Pairing &amp; Switch Device">📱 QR</button>
      <button class="top-btn" type="button" onclick="openSendFilePicker()" title="Send Movie or .srt file directly P2P">📦 Send</button>
      <button class="top-btn" id="readyBtn" type="button" onclick="markReady()" title="Let partner know you're ready">Ready</button>
      <button class="top-btn mode-btn" id="vlcModeBtn" type="button" onclick="toggleVlcMode()" title="Mode B: Switch between Embedded VLC and Pop-Out Desktop VLC">Pop Out VLC</button>
      <button class="top-btn" id="sidebarBtn" type="button" onclick="toggleSidebar()" title="Show or hide right video/chat sidebar">Hide Sidebar</button>
      <button class="top-btn" id="miniModeBtn" type="button" onclick="setMiniMode(true)" title="Float compact tiles + chat over external apps (M)">Mini</button>
      <button class="top-btn" id="pinBtn" type="button" onclick="togglePin()" title="Keep window always on top">Pin</button>
      <button class="top-btn" type="button" onclick="toggleHelp(true)" title="Help (?)">?</button>
      <button class="top-btn" type="button" onclick="leaveRoom()">Leave</button>
      <button class="top-btn danger" type="button" onclick="quitApp()">Quit</button>
    </div>
  </header>
  <div class="share-banner" id="shareBanner">
    <span id="shareBannerTxt">🔴 Sharing Screen — Enable Do Not Disturb to hide notifications</span>
    <button class="share-stop-btn" type="button" onclick="stopScreenShare()">Stop Share</button>
  </div>

  <!-- Main Horizontal Split: Left Dual-Mode Stage + Resizer + Right Video/Chat Sidebar -->
  <div class="theater-workspace" id="theaterWorkspace">
    <main class="main-stage-pane">
      <!-- MODE 1: Cinema (Embedded VLC + Bottom Controls) -->
      <section class="vlc-pane">
        <div class="vlc-viewport" id="vlcViewport">
          <video class="stage-share-video" id="stageShareVideo" autoplay playsinline muted></video>
          <canvas class="laser-canvas" id="laserCanvas"></canvas>
          <div class="stage-card" id="stageCard">
            <h3 id="stageTitle">Open Your Local Movie</h3>
            <p id="stageDesc">Click <strong>Open Movie File</strong> or drag &amp; drop a video / <code>.srt</code> file onto the window. Or switch to <strong>🎮 Games</strong> above anytime!</p>
            <div class="stage-actions">
              <button class="stage-cta" type="button" onclick="pickMovie()">Open Movie File</button>
              <button class="stage-cta alt" type="button" onclick="switchStageMode('arena', false)">🎮 Open Game Arena</button>
              <button class="stage-cta alt" id="stageLaunchBtn" type="button" style="display:none" onclick="launchVLC()">Launch Pop-Out VLC</button>
              <button class="stage-cta alt" id="stageEmbedBtn" type="button" style="display:none" onclick="setVlcModeExplicit(true)">Embed Back in App</button>
            </div>
          </div>
          <div class="stage-reactions" id="stageReactions"></div>
        </div>

        <!-- Bottom Theater Controls + Sync/Sub Popover + GMeet Reactions -->
        <div class="player-bar">
          <!-- Sync Cut Offset + Subtitle Timing Popover -->
          <div class="sync-popover" id="syncPopover">
            <div class="set-head">
              <span>🎛️ Sync Offset &amp; Subtitle Nudge</span>
              <button class="emo-close-btn" type="button" onclick="toggleSyncPopover(false)">✕</button>
            </div>
            <div class="pop-row" title="Shift your timeline if your movie rip starts earlier/later than your partner's">
              <span>Cut Sync Offset</span>
              <div class="nudge-group">
                <button class="p-btn" type="button" onclick="nudgeSyncOffset(-0.5)">-0.5s</button>
                <span class="nudge-val" id="syncOffsetLbl">0.0s</span>
                <button class="p-btn" type="button" onclick="nudgeSyncOffset(0.5)">+0.5s</button>
                <button class="p-btn" type="button" onclick="setSyncOffsetVal(0)">0</button>
              </div>
            </div>
            <div class="pop-row" title="Nudge VLC subtitle timing without popping out VLC">
              <span>Subtitle Delay</span>
              <div class="nudge-group">
                <button class="p-btn" type="button" onclick="nudgeSubDelay(-0.25)">-250ms</button>
                <span class="nudge-val" id="subDelayLbl">0.00s</span>
                <button class="p-btn" type="button" onclick="nudgeSubDelay(0.25)">+250ms</button>
                <button class="p-btn" type="button" onclick="setSubDelayVal(0)">0</button>
              </div>
            </div>
            <div class="pop-row">
              <span>☕ Synced Break</span>
              <div class="nudge-group">
                <button class="p-btn" type="button" onclick="startBreakTimer(5)">5 min</button>
                <button class="p-btn" type="button" onclick="startBreakTimer(10)">10 min</button>
                <button class="p-btn" type="button" onclick="stopBreakTimer(true)">Clear</button>
              </div>
            </div>
          </div>

          <div class="scrub-row">
            <span class="time-lbl" id="curTimeLbl">0:00:00</span>
            <input class="scrub-slider" id="scrubSlider" type="range" min="0" max="100" value="0" step="1">
            <span class="time-lbl right" id="durTimeLbl">0:00:00</span>
          </div>
          <div class="controls-row">
            <div class="ctrl-group">
              <button class="p-btn primary" id="playPauseBtn" type="button" onclick="togglePlayPause()">Play</button>
              <button class="p-btn" type="button" onclick="seekRelative(-10)" title="Rewind 10 seconds">-10s</button>
              <button class="p-btn" type="button" onclick="seekRelative(10)" title="Forward 10 seconds">+10s</button>
              <button class="p-btn" type="button" onclick="syncNow()" title="Match partner's exact timestamp">Sync</button>
              <button class="p-btn" id="syncToolsBtn" type="button" onclick="toggleSyncPopover()" title="Cut Sync Offset, Subtitle Delay (-250ms/+250ms), and Synced Break Timer">🎛️ Tune</button>
              <button class="p-btn" type="button" onclick="pickMovie()" title="Open another local video file">Open</button>
            </div>

            <!-- GMeet Style Reaction Strip -->
            <div class="stage-react-strip" title="Send floating reaction onto the movie screen">
              <button class="s-react-btn" type="button" onclick="sendReaction('💖')">💖</button>
              <button class="s-react-btn" type="button" onclick="sendReaction('👍')">👍</button>
              <button class="s-react-btn" type="button" onclick="sendReaction('🎉')">🎉</button>
              <button class="s-react-btn" type="button" onclick="sendReaction('👏')">👏</button>
              <button class="s-react-btn" type="button" onclick="sendReaction('😂')">😂</button>
              <button class="s-react-btn" type="button" onclick="sendReaction('😮')">😮</button>
              <button class="s-react-btn" type="button" onclick="sendReaction('😢')">😢</button>
              <button class="s-react-btn" type="button" onclick="sendReaction('🔥')">🔥</button>
              <button class="s-react-btn more" type="button" onclick="openReactionEmojiPicker()" title="Float any emoji">+</button>
            </div>

            <div class="ctrl-group">
              <div class="vol-wrap" title="Your local movie volume (never changes your partner's volume)">
                <span>Vol</span>
                <input class="vol-slider" id="vlcVolSlider" type="range" min="0" max="125" value="100" oninput="onVlcVolumeInput(this.value)">
                <span id="vlcVolLbl">100%</span>
                <span class="duck-pill" id="duckPill">DUCKED</span>
              </div>
              <select class="track-select" id="audioTrackSel" onchange="onAudioTrackChange(this.value)" title="Switch VLC audio track">
                <option value="">Audio</option>
              </select>
              <select class="track-select" id="subTrackSel" onchange="onSubTrackChange(this.value)" title="Switch VLC subtitle track">
                <option value="">Subs</option>
                <option value="-1">Subs: Off</option>
              </select>
              <button class="p-btn" type="button" onclick="pickSubtitle()" title="Load external .srt / .ass subtitle file">+SRT</button>
              <button class="p-btn" id="laserBtn" type="button" onclick="toggleLaserMode()" title="Shine synchronized glowing laser pointer over shared screen">✨ Laser</button>
              <button class="p-btn accent" type="button" onclick="toggleRateModal(true)" title="Secret simultaneous 1-10 movie rating + local journal">⭐ Rate</button>
              <button class="p-btn" id="fsBtn" type="button" onclick="toggleFullscreen()" title="Toggle Fullscreen Theater (F)">Full</button>
            </div>
          </div>
        </div>
      </section>

      <!-- MODE 2: Full-Screen Game Arena -->
      <section class="arena-pane" id="arenaPane">
        <div class="arena-header">
          <div class="arena-title-row">
            <button class="g-btn" id="arenaBackBtn" type="button" style="display:none" onclick="openArenaLauncher()">← All Games</button>
            <span class="arena-title" id="arenaTitle">🎮 CloseBy Game Arena</span>
            <span class="arena-sub" id="arenaSub">Play full-screen encrypted games while talking &amp; watching each other on video!</span>
          </div>
          <div class="ctrl-group">
            <button class="g-btn" id="arenaInviteBtn" type="button" style="display:none" onclick="sendArenaInvite()">📣 Invite Partner</button>
            <button class="g-btn" type="button" onclick="toggleRateModal(true)">⭐ Movie Journal</button>
            <button class="g-btn" type="button" onclick="toggleFullscreen()" title="Fullscreen (F)">Full</button>
          </div>
        </div>

        <div class="arena-body" id="arenaBody"></div>
        <div class="stage-reactions" id="arenaReactions"></div>

        <div class="arena-footer-bar">
          <span class="arena-sub">Send live floating reactions across the game arena:</span>
          <div class="stage-react-strip">
            <button class="s-react-btn" type="button" onclick="sendReaction('💖')">💖</button>
            <button class="s-react-btn" type="button" onclick="sendReaction('😂')">😂</button>
            <button class="s-react-btn" type="button" onclick="sendReaction('🎉')">🎉</button>
            <button class="s-react-btn" type="button" onclick="sendReaction('👏')">👏</button>
            <button class="s-react-btn" type="button" onclick="sendReaction('😮')">😮</button>
            <button class="s-react-btn" type="button" onclick="sendReaction('🔥')">🔥</button>
            <button class="s-react-btn more" type="button" onclick="openReactionEmojiPicker()" title="Float any emoji">+</button>
          </div>
        </div>
      </section>
    </main>

    <!-- Draggable Horizontal Divider: Stage <-> Sidebar -->
    <div class="split-resizer-v" id="sidebarResizer" title="Drag left/right to resize Stage &amp; Video Sidebar (double-click to reset)"></div>

    <!-- Right: Resizable 4:3 Video Tiles + 100% Dedicated Encrypted Chat -->
    <aside class="gmeet-sidebar" id="gmeetSidebar">
      <div class="mini-bar" id="miniBar">
        <div class="mini-status">
          <div class="dot" id="miniDot"></div>
          <span class="mini-status-txt" id="miniStatusTxt">CloseBy E2EE</span>
        </div>
        <div class="mini-actions">
          <button class="m-btn on" id="miniPinBtn" type="button" onclick="togglePin()">Pinned</button>
          <button class="m-btn" type="button" onclick="setMiniMode(false)">Expand</button>
        </div>
      </div>

      <div class="mini-reactions" id="miniReactions"></div>

      <!-- Camera, Mic, Framing, Anti-Echo & Settings Gear -->
      <div class="media-toolbar">
        <div class="media-row-1">
          <button class="m-btn" id="camToggleBtn" type="button" onclick="toggleCam()">Cam Off</button>
          <button class="m-btn" id="micToggleBtn" type="button" onclick="toggleMic()">Mic Off</button>
          <button class="m-btn" id="shareToggleBtn" type="button" onclick="openShareModal()" title="Share Screen, Window, Clip/Slide or Camera">🖥️ Share</button>
          <select class="cam-select" id="camQuality" onchange="onQualityChange()">
            <option value="auto" selected>Auto (Adaptive)</option>
            <option value="144p">144p (~55MB/h)</option>
            <option value="240p">240p (~110MB/h)</option>
            <option value="360p">360p (~225MB/h)</option>
            <option value="480p">480p (~380MB/h)</option>
            <option value="540p">540p qHD (~540MB/h)</option>
            <option value="720p">720p HD (~900MB/h)</option>
            <option value="1080p">1080p FHD</option>
            <option value="lite">Lite (~15MB/h)</option>
          </select>
          <button class="m-btn" id="fitModeBtn" type="button" onclick="toggleTileFit()" title="Full Uncropped 4:3 Face (Fit) vs Zoom Fill">Fit</button>
          <button class="m-btn" id="spotlightBtn" type="button" onclick="toggleSpotlight()" title="Expand Partner video with corner PiP Self tile">⤢</button>
          <button class="m-btn" id="settingsGearBtn" type="button" onclick="toggleSettingsPopover()" title="Devices (Cam/Mic/Speaker), Anti-Echo Gate Meter, Low-Light Boost, Chimes &amp; Themes">⚙️</button>
        </div>
        <div class="media-row-2">
          <button class="m-chip on" id="antiEchoBtn" type="button" onclick="toggleAntiEcho()" title="Voice-Band Filter + Noise Gate + No Auto-Gain Boost">Anti-Echo: ON</button>
          <button class="m-chip" id="autoDuckBtn" type="button" onclick="toggleAutoDuck()" title="Optional local-only movie ducking while speaking (OFF by default)">Auto-Duck: OFF</button>
          <button class="m-chip" id="pttBtn" type="button" onclick="togglePTT()" title="Optional Push-to-Talk: hold V key to speak">PTT (V): OFF</button>
        </div>
      </div>

      <!-- ⚙️ Hardware Devices, Live Mic Gate Meter, Low-Light Boost, Chimes & Room Themes -->
      <div class="settings-popover" id="settingsPopover">
        <div class="set-head">
          <span>⚙️ Audio, Video &amp; Room Settings</span>
          <button class="emo-close-btn" type="button" onclick="toggleSettingsPopover(false)">✕</button>
        </div>
        <div class="set-field">
          <span>Partner Max Receive Cap (RX Cap)</span>
          <select class="cam-select" id="rxCapSel" onchange="onRxCapChange(this.value)">
            <option value="">Uncapped (Partner's choice)</option>
            <option value="144p">Cap Partner at 144p</option>
            <option value="240p">Cap Partner at 240p</option>
            <option value="360p">Cap Partner at 360p</option>
            <option value="480p">Cap Partner at 480p</option>
            <option value="720p">Cap Partner at 720p</option>
          </select>
        </div>
        <div class="set-field">
          <span>Webcam</span>
          <select class="cam-select" id="camDeviceSel" onchange="onDeviceSelectionChange()"><option value="">System Default Camera</option></select>
        </div>
        <div class="set-field">
          <span>Microphone</span>
          <select class="cam-select" id="micDeviceSel" onchange="onDeviceSelectionChange()"><option value="">System Default Mic</option></select>
        </div>
        <div class="set-field">
          <span>Partner Voice Speaker</span>
          <select class="cam-select" id="spkDeviceSel" onchange="onSpeakerDeviceChange(this.value)"><option value="">System Default Speaker</option></select>
        </div>
        <div class="set-field">
          <div class="pop-row">
            <span>Anti-Echo Voice Gate Threshold</span>
            <span id="gateThreshLbl">17</span>
          </div>
          <div class="mic-meter-track">
            <div class="mic-meter-fill" id="micMeterFill"></div>
            <div class="mic-gate-marker" id="micGateMarker"></div>
          </div>
          <input class="scrub-slider" id="gateThreshSlider" type="range" min="5" max="60" value="17" oninput="onGateThreshInput(this.value)">
        </div>
        <div class="set-toggles">
          <button class="m-chip" id="lowLightBtn" type="button" onclick="toggleLowLightBoost()">🌙 Low-Light: OFF</button>
          <button class="m-chip on" id="chimesBtn" type="button" onclick="toggleChimes()">🔔 Chimes: ON</button>
        </div>
        <div class="set-field">
          <span>Room Theme (Local)</span>
          <div class="theme-row">
            <button class="m-chip on" id="themeBtnMidnight" type="button" onclick="setRoomTheme('midnight')">Midnight</button>
            <button class="m-chip" id="themeBtnAmber" type="button" onclick="setRoomTheme('amber')">Warm Amber</button>
            <button class="m-chip" id="themeBtnOled" type="button" onclick="setRoomTheme('oled')">OLED Black</button>
          </div>
        </div>
        <div class="set-field">
          <span>Custom TURN Server (Optional, for strict 5G HD P2P)</span>
          <input class="g-input" id="turnUrlIn" type="text" style="font-size:11px;padding:4px 7px" placeholder="turn:host:3478">
          <div class="turn-grid">
            <input class="g-input" id="turnUserIn" type="text" style="font-size:11px;padding:4px 7px" placeholder="Username">
            <input class="g-input" id="turnPassIn" type="password" style="font-size:11px;padding:4px 7px" placeholder="Credential">
          </div>
          <button class="m-btn" type="button" onclick="saveTurnSettings()">Save TURN &amp; Restart ICE</button>
        </div>
      </div>

			<!-- Stacked Vertical Video Tiles (Partner Top, You Bottom) -->
      <div class="tiles-area" id="tilesArea">
        <div class="tiles-grid">
          <div class="gmeet-tile partner-tile" id="partnerTile" ondblclick="toggleSpotlight()" title="Double-click to expand Partner tile">
            <video class="tile-video" id="remoteVideo" autoplay playsinline muted></video>
            <img class="tile-lite" id="remoteLiteImg" alt="Partner Lite Video">
            <div class="tile-avatar" id="partnerAvatar">
              <div class="avatar-circle">P</div>
              <div class="avatar-sub" id="partnerTileSub">Waiting for partner...</div>
            </div>
            <button class="tile-badge-top" id="camBadge" type="button" onclick="showCallStatsToast()" title="Click for live resolution, ping &amp; 3-emoji DTLS verification">cam &amp; mic off</button>
            <div class="tile-top-actions">
              <button class="tile-mini-btn" id="stagePinBtn" type="button" onclick="toggleRemoteOnStage()" title="Show Partner shared screen or video on big stage">📺</button>
              <button class="tile-mini-btn" id="pipOsBtn" type="button" onclick="toggleNativePiP()" title="Float Partner in OS Picture-in-Picture">⧉</button>
            </div>
            <div class="tile-label">
              <span>Partner</span>
              <span id="partnerTileTime"></span>
            </div>
            <div class="partner-vol-box" title="Local partner voice volume (click Spk to mute)">
              <button class="spk-mute-btn" id="partnerMuteBtn" type="button" onclick="togglePartnerMute()">Spk</button>
              <input class="partner-vol-slider" id="partnerVolSlider" type="range" min="0" max="100" value="80" oninput="onPartnerVolumeInput(this.value)">
            </div>
          </div>

          <div class="gmeet-tile self-tile" id="selfTile">
            <button class="pip-tuck-btn" id="pipHideBtn" type="button" onclick="togglePipTuck()" title="Minimize or restore self PiP">–</button>
            <video class="tile-video mirror" id="localVideo" autoplay playsinline muted></video>
            <div class="tile-avatar" id="selfAvatar">
              <div class="avatar-circle">YOU</div>
              <div class="avatar-sub" id="selfTileSub">Cam &amp; Mic off</div>
            </div>
            <div class="tile-label">
              <span class="gate-dot" id="gateDot" title="Green when voice gate is transmitting"></span>
              <span id="selfLabelTxt">You (Muted)</span>
            </div>
            <button class="ptt-hold-btn" id="pttHoldBtn" type="button">Hold (V)</button>
          </div>
        </div>
      </div>

      <!-- Draggable Vertical Divider: Camera Tiles <-> Chat -->
      <div class="split-resizer-h" id="tilesResizer" title="Drag up/down to resize camera tiles (double-click to reset)"></div>

      <!-- Mini Overlay Controls -->
      <div class="mini-play-row">
        <div class="mini-play-btns">
          <button class="p-btn primary" id="miniPlayBtn" type="button" onclick="togglePlayPause()">Play / Pause</button>
          <button class="p-btn" type="button" onclick="syncNow()">Sync Now</button>
        </div>
        <div class="mini-react-row">
          <button class="s-react-btn" type="button" onclick="sendReaction('💖')">💖</button>
          <button class="s-react-btn" type="button" onclick="sendReaction('👍')">👍</button>
          <button class="s-react-btn" type="button" onclick="sendReaction('🎉')">🎉</button>
          <button class="s-react-btn" type="button" onclick="sendReaction('😂')">😂</button>
          <button class="s-react-btn" type="button" onclick="sendReaction('😮')">😮</button>
          <button class="s-react-btn" type="button" onclick="sendReaction('🔥')">🔥</button>
        </div>
      </div>

      <div class="xfer-bar" id="xferBar">
        <div class="xfer-top">
          <span id="xferLabel">📦 Transferring...</span>
          <div class="ctrl-group">
            <button class="m-btn" id="xferLoadBtn" type="button" style="display:none" onclick="loadLastSavedMedia()">🎬 Load</button>
            <button class="m-btn" id="xferSpeedBtn" type="button" onclick="toggleXferThrottle()">Call-Safe</button>
            <button class="m-btn" type="button" onclick="cancelActiveTransfer()">✕</button>
          </div>
        </div>
        <div class="xfer-prog-track"><div class="xfer-prog-fill" id="xferProgFill"></div></div>
      </div>

      <!-- 100% Dedicated Encrypted Chat + Gboard Emoji Picker -->
      <div class="chat-card" id="chatCard">
        <div class="chat-header">
          <span>💬 Encrypted Chat</span>
          <span id="chatStateTxt">in-memory E2EE</span>
        </div>
        <div class="chat-feed" id="chatFeed">
          <div class="chat-empty">Private AES-256-GCM chat. Stays visible during movies &amp; games!</div>
        </div>

        <!-- Gboard-Style Searchable Categorized Emoji Picker -->
        <div class="gboard-picker" id="emojiPicker">
          <div class="emo-top">
            <input class="emo-search" id="emoSearchIn" type="text" placeholder="Search emojis (heart, laugh, popcorn...)" autocomplete="off">
            <span class="emo-mode-tag" id="emoModeLbl">Chat</span>
            <button class="emo-close-btn" type="button" onclick="closeEmojiPicker()" title="Close">✕</button>
          </div>
          <div class="emo-cats" id="emoCatBar"></div>
          <div class="emo-grid" id="emoGrid"></div>
        </div>

        <div class="chat-form">
          <button class="emo-trigger" id="emoTriggerBtn" type="button" onclick="toggleChatEmojiPicker()" title="Gboard Emoji Picker">😊</button>
          <button class="emo-trigger" type="button" onclick="triggerChatPhotoPick()" title="Send Photo (or Ctrl+V paste)">📷</button>
          <button class="emo-trigger" id="voiceNoteBtn" type="button" onclick="toggleVoiceNoteRecord()" title="Record &amp; Send Voice Note">🎙️</button>
          <input class="chat-input" id="chatIn" type="text" maxlength="400" placeholder="Message partner (or guess word)..." autocomplete="off">
          <button class="chat-send" type="button" onclick="sendChat()">Send</button>
        </div>
      </div>
    </aside>
  </div>
</div>

<!-- Secret Post-Movie Rating & Date Journal Modal -->
<div class="modal-backdrop" id="rateModal" onclick="if(event.target===this)toggleRateModal(false)">
  <div class="modal-card">
    <div class="modal-head">
      <h2>⭐ Secret Movie Rating &amp; Journal</h2>
      <button class="modal-close" type="button" onclick="toggleRateModal(false)">X</button>
    </div>
    <div id="rateModalBody"></div>
  </div>
</div>

<!-- Help Modal -->
<div class="modal-backdrop" id="helpModal" onclick="if(event.target===this)toggleHelp(false)">
  <div class="modal-card">
    <div class="modal-head">
      <h2>CloseBy v1.0.8 Help</h2>
      <button class="modal-close" type="button" onclick="toggleHelp(false)">X</button>
    </div>
    <div class="help-tabs">
      <button class="help-tab active" type="button" data-tab="quick" onclick="openHelpTab('quick',this)">Cinema &amp; Arena</button>
      <button class="help-tab" type="button" data-tab="games" onclick="openHelpTab('games',this)">Full Games</button>
      <button class="help-tab" type="button" data-tab="tune" onclick="openHelpTab('tune',this)">Devices &amp; Tune</button>
      <button class="help-tab" type="button" data-tab="keys" onclick="openHelpTab('keys',this)">Shortcuts</button>
    </div>
    <div class="help-pane active" id="pane-quick">
      <p><strong>🎬 Cinema Mode:</strong> Open or drag-and-drop a local movie / <code>.srt</code> file onto the window. VLC embeds cleanly on the left with synchronized playback and on-screen GMeet reactions.</p>
      <p><strong>🎮 Game Arena:</strong> Click <strong>🎮 Games</strong> in the top bar anytime to auto-pause the movie and turn the big left stage into a full-screen 2-player game room while keeping video chat &amp; text chat live on the right!</p>
      <p><em>Both devices must run v1.0.8. Originally inspired by togetherly.</em></p>
    </div>
    <div class="help-pane" id="pane-games">
      <ul>
        <li><strong>🎨 Draw &amp; Guess:</strong> Full-stage canvas + color palette + 60s timer; partner guesses directly in Chat!</li>
        <li><strong>🚢 Battleship:</strong> Dual 8×8 ocean fleets with auto-place, rotation, and hit/sunk effects.</li>
        <li><strong>🔴🟡 Connect 4</strong> &amp; <strong>♟️ Checkers:</strong> Classic full-stage strategy boards.</li>
        <li><strong>🟩 Wordle Duel:</strong> Pick a secret 5-letter word and watch your partner crack it live.</li>
        <li><strong>🍿 Who Picks? / 💕 Date Prompts / 🎬 Scene Bets:</strong> Upgraded full-stage date cards + <strong>⭐ Movie Rating Journal</strong>.</li>
      </ul>
    </div>
    <div class="help-pane" id="pane-tune">
      <ul>
        <li><strong>🎛️ Tune (Player Bar):</strong> Adjust <strong>Cut Sync Offset</strong> (<code>±10s</code>) for different movie rips, nudge <strong>Subtitle Delay</strong> (<code>±250ms</code>), or start a synced <strong>☕ Break Timer</strong>.</li>
        <li><strong>⚙️ Settings (Sidebar):</strong> Pick specific Webcam, Mic, and Speaker devices, tune the live <strong>Anti-Echo Gate</strong> slider, toggle <strong>🌙 Low-Light Boost</strong> &amp; <strong>🔔 Chimes</strong>, and switch Room Themes.</li>
      </ul>
    </div>
    <div class="help-pane" id="pane-keys">
      <ul>
        <li><strong>Space</strong> — Play / Pause movie (even after clicking embedded VLC!)</li>
        <li><strong>F</strong> — Toggle Fullscreen (<strong>Esc</strong> exits fullscreen / closes popovers)</li>
        <li><strong>V (Hold)</strong> — Push-to-Talk when PTT mode is enabled</li>
        <li><strong>M</strong> — Toggle compact Always-on-Top Mini Overlay</li>
        <li><strong>?</strong> — Open or close Help</li>
      </ul>
    </div>
  </div>
</div>

<div class="modal-backdrop" id="qrModal" onclick="if(event.target===this)toggleQrModal(false)">
  <div class="modal-card">
    <div class="modal-head"><h2>📱 QR Pairing &amp; Switch Device</h2><button class="modal-close" type="button" onclick="toggleQrModal(false)">X</button></div>
    <p style="font-size:11.5px;color:var(--text-muted);margin-bottom:6px">Scan with your iPhone, iPad, or Android camera. Room key stays in <code>#room=</code> hash (never logged by servers).</p>
    <div class="qr-box" id="qrSvgBox"></div>
    <div class="set-field" style="margin-bottom:8px"><span>Mobile PWA Base URL (Render or GitHub Pages)</span><input class="g-input" id="qrBaseUrlIn" type="url" style="width:100%" oninput="updateQrPreview()"></div>
    <div class="bet-options"><button class="g-btn primary" type="button" onclick="copyMobileHashLink()">📋 Copy #Link</button><button class="g-btn" id="handoffBtn" type="button" onclick="toggleDeviceHandoff()">📱 Switch My Device</button></div>
    <div class="warn-note" id="handoffNote" style="display:none;margin-top:8px;margin-bottom:0"></div>
  </div>
</div>
<div class="modal-backdrop" id="shareModal" onclick="if(event.target===this)toggleShareModal(false)">
  <div class="modal-card">
    <div class="modal-head"><h2>🖥️ Share Screen or Media</h2><button class="modal-close" type="button" onclick="toggleShareModal(false)">X</button></div>
    <div class="warn-note">🔒 <strong>Privacy Reminder:</strong> Prefer sharing a <strong>Single Window or Tab</strong> and enable <strong>Do Not Disturb</strong> so notifications stay private. Your top-bar room key stays masked automatically.</div>
    <button class="share-opt-btn" id="shareOsBtn" type="button" onclick="startOsScreenShare()"><span class="share-opt-title">🖥️ Live OS Screen / Window / Tab</span><span class="share-opt-sub" id="shareOsSub">Native getDisplayMedia() with crisp text mode &amp; Laser Pointer.</span></button>
    <button class="share-opt-btn" type="button" onclick="triggerClipSlideShare()"><span class="share-opt-title">🎞️ Live Video Clip / Photo-Slide Stream</span><span class="share-opt-sub">Streams a local video clip or image slide directly via canvas capture.</span></button>
    <button class="share-opt-btn" type="button" onclick="startRearCamShare()"><span class="share-opt-title">📷 Un-Mirrored Camera Point</span><span class="share-opt-sub">Streams your camera without selfie mirroring to show documents or surroundings.</span></button>
  </div>
</div>
<div class="modal-backdrop" id="xferConsentModal">
  <div class="modal-card">
    <div class="modal-head"><h2>📦 Incoming Encrypted File</h2><button class="modal-close" type="button" onclick="rejectIncomingTransfer()">X</button></div>
    <div class="g-status-banner" id="xferOfferInfo" style="margin-bottom:8px">Partner wants to send a file</div>
    <div class="warn-note">Only verified video &amp; subtitle files are allowed. Streams directly to disk via Windows Save As with 1 MB SHA-256 block verification &amp; <code>.part</code> resume.</div>
    <div class="bet-options"><button class="g-btn primary" type="button" onclick="acceptIncomingTransfer()">✅ Choose Save Location</button><button class="g-btn" type="button" onclick="rejectIncomingTransfer()">Decline</button></div>
  </div>
</div>
<div class="modal-backdrop" id="admitModal">
  <div class="modal-card">
    <div class="modal-head"><h2>🔐 Incoming Join Request</h2><button class="modal-close" type="button" onclick="declinePendingGuest()">X</button></div>
    <div class="g-status-banner" id="admitGuestInfo" style="margin-bottom:8px">Someone with the room key wants to join</div>
    <div class="warn-note" style="text-align:center">Verify this 3-emoji code matches your partner's screen before admitting:<div id="admitVerifyEmojis" style="font-size:20px;letter-spacing:4px;margin-top:5px"></div></div>
    <div class="bet-options"><button class="g-btn primary" type="button" onclick="admitPendingGuest()">✅ Admit Partner</button><button class="g-btn" type="button" onclick="declinePendingGuest()">Decline</button></div>
  </div>
</div>
<input type="file" id="chatPhotoInput" accept="image/*" style="display:none">
<input type="file" id="clipSlideInput" accept="video/*,image/*" style="display:none">
<input type="file" id="sendFileInput" accept=".mkv,.mp4,.mov,.m4v,.webm,.avi,.ts,.srt,.ass,.ssa,.vtt,.sub" style="display:none">
<video id="clipShareSource" playsinline muted loop style="display:none"></video>
<canvas id="clipShareCanvas" width="960" height="540" style="display:none"></canvas>
<audio id="remoteAudio" autoplay></audio>
<canvas id="liteCanvas" width="160" height="120" style="display:none"></canvas>
<canvas id="reactSpriteCanvas" width="164" height="44" style="display:none"></canvas>

<script>
let roomCode = '';
let mySid = '';
let mySeatId = '';
let peerSid = '';
let pendingAdmitSeat = '';
let isHostRoom = false;
let localInfo = { ok: false, filename: '', duration: 0, curSec: 0, time: '0:00:00', state: '', embedded: true };
let partnerInfo = { online: false, filename: '', duration: 0, time: '', state: '' };
let localReady = false;
let remoteReady = false;
let isMiniMode = false;
let isPinned = false;
let isFullscreenMode = false;
let sidebarCollapsed = false;
let isEmbeddedVlc = true;
let isScrubbing = false;
let syncTimeoutTimer = null;

// Dual-Mode Stage State: 'cinema' | 'arena'
let activeStageMode = 'cinema';
let pendingArenaInvite = null; // { gameId, title }

// Sync Offset, Sub Delay & Synced Break Timer State
let syncOffsetSec = 0;
let subDelaySec = 0;
let breakEndEpoch = 0;
let breakTickTimer = null;

// Strictly Local Per-Person Preferences (persisted in localStorage)
function loadLocalNumber(key, fallback, minVal, maxVal) {
  try {
    const raw = localStorage.getItem(key);
    if (raw === null) return fallback;
    const n = Number(raw);
    if (Number.isFinite(n)) return Math.max(minVal, Math.min(maxVal, n));
  } catch (_) {}
  return fallback;
}
function loadLocalStr(key, fallback) {
  try {
    const v = localStorage.getItem(key);
    return v !== null ? v : fallback;
  } catch (_) { return fallback; }
}
function saveLocalPref(key, val) {
  try { localStorage.setItem(key, String(val)); } catch (_) {}
}

let userMovieVolPct = loadLocalNumber('closeby_vlc_vol', 100, 0, 125);
let userPartnerVolPct = loadLocalNumber('closeby_partner_vol', 80, 0, 100);
let partnerAudioMuted = loadLocalStr('closeby_partner_muted', '0') === '1';

let sidebarWidthPx = loadLocalNumber('closeby_sidebar_w', 360, 250, 760);
let tilesHeightPx = loadLocalNumber('closeby_tiles_h_v2', 260, 156, 560);
let tileCoverFit = loadLocalStr('closeby_fit_cover', '0') === '1';
let tileSpotlight = false;
let pipTucked = false;

// Local Hardware, Gate Threshold, Low-Light, Chimes & Theme Prefs
let selectedCamId = loadLocalStr('closeby_cam_id', '');
let selectedMicId = loadLocalStr('closeby_mic_id', '');
let selectedSpkId = loadLocalStr('closeby_spk_id', '');
let micGateThreshold = loadLocalNumber('closeby_gate_thresh', 17, 5, 60) / 1000.0;
let lowLightBoost = loadLocalStr('closeby_low_light', '0') === '1';
let chimesEnabled = loadLocalStr('closeby_chimes', '1') !== '0';
let roomTheme = loadLocalStr('closeby_theme', 'midnight');

// Independent Partner Cam / WebRTC + 4-Layer Anti-Echo State
let iceServersConfig = [{ urls: ['stun:stun.l.google.com:19302', 'stun:stun.cloudflare.com:3478'] }];
let pc = null;
let outboundStream = new MediaStream();
let rawCamTrack = null;
let activeCamQuality = '';
let activeCamDeviceUsed = '';
let rawMicTrack = null;
let processedMicTrack = null;
let activeMicAntiEcho = null;
let activeMicDeviceUsed = '';
let videoSender = null;
let audioSender = null;

let remoteVideoStream = null;
let remoteAudioStream = null;
let remotePeerCamOn = false;
let remotePeerMicOn = false;
let remoteHasVideo = false;
let remoteHasAudio = false;

let camWanted = false;
let micWanted = false;
let antiEchoEnabled = true;
let autoDuckEnabled = false;
let pttEnabled = false;
let pttPressed = false;
let mediaOpQueue = Promise.resolve();

// Web Audio Anti-Echo & Speech Detection Graph
let audioCtx = null;
let micSourceNode = null;
let micGateNode = null;
let micAnalyser = null;
let remoteAnalyser = null;
let remoteSourceStreamId = '';
let audioMeterTimer = null;
let localVoiceHoldUntil = 0;
let remoteVoiceHoldUntil = 0;
let duckReleaseUntil = 0;
let isCurrentlyDucked = false;
let gateCurrentlyOpen = false;

// Queued Perfect Negotiation State
let makingOffer = false;
let ignoreOffer = false;
let isSettingRemoteAnswerPending = false;
let negotiationQueued = false;
let pendingIceCandidates = [];
let p2pConnected = false;
let p2pFallbackTimer = null;
let liteTxTimer = null;
let liteRxTimeout = null;

// Emoji Picker & Reaction Sprite Cache
let emojiPickerOpen = false;
let emojiPickerMode = 'chat';
let activeEmojiCat = 'smiley';
const reactSpriteCache = new Map();

const QUALITY_PRESETS = {
  auto:    { width: 960,  height: 540,  fps: 24, maxBitrate: 1100000 },
  '144p':  { width: 256,  height: 144,  fps: 12, maxBitrate: 120000 },
  '240p':  { width: 426,  height: 240,  fps: 15, maxBitrate: 240000 },
  '360p':  { width: 640,  height: 360,  fps: 24, maxBitrate: 500000 },
  '480p':  { width: 854,  height: 480,  fps: 24, maxBitrate: 850000 },
  '540p':  { width: 960,  height: 540,  fps: 30, maxBitrate: 1200000 },
  '720p':  { width: 1280, height: 720,  fps: 30, maxBitrate: 2000000 },
  '1080p': { width: 1920, height: 1080, fps: 30, maxBitrate: 3200000 },
  lite:    { width: 160,  height: 120,  fps: 8,  maxBitrate: 0 }
};
const QUALITY_RANK = ['144p','240p','360p','480p','540p','720p','1080p'];
const ALLOWED_XFER_EXTS = new Set(['.mkv','.mp4','.mov','.m4v','.webm','.avi','.ts','.srt','.ass','.ssa','.vtt','.sub']);
const SUB_EXTS = new Set(['.srt','.ass','.ssa','.vtt','.sub']);
const BLOCK_SIZE = 1024 * 1024;
const DC_CHUNK_SIZE = 16384;
const WS_CHUNK_RAW = 10240;

let keyPeekVisible = false;
let handoffStandby = false;
let partnerRxCap = loadLocalStr('closeby_rx_cap', '');
let remoteRequestedTxCap = '';
let dataCh = null;
let shareTrack = null;
let shareMode = '';
let clipShareRaf = 0;
let clipShareObjUrl = '';
let remotePeerSharing = false;
let remoteOnStage = false;
let laserEnabled = false;
let laserPoints = [];
let laserAnimId = 0;
let callSafetyEmojis = '';
const wsRelayChunks = new Map();
let voiceRecorder = null;
let voiceChunks = [];
let voiceRecTimer = null;
let xferThrottleCallSafe = true;
let activeTxXfer = null;
let activeRxXfer = null;
let pendingRxOffer = null;
let lastSavedXferPath = '';
let localXferApiToken = '';

const QR_VER_L = {
  1:[26,7,1,[]], 2:[44,10,1,[6,18]], 3:[70,15,1,[6,22]], 4:[100,20,1,[6,26]],
  5:[134,26,1,[6,30]], 6:[172,18,2,[6,34]], 7:[196,20,2,[6,22,38]], 8:[242,24,2,[6,24,42]]
};
function buildQrMatrix(text) {
  const bytes = Array.from(new TextEncoder().encode(text));
  let ver = 0;
  for (let v = 1; v <= 8; v++) { const t = QR_VER_L[v]; if (bytes.length + 2 <= t[0] - t[1] * t[2]) { ver = v; break; } }
  if (!ver) return null;
  const [totCw, ecPb, numBlocks, aligns] = QR_VER_L[ver];
  const dataCwTotal = totCw - ecPb * numBlocks;
  const bits = [0, 1, 0, 0];
  for (let s = 7; s >= 0; s--) bits.push((bytes.length >> s) & 1);
  for (let i = 0; i < bytes.length; i++) for (let s = 7; s >= 0; s--) bits.push((bytes[i] >> s) & 1);
  const term = Math.min(4, dataCwTotal * 8 - bits.length);
  for (let i = 0; i < term; i++) bits.push(0);
  while (bits.length % 8 !== 0) bits.push(0);
  const cws = [];
  for (let i = 0; i < bits.length; i += 8) { let val = 0; for (let k = 0; k < 8; k++) val = (val << 1) | bits[i + k]; cws.push(val); }
  const pads = [0xEC, 0x11]; let pi = 0;
  while (cws.length < dataCwTotal) { cws.push(pads[pi % 2]); pi++; }
  const exp = new Array(512).fill(0), log = new Array(256).fill(0); let x = 1;
  for (let i = 0; i < 255; i++) { exp[i] = x; log[x] = i; x <<= 1; if (x & 0x100) x ^= 0x11D; }
  for (let i = 255; i < 512; i++) exp[i] = exp[i - 255];
  function gfMul(a, b) { return (a === 0 || b === 0) ? 0 : exp[log[a] + log[b]]; }
  let gen = [1];
  for (let i = 0; i < ecPb; i++) {
    const nxt = new Array(gen.length + 1).fill(0);
    for (let j = 0; j < gen.length; j++) { nxt[j] ^= gen[j]; nxt[j + 1] ^= gfMul(gen[j], exp[i]); }
    gen = nxt;
  }
  function rsRem(blk) {
    const rem = new Array(ecPb).fill(0);
    for (let i = 0; i < blk.length; i++) { const f = blk[i] ^ rem[0]; rem.shift(); rem.push(0); for (let j = 0; j < ecPb; j++) rem[j] ^= gfMul(gen[j + 1], f); }
    return rem;
  }
  const blkLen = Math.floor(dataCwTotal / numBlocks), dBlocks = [], eBlocks = [];
  for (let b = 0; b < numBlocks; b++) { const sl = cws.slice(b * blkLen, (b + 1) * blkLen); dBlocks.push(sl); eBlocks.push(rsRem(sl)); }
  const finalCws = [];
  for (let i = 0; i < blkLen; i++) for (let b = 0; b < numBlocks; b++) finalCws.push(dBlocks[b][i]);
  for (let i = 0; i < ecPb; i++) for (let b = 0; b < numBlocks; b++) finalCws.push(eBlocks[b][i]);
  const size = 17 + 4 * ver;
  const grid = Array.from({ length: size }, () => new Array(size).fill(0));
  const isFn = Array.from({ length: size }, () => new Array(size).fill(false));
  function setFn(r, c, dark) { if (r >= 0 && r < size && c >= 0 && c < size) { grid[r][c] = dark ? 1 : 0; isFn[r][c] = true; } }
  function placeFinder(tr, tc) {
    for (let dr = -1; dr <= 7; dr++) for (let dc = -1; dc <= 7; dc++) {
      const dark = (dr >= 0 && dr <= 6 && dc >= 0 && dc <= 6) && (dr === 0 || dr === 6 || dc === 0 || dc === 6 || (dr >= 2 && dr <= 4 && dc >= 2 && dc <= 4));
      setFn(tr + dr, tc + dc, dark);
    }
  }
  placeFinder(0, 0); placeFinder(0, size - 7); placeFinder(size - 7, 0);
  for (let i = 0; i < aligns.length; i++) for (let j = 0; j < aligns.length; j++) {
    const ar = aligns[i], ac = aligns[j];
    if ((ar === 6 && ac === 6) || (ar === 6 && ac === size - 7) || (ar === size - 7 && ac === 6)) continue;
    for (let dr = -2; dr <= 2; dr++) for (let dc = -2; dc <= 2; dc++) setFn(ar + dr, ac + dc, Math.max(Math.abs(dr), Math.abs(dc)) !== 1);
  }
  for (let i = 8; i < size - 8; i++) { if (!isFn[6][i]) setFn(6, i, i % 2 === 0); if (!isFn[i][6]) setFn(i, 6, i % 2 === 0); }
  setFn(size - 8, 8, true);
  for (let i = 0; i < 9; i++) { if (!isFn[8][i]) setFn(8, i, false); if (!isFn[i][8]) setFn(i, 8, false); }
  for (let i = 0; i < 8; i++) { setFn(8, size - 1 - i, false); setFn(size - 1 - i, 8, false); }
  if (ver >= 7) {
    let rem = ver; for (let i = 0; i < 12; i++) rem = (rem << 1) ^ ((rem >> 11) * 0x1F25);
    const vb = (ver << 12) | rem;
    for (let i = 0; i < 18; i++) { const bit = ((vb >> i) & 1) === 1; setFn(size - 11 + (i % 3), Math.floor(i / 3), bit); setFn(Math.floor(i / 3), size - 11 + (i % 3), bit); }
  }
  const allBits = [];
  for (let i = 0; i < finalCws.length; i++) for (let s = 7; s >= 0; s--) allBits.push((finalCws[i] >> s) & 1);
  let bi = 0, up = true;
  for (let col = size - 1; col >= 1; col -= 2) {
    if (col === 6) col--;
    for (let step = 0; step < size; step++) {
      const r = up ? (size - 1 - step) : step;
      for (let dc = 0; dc >= -1; dc--) {
        const c = col + dc;
        if (!isFn[r][c]) { let bit = bi < allBits.length ? allBits[bi] : 0; bi++; if ((r + c) % 2 === 0) bit ^= 1; grid[r][c] = bit; }
      }
    }
    up = !up;
  }
  const fmtBits = 0x77C4;
  for (let i = 0; i < 6; i++) setFn(8, i, ((fmtBits >> (14 - i)) & 1) === 1);
  setFn(8, 7, ((fmtBits >> 8) & 1) === 1); setFn(8, 8, ((fmtBits >> 7) & 1) === 1); setFn(7, 8, ((fmtBits >> 6) & 1) === 1);
  for (let i = 0; i < 6; i++) setFn(5 - i, 8, ((fmtBits >> (5 - i)) & 1) === 1);
  for (let i = 0; i < 8; i++) setFn(8, size - 8 + i, ((fmtBits >> (7 - i)) & 1) === 1);
  for (let i = 0; i < 7; i++) setFn(size - 1 - i, 8, ((fmtBits >> (14 - i)) & 1) === 1);
  return grid;
}
function renderQrSvgInto(container, text) {
  if (!container) return;
  container.textContent = '';
  const mat = buildQrMatrix(text);
  if (!mat) { container.textContent = 'URL too long for QR (copy link below)'; return; }
  const sz = mat.length, pad = 4, total = sz + pad * 2, ns = 'http://www.w3.org/2000/svg';
  const svg = document.createElementNS(ns, 'svg');
  svg.setAttribute('viewBox', '0 0 ' + total + ' ' + total);
  svg.setAttribute('width', '192'); svg.setAttribute('height', '192');
  svg.style.background = '#ffffff'; svg.style.borderRadius = '12px'; svg.style.display = 'block';
  const bg = document.createElementNS(ns, 'rect');
  bg.setAttribute('width', String(total)); bg.setAttribute('height', String(total)); bg.setAttribute('fill', '#ffffff');
  svg.appendChild(bg);
  let d = '';
  for (let r = 0; r < sz; r++) for (let c = 0; c < sz; c++) if (mat[r][c]) d += 'M' + (c + pad) + ',' + (r + pad) + 'h1v1h-1z';
  const path = document.createElementNS(ns, 'path');
  path.setAttribute('d', d); path.setAttribute('fill', '#0f1117');
  svg.appendChild(path); container.appendChild(svg);
}

function setIceConfig(jsonStr) {
  try {
    const parsed = JSON.parse(jsonStr);
    if (Array.isArray(parsed) && parsed.length > 0) iceServersConfig = parsed;
  } catch (_) {}
}

// ── Synthesized Soft Web Audio Chimes (Zero External Files) ──────────────────

function playSoftChime(kind) {
  if (!chimesEnabled) return;
  try {
    const ctx = ensureAudioContext();
    if (!ctx) return;
    const now = ctx.currentTime;
    const notes = kind === 'win' ? [523.25, 659.25, 783.99]
      : (kind === 'break' ? [659.25, 880.0, 659.25]
      : (kind === 'join' ? [440.0, 587.33]
      : (kind === 'turn' ? [587.33] : [493.88])));
    notes.forEach(function(freq, idx) {
      const osc = ctx.createOscillator();
      const gain = ctx.createGain();
      osc.type = 'sine';
      osc.frequency.value = freq;
      const t0 = now + idx * 0.085;
      gain.gain.setValueAtTime(0.0001, t0);
      gain.gain.exponentialRampToValueAtTime(0.045, t0 + 0.015);
      gain.gain.exponentialRampToValueAtTime(0.0001, t0 + 0.19);
      osc.connect(gain);
      gain.connect(ctx.destination);
      osc.start(t0);
      osc.stop(t0 + 0.21);
    });
  } catch (_) {}
}

// ── Dual-Mode Stage Switcher (Cinema <-> Full-Screen Game Arena) ─────────────

function switchStageMode(mode, silent) {
  const next = mode === 'arena' ? 'arena' : 'cinema';
  const changed = next !== activeStageMode;
  activeStageMode = next;
  document.body.classList.toggle('arena-mode', activeStageMode === 'arena');
  document.getElementById('modeCinemaBtn').classList.toggle('active', activeStageMode === 'cinema');
  document.getElementById('modeArenaBtn').classList.toggle('active', activeStageMode === 'arena');

  if (activeStageMode === 'arena') {
    toggleSyncPopover(false);
    document.getElementById('arenaInvitePill').classList.remove('show');
    if (changed && !silent && localInfo.ok && localInfo.state === 'playing') {
      if (window.go_pauseVLC) window.go_pauseVLC();
      setStatus('Movie paused for Game Arena', '', 'OK', false);
    }
    renderArenaView();
  }
  requestAnimationFrame(reportVlcViewport);
}

function sendArenaInvite() {
  if (!activeArenaGameId || !ARENA_GAMES[activeArenaGameId]) return;
  const g = ARENA_GAMES[activeArenaGameId];
  sendGamePacket('_invite', { gameId: g.id, title: g.icon + ' ' + g.title });
  chatNotice('Invited partner to play ' + g.icon + ' ' + g.title + ' in Game Arena!');
}

function acceptArenaInvite() {
  const inv = pendingArenaInvite;
  pendingArenaInvite = null;
  document.getElementById('arenaInvitePill').classList.remove('show');
  switchStageMode('arena', false);
  if (inv && inv.gameId && ARENA_GAMES[inv.gameId]) {
    openArenaGame(inv.gameId, false);
  }
}

// ── Cinema Tune Popover: Cut Sync Offset, Subtitle Delay & Synced Break ──────

function toggleSyncPopover(force) {
  const el = document.getElementById('syncPopover');
  const next = typeof force === 'boolean' ? force : !el.classList.contains('open');
  el.classList.toggle('open', next);
  requestAnimationFrame(reportVlcViewport);
}

function updateTuneButtonHighlight() {
  const btn = document.getElementById('syncToolsBtn');
  if (!btn) return;
  const active = Math.abs(syncOffsetSec) > 0.01 || Math.abs(subDelaySec) > 0.01 || breakEndEpoch > Date.now();
  btn.classList.toggle('accent', active);
}

function setSyncOffsetVal(sec) {
  syncOffsetSec = Math.max(-10, Math.min(10, Math.round(sec * 2) / 2));
  const txt = (syncOffsetSec > 0 ? '+' : '') + syncOffsetSec.toFixed(1) + 's';
  document.getElementById('syncOffsetLbl').textContent = txt;
  if (window.go_setSyncOffset) window.go_setSyncOffset(syncOffsetSec);
  updateTuneButtonHighlight();
}
function nudgeSyncOffset(delta) { setSyncOffsetVal(syncOffsetSec + delta); }

function setSubDelayVal(sec) {
  subDelaySec = Math.max(-15, Math.min(15, Math.round(sec * 4) / 4));
  const txt = (subDelaySec > 0 ? '+' : '') + subDelaySec.toFixed(2) + 's';
  document.getElementById('subDelayLbl').textContent = txt;
  if (window.go_setSubDelay) window.go_setSubDelay(subDelaySec);
  updateTuneButtonHighlight();
}
function nudgeSubDelay(delta) { setSubDelayVal(subDelaySec + delta); }

function startBreakTimer(mins) {
  const durMs = Math.max(1, Number(mins || 5)) * 60 * 1000;
  const endAt = Date.now() + durMs;
  if (localInfo.ok && localInfo.state === 'playing' && window.go_pauseVLC) {
    window.go_pauseVLC();
  }
  applyBreakTimer(endAt);
  sendGamePacket('_break', { action: 'start', secs: Math.round(durMs / 1000) });
  toggleSyncPopover(false);
  chatNotice('☕ Started a synced ' + mins + '-minute break (movie paused).');
}

function applyBreakTimer(endEpoch) {
  breakEndEpoch = endEpoch;
  const pill = document.getElementById('breakPill');
  if (breakTickTimer) {
    clearInterval(breakTickTimer);
    breakTickTimer = null;
  }
  if (!breakEndEpoch || breakEndEpoch <= Date.now()) {
    breakEndEpoch = 0;
    pill.classList.remove('show');
    updateTuneButtonHighlight();
    return;
  }
  pill.classList.add('show');
  updateTuneButtonHighlight();

  function tick() {
    const rem = Math.max(0, Math.ceil((breakEndEpoch - Date.now()) / 1000));
    if (rem <= 0) {
      clearInterval(breakTickTimer);
      breakTickTimer = null;
      breakEndEpoch = 0;
      pill.classList.remove('show');
      updateTuneButtonHighlight();
      playSoftChime('break');
      chatNotice('☕ Break timer finished — ready to press Play!');
      return;
    }
    const mm = Math.floor(rem / 60);
    const ss = rem % 60;
    pill.textContent = '☕ Break ' + (mm < 10 ? '0' + mm : mm) + ':' + (ss < 10 ? '0' + ss : ss);
  }
  tick();
  breakTickTimer = setInterval(tick, 500);
}

function stopBreakTimer(broadcast) {
  if (broadcast && breakEndEpoch > Date.now()) {
    sendGamePacket('_break', { action: 'stop' });
  }
  applyBreakTimer(0);
}

// ── Secret Simultaneous Movie Rating & Local Date-Night Journal ──────────────

let rateState = { roundId: 0, title: '', myScore: 0, myNote: '', peerLocked: false, peerScore: 0, peerNote: '', revealSent: false, savedId: 0 };

function loadDateJournal() {
  try {
    const raw = localStorage.getItem('closeby_movie_journal');
    if (raw) {
      const arr = JSON.parse(raw);
      if (Array.isArray(arr)) return arr.slice(0, 30);
    }
  } catch (_) {}
  return [];
}
function saveDateJournalEntry(entry) {
  const list = [entry].concat(loadDateJournal()).slice(0, 30);
  try { localStorage.setItem('closeby_movie_journal', JSON.stringify(list)); } catch (_) {}
}

function toggleRateModal(open) {
  const modal = document.getElementById('rateModal');
  if (open) {
    if (!rateState.roundId) {
      rateState.roundId = Date.now();
      rateState.title = localInfo.filename || partnerInfo.filename || 'Tonight\'s Movie';
    }
    modal.classList.add('open');
    renderRateModal();
  } else {
    modal.classList.remove('open');
  }
  requestAnimationFrame(reportVlcViewport);
}

function handleRatePacket(pkt) {
  if (pkt.action === 'new' && pkt.roundId) {
    rateState = {
      roundId: Number(pkt.roundId),
      title: String(pkt.title || 'Movie Night').slice(0, 80),
      myScore: 0, myNote: '', peerLocked: false, peerScore: 0, peerNote: '', revealSent: false, savedId: 0
    };
  } else if (pkt.action === 'locked' && pkt.roundId === rateState.roundId) {
    rateState.peerLocked = true;
    if (rateState.myScore > 0 && !rateState.revealSent) {
      rateState.revealSent = true;
      sendGamePacket('_rate', { action: 'reveal', roundId: rateState.roundId, score: rateState.myScore, note: rateState.myNote });
    }
  } else if (pkt.action === 'reveal' && pkt.roundId === rateState.roundId) {
    rateState.peerLocked = true;
    rateState.peerScore = Math.max(1, Math.min(10, Number(pkt.score || 0)));
    rateState.peerNote = String(pkt.note || '').slice(0, 120);
    if (rateState.myScore > 0 && !rateState.revealSent) {
      rateState.revealSent = true;
      sendGamePacket('_rate', { action: 'reveal', roundId: rateState.roundId, score: rateState.myScore, note: rateState.myNote });
    }
    if (rateState.myScore > 0 && rateState.peerScore > 0 && rateState.savedId !== rateState.roundId) {
      rateState.savedId = rateState.roundId;
      saveDateJournalEntry({
        title: rateState.title,
        you: rateState.myScore,
        partner: rateState.peerScore,
        date: new Date().toLocaleDateString()
      });
      playSoftChime('win');
    }
  }
  if (document.getElementById('rateModal').classList.contains('open')) {
    renderRateModal();
  }
}

function renderRateModal() {
  const root = document.getElementById('rateModalBody');
  if (!root) return;
  root.textContent = '';

  const titleIn = document.createElement('input');
  titleIn.className = 'g-input';
  titleIn.style.width = '100%';
  titleIn.style.marginBottom = '8px';
  titleIn.value = rateState.title;
  titleIn.placeholder = 'Movie / Episode title...';
  titleIn.oninput = function() { rateState.title = this.value; };
  root.appendChild(titleIn);

  const nums = document.createElement('div');
  nums.className = 'rate-nums';
  for (let n = 1; n <= 10; n++) {
    const b = document.createElement('button');
    b.type = 'button';
    b.className = 'rate-num-btn' + (rateState.myScore === n ? ' picked' : '');
    b.textContent = String(n);
    b.onclick = function() {
      if (rateState.myScore > 0 && rateState.peerScore > 0) return;
      rateState.myScore = n;
      renderRateModal();
    };
    nums.appendChild(b);
  }
  root.appendChild(nums);

  const noteIn = document.createElement('input');
  noteIn.className = 'g-input';
  noteIn.style.width = '100%';
  noteIn.style.marginBottom = '8px';
  noteIn.maxLength = 120;
  noteIn.value = rateState.myNote;
  noteIn.placeholder = 'Optional 1-line review (revealed together)...';
  noteIn.oninput = function() { rateState.myNote = this.value; };
  root.appendChild(noteIn);

  const status = document.createElement('div');
  status.className = 'g-status-banner';
  status.style.marginBottom = '8px';
  if (rateState.myScore > 0 && rateState.peerScore > 0) {
    const avg = ((rateState.myScore + rateState.peerScore) / 2).toFixed(1);
    status.textContent = 'You: ' + rateState.myScore + '/10 · Partner: ' + rateState.peerScore + '/10 · Couple Avg: ' + avg + '/10' + (rateState.peerNote ? (' ("' + rateState.peerNote + '")') : '');
  } else if (rateState.myScore > 0 && rateState.revealSent) {
    status.textContent = 'Locked ' + rateState.myScore + '/10 — waiting for partner to lock theirs...';
  } else if (rateState.peerLocked) {
    status.textContent = 'Partner locked their secret score! Pick 1–10 and click Lock Score.';
  } else {
    status.textContent = 'Pick a secret 1–10 score — both ratings reveal simultaneously!';
  }
  root.appendChild(status);

  const row = document.createElement('div');
  row.className = 'bet-options';
  const lockBtn = document.createElement('button');
  lockBtn.type = 'button';
  lockBtn.className = 'g-btn primary';
  lockBtn.textContent = '🔒 Lock Secret Score';
  lockBtn.onclick = function() {
    if (rateState.myScore <= 0) return;
    sendGamePacket('_rate', { action: 'new', roundId: rateState.roundId, title: rateState.title });
    sendGamePacket('_rate', { action: 'locked', roundId: rateState.roundId });
    if (rateState.peerLocked && !rateState.revealSent) {
      rateState.revealSent = true;
      sendGamePacket('_rate', { action: 'reveal', roundId: rateState.roundId, score: rateState.myScore, note: rateState.myNote });
    } else {
      rateState.revealSent = true;
    }
    renderRateModal();
  };
  const newBtn = document.createElement('button');
  newBtn.type = 'button';
  newBtn.className = 'g-btn';
  newBtn.textContent = 'New Rating';
  newBtn.onclick = function() {
    rateState = { roundId: Date.now(), title: localInfo.filename || 'Movie Night', myScore: 0, myNote: '', peerLocked: false, peerScore: 0, peerNote: '', revealSent: false, savedId: 0 };
    sendGamePacket('_rate', { action: 'new', roundId: rateState.roundId, title: rateState.title });
    renderRateModal();
  };
  row.appendChild(lockBtn);
  row.appendChild(newBtn);
  root.appendChild(row);

  const journal = loadDateJournal();
  if (journal.length > 0) {
    const jTitle = document.createElement('div');
    jTitle.style.fontSize = '10px';
    jTitle.style.fontWeight = '800';
    jTitle.style.color = 'var(--text-muted)';
    jTitle.style.marginTop = '12px';
    jTitle.style.textTransform = 'uppercase';
    jTitle.textContent = 'Local Date-Night Journal (' + journal.length + ')';
    root.appendChild(jTitle);

    const jList = document.createElement('div');
    jList.className = 'journal-list';
    journal.forEach(function(item) {
      const d = document.createElement('div');
      d.className = 'journal-item';
      d.textContent = '🎬 ' + item.title + ' — You ' + item.you + '/10 · Partner ' + item.partner + '/10 (' + item.date + ')';
      jList.appendChild(d);
    });
    root.appendChild(jList);
  }
}

// ── ⚙️ Settings Popover: Devices, Gate Slider, Low-Light, Chimes & Themes ───

function toggleSettingsPopover(force) {
  const el = document.getElementById('settingsPopover');
  const next = typeof force === 'boolean' ? force : !el.classList.contains('open');
  el.classList.toggle('open', next);
  document.getElementById('settingsGearBtn').classList.toggle('on', next);
  if (next) refreshMediaDeviceLists();
}

async function refreshMediaDeviceLists() {
  if (!navigator.mediaDevices || !navigator.mediaDevices.enumerateDevices) return;
  try {
    const devs = await navigator.mediaDevices.enumerateDevices();
    const cams = devs.filter(d => d.kind === 'videoinput');
    const mics = devs.filter(d => d.kind === 'audioinput');
    const spks = devs.filter(d => d.kind === 'audiooutput');

    function populate(selId, items, saved, defaultLabel) {
      const sel = document.getElementById(selId);
      if (!sel) return;
      sel.textContent = '';
      const def = document.createElement('option');
      def.value = '';
      def.textContent = defaultLabel;
      sel.appendChild(def);
      items.forEach(function(d, idx) {
        const opt = document.createElement('option');
        opt.value = d.deviceId;
        opt.textContent = d.label || (defaultLabel + ' #' + (idx + 1));
        sel.appendChild(opt);
      });
      sel.value = saved || '';
    }
    populate('camDeviceSel', cams, selectedCamId, 'System Default Camera');
    populate('micDeviceSel', mics, selectedMicId, 'System Default Mic');
    populate('spkDeviceSel', spks, selectedSpkId, 'System Default Speaker');
  } catch (_) {}
}

function onDeviceSelectionChange() {
  selectedCamId = document.getElementById('camDeviceSel').value || '';
  selectedMicId = document.getElementById('micDeviceSel').value || '';
  saveLocalPref('closeby_cam_id', selectedCamId);
  saveLocalPref('closeby_mic_id', selectedMicId);
  if (camWanted || micWanted) queueMediaUpdate();
}

function onSpeakerDeviceChange(devId) {
  selectedSpkId = devId || '';
  saveLocalPref('closeby_spk_id', selectedSpkId);
  applySpeakerOutputDevice();
}

function applySpeakerOutputDevice() {
  const ra = document.getElementById('remoteAudio');
  if (ra && typeof ra.setSinkId === 'function' && selectedSpkId) {
    ra.setSinkId(selectedSpkId).catch(function() {});
  }
}

function onGateThreshInput(val) {
  const n = Math.max(5, Math.min(60, Math.round(Number(val || 17))));
  micGateThreshold = n / 1000.0;
  saveLocalPref('closeby_gate_thresh', n);
  document.getElementById('gateThreshLbl').textContent = String(n);
  document.getElementById('micGateMarker').style.left = Math.min(96, Math.round((n / 60) * 100)) + '%';
}

function toggleLowLightBoost() {
  lowLightBoost = !lowLightBoost;
  saveLocalPref('closeby_low_light', lowLightBoost ? '1' : '0');
  applyLowLightUI();
}
function applyLowLightUI() {
  document.getElementById('tilesArea').classList.toggle('low-light-boost', lowLightBoost);
  const btn = document.getElementById('lowLightBtn');
  btn.textContent = '🌙 Low-Light: ' + (lowLightBoost ? 'ON' : 'OFF');
  btn.classList.toggle('on', lowLightBoost);
}

function toggleChimes() {
  chimesEnabled = !chimesEnabled;
  saveLocalPref('closeby_chimes', chimesEnabled ? '1' : '0');
  applyChimesUI();
  if (chimesEnabled) playSoftChime('turn');
}
function applyChimesUI() {
  const btn = document.getElementById('chimesBtn');
  btn.textContent = (chimesEnabled ? '🔔 Chimes: ON' : '🔕 Chimes: OFF');
  btn.classList.toggle('on', chimesEnabled);
}

function setRoomTheme(theme) {
  roomTheme = (theme === 'amber' || theme === 'oled') ? theme : 'midnight';
  saveLocalPref('closeby_theme', roomTheme);
  document.body.classList.toggle('theme-amber', roomTheme === 'amber');
  document.body.classList.toggle('theme-oled', roomTheme === 'oled');
  document.getElementById('themeBtnMidnight').classList.toggle('on', roomTheme === 'midnight');
  document.getElementById('themeBtnAmber').classList.toggle('on', roomTheme === 'amber');
  document.getElementById('themeBtnOled').classList.toggle('on', roomTheme === 'oled');
}

// ── Initialize Saved Local Preferences & Resizable Split Dimensions ──────────

function applySavedLayoutAndVolumes() {
  document.documentElement.style.setProperty('--sidebar-w', sidebarWidthPx + 'px');
  document.documentElement.style.setProperty('--tiles-h', tilesHeightPx + 'px');
  updatePresetButtonsUI();
  setRoomTheme(roomTheme);
  applyLowLightUI();
  applyChimesUI();

  const gSlider = document.getElementById('gateThreshSlider');
  const gVal = Math.round(micGateThreshold * 1000);
  gSlider.value = String(gVal);
  document.getElementById('gateThreshLbl').textContent = String(gVal);
  document.getElementById('micGateMarker').style.left = Math.min(96, Math.round((gVal / 60) * 100)) + '%';

  const ta = document.getElementById('tilesArea');
  ta.classList.toggle('cover-fit', tileCoverFit);
  document.getElementById('fitModeBtn').textContent = tileCoverFit ? 'Fill' : 'Fit';
  document.getElementById('fitModeBtn').classList.toggle('on', tileCoverFit);

  const vSlider = document.getElementById('vlcVolSlider');
  vSlider.value = String(userMovieVolPct);
  document.getElementById('vlcVolLbl').textContent = userMovieVolPct + '%';
  if (window.go_setVlcVolume) window.go_setVlcVolume(userMovieVolPct);

  const pSlider = document.getElementById('partnerVolSlider');
  pSlider.value = String(userPartnerVolPct);
  applyPartnerAudioVolume();
  applySpeakerOutputDevice();
}

function updatePresetButtonsUI() {
  const winW = window.innerWidth || 1140;
  const callW = Math.max(440, Math.min(720, Math.round(winW * 0.50)));
  document.getElementById('presetCinema').classList.toggle('active', sidebarWidthPx <= 290);
  document.getElementById('presetBalanced').classList.toggle('active', sidebarWidthPx > 290 && sidebarWidthPx < 420);
  document.getElementById('presetCall').classList.toggle('active', sidebarWidthPx >= 420 || Math.abs(sidebarWidthPx - callW) < 25);
}

function setLayoutPreset(mode) {
  if (sidebarCollapsed) {
    sidebarCollapsed = false;
    document.body.classList.remove('sidebar-collapsed');
    document.getElementById('sidebarBtn').textContent = 'Hide Sidebar';
  }
  const winW = window.innerWidth || 1140;
	const winH = window.innerHeight || 680;
  if (mode === 'cinema') {
    sidebarWidthPx = 272;
		tilesHeightPx = 210;
  } else if (mode === 'call') {
    sidebarWidthPx = Math.max(460, Math.min(720, Math.round(winW * 0.50)));
		tilesHeightPx = Math.max(300, Math.min(480, Math.round(winH - 230)));
  } else {
    sidebarWidthPx = 360;
		tilesHeightPx = 260;
  }
	saveLocalPref('closeby_sidebar_w', sidebarWidthPx);
	saveLocalPref('closeby_tiles_h_v2', tilesHeightPx);
  document.documentElement.style.setProperty('--sidebar-w', sidebarWidthPx + 'px');
  document.documentElement.style.setProperty('--tiles-h', tilesHeightPx + 'px');
  updatePresetButtonsUI();
  requestAnimationFrame(reportVlcViewport);
}

(function initSplitResizers() {
  const vResizer = document.getElementById('sidebarResizer');
  let draggingV = false;
  vResizer.addEventListener('pointerdown', function(e) {
    e.preventDefault();
    draggingV = true;
    vResizer.classList.add('dragging');
    try { vResizer.setPointerCapture(e.pointerId); } catch (_) {}
  });
  vResizer.addEventListener('pointermove', function(e) {
    if (!draggingV) return;
    const winW = window.innerWidth || 1140;
    const maxW = Math.min(760, Math.floor(winW * 0.62));
    sidebarWidthPx = Math.max(250, Math.min(maxW, Math.round(winW - e.clientX)));
    document.documentElement.style.setProperty('--sidebar-w', sidebarWidthPx + 'px');
    updatePresetButtonsUI();
    requestAnimationFrame(reportVlcViewport);
  });
  function stopV(e) {
    if (!draggingV) return;
    draggingV = false;
    vResizer.classList.remove('dragging');
    try { vResizer.releasePointerCapture(e.pointerId); } catch (_) {}
    saveLocalPref('closeby_sidebar_w', sidebarWidthPx);
    requestAnimationFrame(reportVlcViewport);
  }
  vResizer.addEventListener('pointerup', stopV);
  vResizer.addEventListener('pointercancel', stopV);
  vResizer.addEventListener('dblclick', function() { setLayoutPreset('balanced'); });

  const hResizer = document.getElementById('tilesResizer');
  let draggingH = false;
  hResizer.addEventListener('pointerdown', function(e) {
    e.preventDefault();
    draggingH = true;
    hResizer.classList.add('dragging');
    try { hResizer.setPointerCapture(e.pointerId); } catch (_) {}
  });
  hResizer.addEventListener('pointermove', function(e) {
    if (!draggingH) return;
    const rect = document.getElementById('tilesArea').getBoundingClientRect();
		const minH = tileSpotlight ? 110 : 156;
		const maxH = Math.max(220, Math.min(560, (window.innerHeight || 680) - 220));
		tilesHeightPx = Math.max(minH, Math.min(maxH, Math.round(e.clientY - rect.top)));
    document.documentElement.style.setProperty('--tiles-h', tilesHeightPx + 'px');
  });
  function stopH(e) {
    if (!draggingH) return;
    draggingH = false;
    hResizer.classList.remove('dragging');
    try { hResizer.releasePointerCapture(e.pointerId); } catch (_) {}
		saveLocalPref('closeby_tiles_h_v2', tilesHeightPx);
  }
  hResizer.addEventListener('pointerup', stopH);
  hResizer.addEventListener('pointercancel', stopH);
  hResizer.addEventListener('dblclick', function() {
		tilesHeightPx = 260;
    document.documentElement.style.setProperty('--tiles-h', tilesHeightPx + 'px');
		saveLocalPref('closeby_tiles_h_v2', tilesHeightPx);
  });
})();

function toggleTileFit() {
  tileCoverFit = !tileCoverFit;
	saveLocalPref('closeby_fit_cover', tileCoverFit ? '1' : '0');
  document.getElementById('tilesArea').classList.toggle('cover-fit', tileCoverFit);
  const btn = document.getElementById('fitModeBtn');
  btn.textContent = tileCoverFit ? 'Fill' : 'Fit';
  btn.classList.toggle('on', tileCoverFit);
}

function toggleSpotlight() {
  tileSpotlight = !tileSpotlight;
  const ta = document.getElementById('tilesArea');
  ta.classList.toggle('spotlight', tileSpotlight);
  document.getElementById('spotlightBtn').classList.toggle('on', tileSpotlight);
  if (tileSpotlight && tilesHeightPx < 185) {
    tilesHeightPx = 205;
    document.documentElement.style.setProperty('--tiles-h', tilesHeightPx + 'px');
  }
}

function togglePipTuck() {
  pipTucked = !pipTucked;
  document.getElementById('selfTile').classList.toggle('pip-tucked', pipTucked);
  document.getElementById('pipHideBtn').textContent = pipTucked ? '+' : '–';
}

// ── Embedded VLC Win32 Viewport Reporter ──────────────────────────────────────

function hasLoadedLocalMedia() {
  return localInfo.ok && (localInfo.duration > 0 || localInfo.filename !== '' || localInfo.state === 'playing' || localInfo.state === 'paused');
}

function isAnyModalOrPopoverBlockingVlc() {
  return remoteOnStage
    || document.getElementById('helpModal').classList.contains('open')
    || document.getElementById('rateModal').classList.contains('open')
    || document.getElementById('qrModal').classList.contains('open')
    || document.getElementById('shareModal').classList.contains('open')
    || document.getElementById('xferConsentModal').classList.contains('open')
    || document.getElementById('admitModal').classList.contains('open')
    || document.getElementById('syncPopover').classList.contains('open');
}

function isNativeVlcCoveringStage() {
  const roomOn = document.getElementById('sRoom').classList.contains('on');
  return roomOn && activeStageMode === 'cinema' && !isMiniMode && !isAnyModalOrPopoverBlockingVlc() && isEmbeddedVlc && hasLoadedLocalMedia();
}

function reportVlcViewport() {
  if (!window.go_syncViewport) return;
  const vp = document.getElementById('vlcViewport');
  const roomOn = document.getElementById('sRoom').classList.contains('on');
  if (!vp || !roomOn || activeStageMode !== 'cinema' || isMiniMode || isAnyModalOrPopoverBlockingVlc() || !isEmbeddedVlc) {
    window.go_syncViewport(0, 0, 0, 0, window.innerWidth || 1, window.innerHeight || 1, false);
    return;
  }
  const r = vp.getBoundingClientRect();
  const vis = r.width >= 32 && r.height >= 32;
  window.go_syncViewport(r.left, r.top, r.width, r.height, window.innerWidth || 1, window.innerHeight || 1, vis);
}
window.reportVlcViewport = reportVlcViewport;

window.addEventListener('resize', function() {
  const winW = window.innerWidth || 1140;
	const winH = window.innerHeight || 680;
  const maxAllowed = Math.max(250, Math.min(760, Math.floor(winW * 0.62)));
  if (!isMiniMode && sidebarWidthPx > maxAllowed) {
    sidebarWidthPx = maxAllowed;
    document.documentElement.style.setProperty('--sidebar-w', sidebarWidthPx + 'px');
	}
	const maxTilesH = Math.max(180, Math.min(560, winH - 220));
	if (!isMiniMode && tilesHeightPx > maxTilesH) {
		tilesHeightPx = maxTilesH;
		document.documentElement.style.setProperty('--tiles-h', tilesHeightPx + 'px');
  }
  updatePresetButtonsUI();
  requestAnimationFrame(reportVlcViewport);
});

if (typeof ResizeObserver !== 'undefined') {
  const ro = new ResizeObserver(function() {
    requestAnimationFrame(reportVlcViewport);
  });
  ro.observe(document.getElementById('vlcViewport'));
}

document.addEventListener('pointerdown', function() {
  const ra = document.getElementById('remoteAudio');
  if (ra && ra.srcObject && ra.paused) ra.play().catch(function() {});
}, { passive: true });

// ── Navigation & Core Actions ─────────────────────────────────────────────────

function show(id) {
  document.querySelectorAll('.screen').forEach(s => s.classList.remove('on'));
  document.getElementById(id).classList.add('on');
  document.getElementById('joinError').textContent = '';
  requestAnimationFrame(reportVlcViewport);
}
function showJoin() {
  joinWaitingState(false, '', '');
  const nickEl = document.getElementById('nickIn');
  if (nickEl && !nickEl.value) nickEl.value = loadLocalStr('closeby_nickname', '');
  show('sJoin');
  document.getElementById('codeIn').focus();
}
function backFromJoin() {
  cancelJoinRequest();
  show('sHome');
}
function cancelJoinRequest() {
  joinWaitingState(false, '', '');
  if (window.go_cancelJoin) window.go_cancelJoin();
}
function joinWaitingState(waiting, msg, emojis) {
  const box = document.getElementById('joinWaitBox');
  const submitBtn = document.getElementById('joinSubmitBtn');
  const cancelBtn = document.getElementById('joinCancelBtn');
  const codeIn = document.getElementById('codeIn');
  const nickIn = document.getElementById('nickIn');
  if (box) box.style.display = waiting ? 'block' : 'none';
  if (waiting && msg) document.getElementById('joinWaitMsg').textContent = msg;
  if (document.getElementById('joinWaitCode')) {
    document.getElementById('joinWaitCode').textContent = (waiting && emojis) ? ('Verify: ' + emojis) : '';
  }
  if (submitBtn) submitBtn.disabled = !!waiting;
  if (codeIn) codeIn.disabled = !!waiting;
  if (nickIn) nickIn.disabled = !!waiting;
  if (cancelBtn) cancelBtn.style.display = waiting ? 'block' : 'none';
}
function showAdmitPrompt(seat, name, emojis) {
  pendingAdmitSeat = seat || '';
  document.getElementById('admitGuestInfo').textContent = (name || 'Partner') + ' wants to join your encrypted room';
  document.getElementById('admitVerifyEmojis').textContent = emojis || '';
  document.getElementById('admitModal').classList.add('open');
  playSoftChime('turn');
  requestAnimationFrame(reportVlcViewport);
}
function cancelAdmitPrompt(seat) {
  if (!seat || seat === pendingAdmitSeat) {
    pendingAdmitSeat = '';
    document.getElementById('admitModal').classList.remove('open');
    requestAnimationFrame(reportVlcViewport);
  }
}
function admitPendingGuest() {
  const seat = pendingAdmitSeat;
  pendingAdmitSeat = '';
  document.getElementById('admitModal').classList.remove('open');
  requestAnimationFrame(reportVlcViewport);
  if (seat && window.go_admitGuest) window.go_admitGuest(seat);
}
function declinePendingGuest() {
  const seat = pendingAdmitSeat;
  pendingAdmitSeat = '';
  document.getElementById('admitModal').classList.remove('open');
  requestAnimationFrame(reportVlcViewport);
  if (seat && window.go_declineGuest) window.go_declineGuest(seat);
}
function launchVLC() { if (window.go_launchVLC) window.go_launchVLC(); }
function pickMovie() { if (window.go_pickMovieFile) window.go_pickMovieFile(); }
function pickSubtitle() { if (window.go_pickSubtitleFile) window.go_pickSubtitleFile(); }
function toggleVlcMode() { setVlcModeExplicit(!isEmbeddedVlc); }
function setVlcModeExplicit(emb) { if (window.go_setVlcMode) window.go_setVlcMode(!!emb); }

function applyVlcModeUI(embedded) {
  isEmbeddedVlc = !!embedded;
  const btn = document.getElementById('vlcModeBtn');
  if (btn) btn.textContent = isEmbeddedVlc ? 'Pop Out VLC' : 'Embed in App';
  updateStageOverlay();
  requestAnimationFrame(reportVlcViewport);
}

function updateStageOverlay() {
  const card = document.getElementById('stageCard');
  const title = document.getElementById('stageTitle');
  const desc = document.getElementById('stageDesc');
  const embedBtn = document.getElementById('stageEmbedBtn');
  const launchBtn = document.getElementById('stageLaunchBtn');
  if (!card) return;
  const hasLoadedMedia = hasLoadedLocalMedia();

  if (!isEmbeddedVlc) {
    card.classList.remove('hidden');
    title.textContent = hasLoadedMedia ? ('Playing in Pop-Out VLC: ' + (localInfo.filename || 'Video')) : 'Pop-Out Safe VLC Mode Active';
    desc.textContent = localInfo.ok
      ? 'VLC is running in its own desktop window with full native menus. Sync remains active.'
      : 'Pop-Out mode selected. Click Open Movie File or Launch Pop-Out VLC to open desktop VLC.';
    embedBtn.style.display = 'inline-block';
    launchBtn.style.display = localInfo.ok ? 'none' : 'inline-block';
  } else if (hasLoadedMedia) {
    card.classList.add('hidden');
    embedBtn.style.display = 'none';
    launchBtn.style.display = 'none';
  } else {
    card.classList.remove('hidden');
    title.textContent = 'Open Your Local Movie';
    desc.textContent = 'Click Open Movie File or drag & drop a video / .srt onto the window. Or switch to Games above anytime!';
    embedBtn.style.display = 'none';
    launchBtn.style.display = 'none';
  }
}

function toggleSidebar() {
  sidebarCollapsed = !sidebarCollapsed;
  document.body.classList.toggle('sidebar-collapsed', sidebarCollapsed);
  const btn = document.getElementById('sidebarBtn');
  if (btn) btn.textContent = sidebarCollapsed ? 'Show Sidebar' : 'Hide Sidebar';
  requestAnimationFrame(reportVlcViewport);
}

function toggleFullscreen() { if (window.go_setFullscreen) window.go_setFullscreen(!isFullscreenMode); }
function applyFullscreenUI(fs) {
  isFullscreenMode = !!fs;
  const btn = document.getElementById('fsBtn');
  if (btn) btn.textContent = isFullscreenMode ? 'Exit' : 'Full';
  requestAnimationFrame(reportVlcViewport);
}

function quitApp() { teardownMedia(false); if (window.go_quit) window.go_quit(); }
function cleanLegacyVlc() { if (window.go_cleanLegacyVLCRC) window.go_cleanLegacyVLCRC(); }
function toggleShareTitle(checked) { if (window.go_setShareFilename) window.go_setShareFilename(!!checked); }
function toggleCacheRoom(checked) { if (window.go_setCacheRoom) window.go_setCacheRoom(!!checked); }
function createRoom() { if (window.go_createRoom) window.go_createRoom(); }

function joinRoom() {
  const c = document.getElementById('codeIn').value.trim();
  const nick = (document.getElementById('nickIn') ? document.getElementById('nickIn').value.trim() : '').slice(0, 32);
  if (!c) {
    document.getElementById('joinError').textContent = 'Paste the room key from your friend.';
    return;
  }
  saveLocalPref('closeby_nickname', nick);
  document.getElementById('joinError').textContent = '';
  if (window.go_joinRoom) window.go_joinRoom(c, nick);
}

function leaveRoom() {
  clearSyncTimeout();
  stopBreakTimer(false);
  cancelActiveTransfer();
  teardownMedia(true);
  pendingAdmitSeat = '';
  document.getElementById('admitModal').classList.remove('open');
  handoffStandby = false;
  keyPeekVisible = false;
  roomCode = '';
  mySid = '';
  mySeatId = '';
  peerSid = '';
  setSyncOffsetVal(0);
  setSubDelayVal(0);
  resetChat();
  resetAllArenaGames();
  switchStageMode('cinema', true);
  if (window.go_leaveRoom) window.go_leaveRoom();
}

function updateKeyBadgeUI() {
  const el = document.getElementById('codeDigits');
  if (el) el.textContent = keyPeekVisible ? (roomCode || '----') : '••••-••••';
  const pb = document.getElementById('keyPeekBtn');
  if (pb) pb.textContent = keyPeekVisible ? '🙈' : '👁';
}
function toggleKeyPeek() { keyPeekVisible = !keyPeekVisible; updateKeyBadgeUI(); }
function manualReconnectRelay() {
  handoffStandby = false;
  setStatus('🔄 Reconnecting sync...', '', '...', true);
  if (window.go_reconnectRelay) window.go_reconnectRelay();
}
function getMobilePwaBaseUrl() {
  const inp = document.getElementById('qrBaseUrlIn');
  const saved = loadLocalStr('closeby_pwa_base', '');
  const chosen = (inp && inp.value.trim()) || saved || 'https://closeby-b509.onrender.com/app/';
  return chosen.replace(/#.*$/, '');
}
function buildMobileHashLink(isHandoff) {
  return getMobilePwaBaseUrl() + '#room=' + encodeURIComponent(roomCode) + (isHandoff && mySeatId ? ('&handoff=1&seat=' + encodeURIComponent(mySeatId)) : '');
}
function openQrModal() {
  const inp = document.getElementById('qrBaseUrlIn');
  if (!inp.value) inp.value = getMobilePwaBaseUrl();
  updateQrPreview();
  document.getElementById('qrModal').classList.add('open');
  requestAnimationFrame(reportVlcViewport);
}
function toggleQrModal(open) {
  document.getElementById('qrModal').classList.toggle('open', !!open);
  requestAnimationFrame(reportVlcViewport);
}
function updateQrPreview() {
  const inp = document.getElementById('qrBaseUrlIn');
  if (inp && inp.value.trim()) saveLocalPref('closeby_pwa_base', inp.value.trim());
  renderQrSvgInto(document.getElementById('qrSvgBox'), buildMobileHashLink(handoffStandby));
}
function copyMobileHashLink() {
  const link = buildMobileHashLink(handoffStandby);
  if (navigator.clipboard && navigator.clipboard.writeText) {
    navigator.clipboard.writeText(link).then(function() { chatNotice('Copied private #room mobile/iPad link!'); }).catch(function() {});
  }
}
function toggleDeviceHandoff() {
  const btn = document.getElementById('handoffBtn');
  const note = document.getElementById('handoffNote');
  if (!handoffStandby) {
    handoffStandby = true;
    teardownMedia(false);
    if (window.go_setHandoffStandby) window.go_setHandoffStandby(true);
    btn.textContent = '↩️ Cancel & Reclaim Seat';
    note.style.display = 'block';
    note.textContent = 'Desktop seat paused! Scan the QR code above on your iPhone or iPad to take over your seat immediately without room_full.';
    setStatus('Handoff Standby (seat free)', '', '!', false);
    updateQrPreview();
  } else {
    handoffStandby = false;
    if (window.go_setHandoffStandby) window.go_setHandoffStandby(false);
    btn.textContent = '📱 Switch My Device';
    note.style.display = 'none';
    setStatus('Reclaiming seat...', '', '...', true);
    updateQrPreview();
  }
}

function copyInvite() {
  const text = 'Join my encrypted CloseBy room (Desktop + iPhone/iPad/Android):\n' + buildMobileHashLink(false) + '\nRoom key: ' + roomCode;
  if (navigator.clipboard && navigator.clipboard.writeText) {
    navigator.clipboard.writeText(text).then(function() {
      setStatus('Invite copied (' + roomCode + ')', '', 'OK', false);
    }).catch(function() {
      setStatus('Room key: ' + roomCode, '', 'OK', false);
    });
  } else {
    setStatus('Room key: ' + roomCode, '', 'OK', false);
  }
}

function markReady() {
  localReady = true;
  const btn = document.getElementById('readyBtn');
  if (btn) btn.classList.add('active');
  if (window.go_ready) window.go_ready();
}

function togglePlayPause() { if (window.go_togglePlayPause) window.go_togglePlayPause(); }
function seekRelative(deltaSec) {
  if (!localInfo.ok) return;
  const next = Math.max(0, Math.min(localInfo.duration || 86400, (localInfo.curSec || 0) + deltaSec));
  if (window.go_seekLocal) window.go_seekLocal(next);
}

const scrubEl = document.getElementById('scrubSlider');
scrubEl.addEventListener('pointerdown', function() { isScrubbing = true; });
scrubEl.addEventListener('input', function() {
  isScrubbing = true;
  document.getElementById('curTimeLbl').textContent = fmtSecJS(Number(this.value || 0));
});
scrubEl.addEventListener('change', function() {
  const target = Number(this.value || 0);
  isScrubbing = false;
  if (window.go_seekLocal) window.go_seekLocal(target);
});

function onVlcVolumeInput(val) {
  userMovieVolPct = Math.max(0, Math.min(125, Math.round(Number(val || 0))));
  saveLocalPref('closeby_vlc_vol', userMovieVolPct);
  document.getElementById('vlcVolLbl').textContent = userMovieVolPct + '%';
  if (window.go_setVlcVolume) window.go_setVlcVolume(userMovieVolPct);
}

function applyDuckUI(ducked) {
  const pill = document.getElementById('duckPill');
  if (pill) pill.classList.toggle('on', !!ducked);
}

function applyPartnerAudioVolume() {
  const ra = document.getElementById('remoteAudio');
  const muteBtn = document.getElementById('partnerMuteBtn');
  if (muteBtn) {
    muteBtn.classList.toggle('muted', partnerAudioMuted || userPartnerVolPct === 0);
    muteBtn.textContent = (partnerAudioMuted || userPartnerVolPct === 0) ? 'Mute' : 'Spk';
  }
  if (ra) {
    ra.muted = !!partnerAudioMuted;
    ra.volume = partnerAudioMuted ? 0 : Math.max(0, Math.min(1, userPartnerVolPct / 100));
  }
}

function onPartnerVolumeInput(val) {
  userPartnerVolPct = Math.max(0, Math.min(100, Math.round(Number(val || 0))));
  if (userPartnerVolPct > 0 && partnerAudioMuted) {
    partnerAudioMuted = false;
    saveLocalPref('closeby_partner_muted', '0');
  }
  saveLocalPref('closeby_partner_vol', userPartnerVolPct);
  applyPartnerAudioVolume();
}

function togglePartnerMute() {
  partnerAudioMuted = !partnerAudioMuted;
  saveLocalPref('closeby_partner_muted', partnerAudioMuted ? '1' : '0');
  applyPartnerAudioVolume();
}

function updateMediaTracks(audioArr, subArr) {
  const aSel = document.getElementById('audioTrackSel');
  const prevA = aSel.value;
  aSel.textContent = '';
  const aDef = document.createElement('option');
  aDef.value = '';
  aDef.textContent = audioArr && audioArr.length ? ('Audio (' + audioArr.length + ')') : 'Audio';
  aSel.appendChild(aDef);
  (audioArr || []).forEach(function(item) {
    const opt = document.createElement('option');
    opt.value = String(item.id);
    opt.textContent = item.label;
    aSel.appendChild(opt);
  });
  if (prevA) aSel.value = prevA;

  const sSel = document.getElementById('subTrackSel');
  const prevS = sSel.value;
  sSel.textContent = '';
  const sDef = document.createElement('option');
  sDef.value = '';
  sDef.textContent = subArr && subArr.length ? ('Subs (' + subArr.length + ')') : 'Subs';
  sSel.appendChild(sDef);
  const sOff = document.createElement('option');
  sOff.value = '-1';
  sOff.textContent = 'Subs: Off';
  sSel.appendChild(sOff);
  (subArr || []).forEach(function(item) {
    const opt = document.createElement('option');
    opt.value = String(item.id);
    opt.textContent = item.label;
    sSel.appendChild(opt);
  });
  if (prevS) sSel.value = prevS;
}

function onAudioTrackChange(val) { if (val !== '' && window.go_setAudioTrack) window.go_setAudioTrack(Number(val)); }
function onSubTrackChange(val) { if (val !== '' && window.go_setSubtitleTrack) window.go_setSubtitleTrack(Number(val)); }
function syncNow() { if (window.go_syncNow) window.go_syncNow(); }

function clearSyncTimeout() {
  if (syncTimeoutTimer) { clearTimeout(syncTimeoutTimer); syncTimeoutTimer = null; }
}

function syncPending() {
  clearSyncTimeout();
  setStatus('Syncing with partner...', '', '>>', true);
  updateMiniStatus('Syncing with partner...', false);
  syncTimeoutTimer = setTimeout(function() {
    syncTimeoutTimer = null;
    const msg = 'No sync reply (6s). Check that partner opened a movie, or both Leave & rejoin.';
    setStatus('Sync timed out', msg, '!', false);
    chatNotice(msg);
    updateMiniStatus('Sync timed out', false);
  }, 6000);
}

function syncNotice(ok, msg) {
  clearSyncTimeout();
  setStatus(msg, '', ok ? 'OK' : '!', false);
  if (!ok) {
    chatNotice(msg);
    updateMiniStatus(msg, false);
  }
}

function sendChat() {
  const input = document.getElementById('chatIn');
  const text = input.value.trim();
  if (!text) return;
  input.value = '';
  closeEmojiPicker();
  if (window.go_sendChat) window.go_sendChat(text);
  checkDrawGuessFromChat('sent', text);
}

function sendReaction(emoji) {
  rememberRecentEmoji(emoji);
  if (window.go_sendReaction) window.go_sendReaction(emoji);
}

function setMiniMode(mini) { if (window.go_updateWindowLayout) window.go_updateWindowLayout(!!mini); }
function applyMiniMode(mini) {
  isMiniMode = !!mini;
  isPinned = isMiniMode;
  document.body.classList.toggle('mini-mode', isMiniMode);
  applyPinState(isPinned);
  requestAnimationFrame(reportVlcViewport);
}

function togglePin() { if (window.go_setAlwaysOnTop) window.go_setAlwaysOnTop(!isPinned); }
function applyPinState(pinned) {
  isPinned = !!pinned;
  const pinBtn = document.getElementById('pinBtn');
  if (pinBtn) {
    pinBtn.textContent = isPinned ? 'Pinned' : 'Pin';
    pinBtn.classList.toggle('active', isPinned);
  }
  const miniPinBtn = document.getElementById('miniPinBtn');
  if (miniPinBtn) {
    miniPinBtn.textContent = isPinned ? 'Pinned' : 'Unpinned';
    miniPinBtn.classList.toggle('on', isPinned);
  }
}

function updateMiniStatus(text, ok) {
  const el = document.getElementById('miniStatusTxt');
  const dot = document.getElementById('miniDot');
  if (el) el.textContent = text;
  if (dot) dot.style.background = ok ? '#22c55e' : '#f59e0b';
}

// ── GMeet-Style On-Screen Reactions (Win32 Layered Overlay + Arena/HTML) ─────

function buildReactionSpriteBGRA(dir, emoji) {
  const key = dir + '|' + emoji;
  if (reactSpriteCache.has(key)) return reactSpriteCache.get(key);

  const canvas = document.getElementById('reactSpriteCanvas');
  const ctx = canvas.getContext('2d', { willReadFrequently: true });
  const label = dir === 'sent' ? 'You' : 'Partner';

  ctx.font = '700 12px "Segoe UI", sans-serif';
  const textW = Math.ceil(ctx.measureText(label).width);
  const w = Math.min(180, Math.max(96, 48 + textW));
  const h = 42;
  canvas.width = w;
  canvas.height = h;
  ctx.clearRect(0, 0, w, h);

  const r = 20;
  ctx.beginPath();
  ctx.moveTo(r, 1);
  ctx.lineTo(w - r, 1);
  ctx.quadraticCurveTo(w - 1, 1, w - 1, r);
  ctx.lineTo(w - 1, h - r);
  ctx.quadraticCurveTo(w - 1, h - 1, w - r, h - 1);
  ctx.lineTo(r, h - 1);
  ctx.quadraticCurveTo(1, h - 1, 1, h - r);
  ctx.lineTo(1, r);
  ctx.quadraticCurveTo(1, 1, r, 1);
  ctx.closePath();

  ctx.fillStyle = 'rgba(15, 17, 24, 0.84)';
  ctx.fill();
  ctx.lineWidth = 1.5;
  ctx.strokeStyle = dir === 'sent' ? 'rgba(236, 72, 153, 0.65)' : 'rgba(168, 85, 247, 0.7)';
  ctx.stroke();

  ctx.textBaseline = 'middle';
  ctx.font = '22px "Segoe UI Emoji", "Apple Color Emoji", sans-serif';
  ctx.fillText(emoji, 11, h / 2 + 1);

  ctx.fillStyle = '#f9fafb';
  ctx.font = '700 12px "Segoe UI", sans-serif';
  ctx.fillText(label, 39, h / 2);

  const imgData = ctx.getImageData(0, 0, w, h).data;
  const bgra = new Uint8Array(w * h * 4);
  for (let i = 0; i < imgData.length; i += 4) {
    const a = imgData[i + 3];
    if (a === 0) continue;
    bgra[i + 0] = Math.round((imgData[i + 2] * a) / 255);
    bgra[i + 1] = Math.round((imgData[i + 1] * a) / 255);
    bgra[i + 2] = Math.round((imgData[i + 0] * a) / 255);
    bgra[i + 3] = a;
  }

  let bin = '';
  const chunk = 4096;
  for (let i = 0; i < bgra.length; i += chunk) {
    bin += String.fromCharCode.apply(null, bgra.subarray(i, i + chunk));
  }
  const res = { w: w, h: h, b64: btoa(bin) };
  if (reactSpriteCache.size > 64) {
    reactSpriteCache.delete(reactSpriteCache.keys().next().value);
  }
  reactSpriteCache.set(key, res);
  return res;
}

function spawnDomFloatBubble(containerId, dir, emoji) {
  const layer = document.getElementById(containerId);
  if (!layer) return;
  const el = document.createElement('div');
  el.className = 'gmeet-float-bubble';
  el.style.left = Math.round(6 + Math.random() * 76) + 'px';

  const emoSpan = document.createElement('span');
  emoSpan.className = 'emo';
  emoSpan.textContent = emoji;

  const whoSpan = document.createElement('span');
  whoSpan.textContent = dir === 'sent' ? 'You' : 'Partner';

  el.appendChild(emoSpan);
  el.appendChild(whoSpan);
  layer.appendChild(el);
  while (layer.children.length > 14) layer.firstChild.remove();
  setTimeout(function() { if (el.parentNode) el.remove(); }, 2500);
}

function showReaction(dir, emoji) {
  if (isMiniMode) {
    spawnDomFloatBubble('miniReactions', dir, emoji);
    return;
  }
  if (activeStageMode === 'arena') {
    spawnDomFloatBubble('arenaReactions', dir, emoji);
    return;
  }
  if (isNativeVlcCoveringStage() && window.go_spawnScreenReaction) {
    const sprite = buildReactionSpriteBGRA(dir, emoji);
    window.go_spawnScreenReaction(sprite.w, sprite.h, sprite.b64);
  } else {
    spawnDomFloatBubble('stageReactions', dir, emoji);
  }
}

// ── Gboard-Style Searchable Emoji Picker ─────────────────────────────────────

const EMOJI_CATALOG = [
  { id: 'recent', icon: '🕘', label: 'Recents', items: [] },
  { id: 'smiley', icon: '😀', label: 'Smileys', items: [
    ['😀','grin smile happy'],['😃','smile joy happy'],['😄','laugh happy grin'],['😁','beam teeth grin'],
    ['😆','xd laugh squint'],['🥹','tears grateful touched'],['😅','sweat relief laugh'],['😂','joy lol tears laugh'],
    ['🤣','rofl rolling laugh'],['🥲','smile tear bittersweet'],['😊','blush warm cute'],['😇','angel halo innocent'],
    ['🙂','slight smile ok'],['🙃','upside down silly'],['😉','wink playful'],['😌','relieved calm'],
    ['😍','heart eyes love'],['🥰','adore hearts love'],['😘','kiss blow love'],['😗','kiss whistle'],
    ['😙','kiss smile'],['😚','kiss blush'],['😋','yum tasty tongue'],['😛','tongue playful'],
    ['😜','wink tongue crazy'],['🤪','zany goofy wild'],['😝','squint tongue'],['🤑','money rich'],
    ['🤗','hug warm'],['🤭','giggle oops cover'],['🫢','gasp shock cover'],['🤫','shh quiet secret'],
    ['🤔','think hmm wonder'],['🫡','salute respect'],['🤐','zip quiet mouth'],['🤨','eyebrow doubt'],
    ['😐','neutral blank'],['😑','expressionless'],['😶','speechless'],['😏','smirk sly'],
    ['😒','unamused meh'],['🙄','eye roll'],['😬','grimace awkward'],['😮‍💨','exhale sigh phew'],
    ['🤥','pinocchio lie'],['😔','pensive sad'],['😪','sleepy tired'],['🤤','drool yummy'],
    ['😴','zzz sleep'],['😷','mask sick'],['🤯','mind blown shock'],['🥳','party celebrate hat'],
    ['🤠','cowboy yeehaw'],['😎','cool sunglasses'],['🤓','nerd glasses'],['🧐','monocle inspect'],
    ['😕','confused'],['😟','worried'],['😮','wow open mouth gasp'],['😯','hushed surprise'],
    ['😲','astonished shock'],['😳','flushed embarrassed'],['🥺','pleading puppy eyes'],['😨','fearful scared'],
    ['😰','anxious sweat'],['😢','cry tear sad'],['😭','sob loud cry tears'],['😱','scream horror OMG'],
    ['😤','triumph huff'],['😡','angry mad rage'],['😈','devil smirk'],['💀','skull dead lol'],
    ['👻','ghost spooky'],['🤡','clown'],['👽','alien ufo'],['🤖','robot']
  ]},
  { id: 'love', icon: '❤️', label: 'Love', items: [
    ['❤️','red heart love'],['🩷','pink heart cute'],['🧡','orange heart'],['💛','yellow heart'],
    ['💚','green heart'],['💙','blue heart'],['💜','purple heart'],['🖤','black heart'],
    ['🤍','white heart'],['💔','broken heart sad'],['❤️‍🔥','heart on fire passion'],['❤️‍🩹','mending heart heal'],
    ['💕','two hearts couple'],['💞','revolving hearts'],['💓','beating heart'],['💗','growing heart'],
    ['💖','sparkling heart'],['💘','cupid arrow heart'],['💝','gift ribbon heart'],['💌','love letter'],
    ['💋','kiss mark lips'],['🫶','heart hands love'],['💑','couple heart'],['💏','kiss couple'],
    ['🌹','rose flower romance'],['💐','bouquet flowers'],['🧸','teddy bear cute'],['🍫','chocolate sweet']
  ]},
  { id: 'hands', icon: '🙌', label: 'Gestures', items: [
    ['👍','thumbs up like yes'],['👎','thumbs down no'],['👏','clap applause bravo'],['🙌','raised hands hooray'],
    ['🤝','handshake deal'],['🙏','pray thanks please'],['✌️','peace victory'],['🤞','fingers crossed luck'],
    ['🫰','finger heart kpop'],['🤟','love you sign'],['🤘','rock on'],['👌','ok perfect'],
    ['🤌','chefs kiss italian'],['👈','point left'],['👉','point right'],['👋','wave hello bye'],
    ['💪','muscle strong flex'],['👀','eyes look watch'],['🫣','peek shy scary'],['🫂','people hugging comfort'],
    ['🤦','facepalm'],['🤷','shrug idk'],['💃','dance woman'],['🕺','dance man']
  ]},
  { id: 'movie', icon: '🍿', label: 'Movie & Snacks', items: [
    ['🍿','popcorn movie snack'],['🎬','clapper movie action'],['🎥','camera cinema film'],['📽️','projector cinema'],
    ['🎞️','film frames'],['📺','tv screen show'],['🎭','drama theater masks'],['🎟️','ticket cinema'],
    ['🛋️','couch sofa cozy'],['🎧','headphones audio'],['🍕','pizza slice'],['🍔','burger'],
    ['🍟','fries'],['🌮','taco'],['🍜','ramen noodles'],['🍣','sushi'],
    ['🍦','ice cream'],['🍩','donut sweet'],['🍪','cookie'],['🎂','cake birthday'],
    ['🍓','strawberry'],['☕','coffee tea warm'],['🧋','boba bubble tea'],['🥤','soda cup drink'],
    ['🍷','wine glass date'],['🥂','cheers toast clink'],['🍻','beers cheers'],['🕯️','candle cozy date']
  ]},
  { id: 'party', icon: '🎉', label: 'Party & Games', items: [
    ['🎉','party popper tada'],['🎊','confetti ball'],['✨','sparkles magic'],['🔥','fire lit hot'],
    ['💥','boom explosion'],['💫','dizzy star'],['⭐','star'],['🌟','glowing star'],
    ['⚡','lightning zap'],['💯','100 perfect'],['🏆','trophy winner'],['🥇','gold medal first'],
    ['👑','crown king queen'],['💎','gem diamond'],['🎈','balloon party'],['🎁','gift present'],
    ['🎯','bullseye target'],['🎲','dice game'],['🎮','controller video game'],['🎨','art paint draw'],
    ['🚢','ship battleship'],['♟️','chess checkers'],['🃏','joker card'],['🎵','music note']
  ]},
  { id: 'animals', icon: '🐱', label: 'Animals', items: [
    ['🐱','cat kitty'],['🐶','dog puppy'],['🐭','mouse'],['🐹','hamster'],
    ['🐰','rabbit bunny'],['🦊','fox'],['🐻','bear'],['🐼','panda'],
    ['🐨','koala'],['🐯','tiger'],['🦁','lion'],['🐸','frog'],
    ['🐵','monkey'],['🙈','see no evil monkey'],['🙉','hear no evil'],['🙊','speak no evil'],
    ['🐧','penguin'],['🦉','owl night'],['🦋','butterfly'],['🐝','bee'],
    ['🐢','turtle'],['🐙','octopus'],['🐬','dolphin'],['🦄','unicorn magic']
  ]},
  { id: 'vibes', icon: '🌙', label: 'Vibes', items: [
    ['🌙','crescent moon night'],['🌕','full moon'],['🌌','milky way galaxy'],['🌠','shooting star wish'],
    ['☀️','sun bright'],['🌈','rainbow'],['🌧️','rain cozy'],['❄️','snowflake cold'],
    ['🌊','wave ocean'],['🏡','home cozy'],['🛏️','bed sleep'],['⏰','alarm clock time'],
    ['💡','lightbulb idea'],['🔮','crystal ball predict'],['✅','check yes done'],['❌','cross no wrong']
  ]}
];

function loadRecentEmojis() {
  try {
    const raw = localStorage.getItem('closeby_recent_emojis');
    if (raw) {
      const arr = JSON.parse(raw);
      if (Array.isArray(arr) && arr.length > 0) return arr.slice(0, 24);
    }
  } catch (_) {}
  return ['💖','😂','🍿','🥰','🔥','😭','👏','😮','❤️','🎬','🎨','✨','👍','🎉','🥺','😘'];
}
let recentEmojis = loadRecentEmojis();

function rememberRecentEmoji(emo) {
  if (!emo) return;
  recentEmojis = [emo].concat(recentEmojis.filter(x => x !== emo)).slice(0, 24);
  try { localStorage.setItem('closeby_recent_emojis', JSON.stringify(recentEmojis)); } catch (_) {}
}

function initEmojiPickerUI() {
  activeEmojiCat = 'smiley';
  const bar = document.getElementById('emoCatBar');
  bar.textContent = '';
  EMOJI_CATALOG.forEach(function(cat) {
    const b = document.createElement('button');
    b.type = 'button';
    b.className = 'emo-cat-btn' + (cat.id === activeEmojiCat ? ' active' : '');
    b.textContent = cat.icon;
    b.title = cat.label;
    b.onclick = function() {
      activeEmojiCat = cat.id;
      document.getElementById('emoSearchIn').value = '';
      Array.from(bar.children).forEach((el, idx) => {
        el.classList.toggle('active', EMOJI_CATALOG[idx].id === activeEmojiCat);
      });
      renderEmojiGrid('');
    };
    bar.appendChild(b);
  });
  document.getElementById('emoSearchIn').addEventListener('input', function() {
    renderEmojiGrid(this.value);
  });
  renderEmojiGrid('');
}

function renderEmojiGrid(query) {
  const grid = document.getElementById('emoGrid');
  grid.textContent = '';
  const q = (query || '').trim().toLowerCase();
  let list = [];
  if (q) {
    const seen = new Set();
    EMOJI_CATALOG.forEach(function(cat) {
      if (cat.id === 'recent') return;
      cat.items.forEach(function(pair) {
        if (!seen.has(pair[0]) && (pair[1].includes(q) || pair[0].includes(q))) {
          seen.add(pair[0]);
          list.push(pair[0]);
        }
      });
    });
  } else if (activeEmojiCat === 'recent') {
    list = recentEmojis.slice();
  } else {
    const found = EMOJI_CATALOG.find(c => c.id === activeEmojiCat) || EMOJI_CATALOG[1];
    list = found.items.map(pair => pair[0]);
  }
  if (list.length === 0) {
    const empty = document.createElement('div');
    empty.className = 'emo-empty';
    empty.textContent = 'No matching emojis found.';
    grid.appendChild(empty);
    return;
  }
  list.forEach(function(emo) {
    const btn = document.createElement('button');
    btn.type = 'button';
    btn.className = 'emo-cell';
    btn.textContent = emo;
    btn.onclick = function() { onEmojiPicked(emo); };
    grid.appendChild(btn);
  });
}

function openEmojiPicker(mode) {
  emojiPickerMode = mode;
  emojiPickerOpen = true;
  document.getElementById('emojiPicker').classList.add('open');
  document.getElementById('emoTriggerBtn').classList.add('active');
  document.getElementById('emoModeLbl').textContent = mode === 'reaction' ? 'Float on Screen' : 'Insert in Chat';
  renderEmojiGrid(document.getElementById('emoSearchIn').value);
}

function closeEmojiPicker() {
  emojiPickerOpen = false;
  document.getElementById('emojiPicker').classList.remove('open');
  document.getElementById('emoTriggerBtn').classList.remove('active');
}

function toggleChatEmojiPicker() {
  if (emojiPickerOpen && emojiPickerMode === 'chat') closeEmojiPicker();
  else openEmojiPicker('chat');
}

function openReactionEmojiPicker() {
  if (sidebarCollapsed) toggleSidebar();
  openEmojiPicker('reaction');
  document.getElementById('emoSearchIn').focus();
}

function onEmojiPicked(emo) {
  rememberRecentEmoji(emo);
  if (emojiPickerMode === 'reaction') {
    sendReaction(emo);
    return;
  }
  const input = document.getElementById('chatIn');
  const start = typeof input.selectionStart === 'number' ? input.selectionStart : input.value.length;
  const end = typeof input.selectionEnd === 'number' ? input.selectionEnd : input.value.length;
  const next = input.value.slice(0, start) + emo + input.value.slice(end);
  if (next.length <= 400) {
    input.value = next;
    const caret = start + emo.length;
    input.focus();
    try { input.setSelectionRange(caret, caret); } catch (_) {}
  }
}

// ── Full-Screen Game Arena Registry (Extensible Plug-In Modules) ─────────────

const ARENA_GAMES = {};
const ARENA_ORDER = [];
let activeArenaGameId = ''; // '' = Launcher Grid

function registerArenaGame(def) {
  if (!def || !def.id) return;
  if (!ARENA_GAMES[def.id]) ARENA_ORDER.push(def.id);
  ARENA_GAMES[def.id] = def;
}

function sendGamePacket(gameId, payloadObj) {
  const pkt = Object.assign({ game: gameId }, payloadObj || {});
  if (window.go_sendGame) {
    window.go_sendGame(JSON.stringify(pkt));
  }
}

function gameNotice(msg) {
  chatNotice('🎮 ' + msg);
}

function openArenaLauncher() {
  activeArenaGameId = '';
  renderArenaView();
}

function openArenaGame(id, notifyPartner) {
  if (!ARENA_GAMES[id]) return;
  activeArenaGameId = id;
  renderArenaView();
  if (notifyPartner && partnerInfo.online) {
    const g = ARENA_GAMES[id];
    sendGamePacket('_invite', { gameId: g.id, title: g.icon + ' ' + g.title });
  }
}

function renderArenaView() {
  const body = document.getElementById('arenaBody');
  const titleEl = document.getElementById('arenaTitle');
  const subEl = document.getElementById('arenaSub');
  const backBtn = document.getElementById('arenaBackBtn');
  const invBtn = document.getElementById('arenaInviteBtn');
  if (!body) return;
  body.textContent = '';

  if (!activeArenaGameId || !ARENA_GAMES[activeArenaGameId]) {
    backBtn.style.display = 'none';
    invBtn.style.display = 'none';
    titleEl.textContent = '🎮 CloseBy Game Arena';
    subEl.textContent = 'Pick a full-screen 2-player game — video chat & encrypted chat stay live on the right!';

    const grid = document.createElement('div');
    grid.className = 'arena-launcher-grid';
    ARENA_ORDER.forEach(function(id) {
      const g = ARENA_GAMES[id];
      const card = document.createElement('button');
      card.type = 'button';
      card.className = 'arena-card';

      const top = document.createElement('div');
      top.className = 'arena-card-top';
      const ico = document.createElement('span');
      ico.className = 'arena-card-icon';
      ico.textContent = g.icon;
      const tag = document.createElement('span');
      tag.className = 'arena-card-tag';
      tag.textContent = g.tag || '2-Player';
      top.appendChild(ico);
      top.appendChild(tag);

      const name = document.createElement('div');
      name.className = 'arena-card-name';
      name.textContent = g.title;

      const desc = document.createElement('div');
      desc.className = 'arena-card-desc';
      desc.textContent = g.desc;

      card.appendChild(top);
      card.appendChild(name);
      card.appendChild(desc);
      card.onclick = function() { openArenaGame(id, true); };
      grid.appendChild(card);
    });
    body.appendChild(grid);
    return;
  }

  const g = ARENA_GAMES[activeArenaGameId];
  backBtn.style.display = 'inline-block';
  invBtn.style.display = 'inline-block';
  titleEl.textContent = g.icon + ' ' + g.title;
  subEl.textContent = g.desc;

  const wrap = document.createElement('div');
  wrap.className = 'arena-game-wrap';
  body.appendChild(wrap);
  if (g.render) g.render(wrap);
}

function resetAllArenaGames() {
  activeArenaGameId = '';
  pendingArenaInvite = null;
  document.getElementById('arenaInvitePill').classList.remove('show');
  ARENA_ORDER.forEach(function(id) {
    const g = ARENA_GAMES[id];
    if (g && g.init) g.init();
  });
  if (activeStageMode === 'arena') renderArenaView();
}

function onGameEvent(fromSid, rawPayload) {
  if (fromSid) peerSid = fromSid;
  let pkt = null;
  try { pkt = JSON.parse(rawPayload); } catch (_) { return; }
  if (!pkt || !pkt.game) return;

  if (pkt.game === '_invite') {
    if (pkt.gameId && ARENA_GAMES[pkt.gameId]) {
      if (activeStageMode !== 'arena' || activeArenaGameId !== pkt.gameId) {
        pendingArenaInvite = { gameId: pkt.gameId, title: String(pkt.title || ARENA_GAMES[pkt.gameId].title).slice(0, 40) };
        const pill = document.getElementById('arenaInvitePill');
        pill.textContent = '🎮 Join ' + pendingArenaInvite.title;
        pill.classList.add('show');
        playSoftChime('turn');
      }
    }
    return;
  }
  if (pkt.game === '_break') {
    if (pkt.action === 'start' && Number(pkt.secs) > 0) {
      applyBreakTimer(Date.now() + Math.min(3600, Number(pkt.secs)) * 1000);
      chatNotice('☕ Partner started a synced break timer.');
      playSoftChime('turn');
    } else if (pkt.action === 'stop') {
      applyBreakTimer(0);
    }
    return;
  }
  if (pkt.game === '_rate') {
    handleRatePacket(pkt);
    return;
  }
  if (pkt.game === '_laser') {
    addLaserPoint(Number(pkt.x || 0), Number(pkt.y || 0), '#38bdf8');
    return;
  }
  if (pkt.game === '_xfer') {
    handleXferSignaling(pkt);
    return;
  }

  const g = ARENA_GAMES[pkt.game];
  if (!g) return;
  if (g.onPacket) g.onPacket(pkt);

  if (activeStageMode === 'arena' && activeArenaGameId === pkt.game) {
    if (!g.liveNoFullRerender || pkt.rerender !== false) {
      renderArenaView();
    }
  } else if (pkt.game !== 'draw' || pkt.action === 'round') {
    pendingArenaInvite = { gameId: g.id, title: g.icon + ' ' + g.title };
    const pill = document.getElementById('arenaInvitePill');
    pill.textContent = '🎮 Join ' + pendingArenaInvite.title;
    pill.classList.add('show');
  }
}

// ── Arena Game 1: 🎨 Draw & Guess (Full-Stage Skribbl-style Canvas) ──────────
let drawGuessChatHook = null;
function checkDrawGuessFromChat(dir, text) {
  if (drawGuessChatHook) drawGuessChatHook(dir, text);
}

(function registerDrawGuessGame() {
  const WORDS = {
    movies: ['TITANIC','INCEPTION','AVATAR','BATMAN','JURASSIC PARK','HARRY POTTER','LION KING','FROZEN','SPIDERMAN','MATRIX','JOKER','SHREK'],
    bollywood: ['SHOLAY','DANGAL','THREE IDIOTS','DDLJ','BAAHUBALI','LAGAAN','ZINDAGI NA MILEGI DOBARA','PK','QUEEN','STREE'],
    anime: ['NARUTO','PIKACHU','SPIRITED AWAY','DEATH NOTE','ONE PIECE','TOTORO','DRAGON BALL','DEMON SLAYER','ATTACK ON TITAN'],
    everyday: ['POPCORN','PIZZA','UMBRELLA','GUITAR','SUNSET','COFFEE','BICYCLE','ROCKET','BUTTERFLY','PENGUIN','RAINBOW','HEADPHONES']
  };
  const COLORS = ['#ffffff','#ec4899','#a855f7','#38bdf8','#22c55e','#facc15','#fb923c','#ef4444'];
  const W = 800;
  const H = 450;

  let st = null;
  let canvasRef = null;
  let strokeBuf = [];
  let flushTimer = null;
  let clockTimer = null;

  function initState() {
    if (clockTimer) { clearInterval(clockTimer); clockTimer = null; }
    st = {
      youScore: 0,
      peerScore: 0,
      role: 'idle', // 'idle' | 'drawer' | 'guesser'
      secretWord: '',
      wordHint: '',
      cat: 'movies',
      color: '#ffffff',
      size: 5,
      eraser: false,
      strokes: [], // [{c, s, pts:[[x,y],...]}]
      endsAt: 0,
      solved: false,
      roundMsg: 'Click "I\'ll Draw!" to pick a secret word — your partner guesses right in Chat!'
    };
  }

  function maskWord(w) {
    return w.replace(/[A-Za-z0-9]/g, '_ ').trim();
  }

  function startClock() {
    if (clockTimer) clearInterval(clockTimer);
    clockTimer = setInterval(function() {
      const el = document.getElementById('dgTimerLbl');
      if (!st || !st.endsAt || st.solved) {
        clearInterval(clockTimer);
        clockTimer = null;
        return;
      }
      const rem = Math.max(0, Math.ceil((st.endsAt - Date.now()) / 1000));
      if (el) el.textContent = rem + 's';
      if (rem <= 0) {
        clearInterval(clockTimer);
        clockTimer = null;
        if (st.role === 'drawer' && !st.solved) {
          st.solved = true;
          st.roundMsg = 'Time up! The word was: ' + st.secretWord;
          sendGamePacket('draw', { action: 'timeout', word: st.secretWord, rerender: true });
          if (activeStageMode === 'arena' && activeArenaGameId === 'draw') renderArenaView();
        }
      }
    }, 300);
  }

  function redrawCanvas() {
    if (!canvasRef) return;
    const ctx = canvasRef.getContext('2d');
    ctx.fillStyle = '#10131c';
    ctx.fillRect(0, 0, W, H);
    ctx.lineCap = 'round';
    ctx.lineJoin = 'round';
    st.strokes.forEach(function(sk) {
      if (!sk.pts || sk.pts.length < 2) return;
      ctx.strokeStyle = sk.c;
      ctx.lineWidth = sk.s;
      ctx.beginPath();
      ctx.moveTo(sk.pts[0][0], sk.pts[0][1]);
      for (let i = 1; i < sk.pts.length; i++) {
        ctx.lineTo(sk.pts[i][0], sk.pts[i][1]);
      }
      ctx.stroke();
    });
  }

  function drawSegOnCanvas(c, s, pts) {
    if (!canvasRef || !pts || pts.length < 2) return;
    const ctx = canvasRef.getContext('2d');
    ctx.lineCap = 'round';
    ctx.lineJoin = 'round';
    ctx.strokeStyle = c;
    ctx.lineWidth = s;
    ctx.beginPath();
    ctx.moveTo(pts[0][0], pts[0][1]);
    for (let i = 1; i < pts.length; i++) ctx.lineTo(pts[i][0], pts[i][1]);
    ctx.stroke();
  }

  function flushStrokeBuf() {
    if (flushTimer) { clearTimeout(flushTimer); flushTimer = null; }
    if (strokeBuf.length === 0) return;
    const batch = strokeBuf.slice();
    strokeBuf = [];
    sendGamePacket('draw', { action: 'segs', segs: batch, rerender: false });
  }

  function beginDrawingWord(word) {
    const clean = word.trim().toUpperCase().slice(0, 32);
    if (!clean) return;
    st.role = 'drawer';
    st.secretWord = clean;
    st.wordHint = maskWord(clean);
    st.strokes = [];
    st.solved = false;
    st.endsAt = Date.now() + 65000;
    st.roundMsg = 'Draw: ' + clean + ' (Partner guesses in Chat!)';
    startClock();
    sendGamePacket('draw', { action: 'round', hint: st.wordHint, len: clean.length, secs: 65, rerender: true });
    renderArenaView();
  }

  drawGuessChatHook = function(dir, text) {
    if (!st || st.role !== 'drawer' || st.solved || dir !== 'recv' || !st.secretWord) return;
    const guess = text.trim().toUpperCase().replace(/\s+/g, ' ');
    const target = st.secretWord.trim().toUpperCase().replace(/\s+/g, ' ');
    if (guess === target) {
      st.solved = true;
      st.peerScore++;
      st.youScore++;
      st.roundMsg = '🎉 Partner guessed "' + st.secretWord + '"! +1 point each!';
      sendGamePacket('draw', { action: 'solved', word: st.secretWord, rerender: true });
      playSoftChime('win');
      sendReaction('🎉');
      if (activeStageMode === 'arena' && activeArenaGameId === 'draw') renderArenaView();
    }
  };

  registerArenaGame({
    id: 'draw',
    icon: '🎨',
    title: 'Draw & Guess',
    tag: 'Live Canvas',
    desc: 'Skribbl-style full-screen drawing pad. Draw a movie or word while your partner guesses in Chat!',
    liveNoFullRerender: true,
    init: initState,
    onPacket: function(pkt) {
      if (!st) initState();
      if (pkt.action === 'round') {
        st.role = 'guesser';
        st.secretWord = '';
        st.wordHint = String(pkt.hint || '_ _ _');
        st.strokes = [];
        st.solved = false;
        st.endsAt = Date.now() + Math.min(120, Number(pkt.secs || 65)) * 1000;
        st.roundMsg = 'Partner is drawing! Type your guess in Chat → (' + st.wordHint + ')';
        startClock();
        playSoftChime('turn');
      } else if (pkt.action === 'segs' && Array.isArray(pkt.segs)) {
        pkt.segs.forEach(function(seg) {
          if (seg && Array.isArray(seg.pts) && seg.pts.length >= 2) {
            st.strokes.push(seg);
            drawSegOnCanvas(seg.c || '#ffffff', Number(seg.s || 5), seg.pts);
          }
        });
      } else if (pkt.action === 'clear') {
        st.strokes = [];
        redrawCanvas();
      } else if (pkt.action === 'undo') {
        st.strokes.pop();
        redrawCanvas();
      } else if (pkt.action === 'solved') {
        st.solved = true;
        st.youScore++;
        st.peerScore++;
        st.roundMsg = '🎉 You nailed it! Word: ' + String(pkt.word || '');
        playSoftChime('win');
      } else if (pkt.action === 'timeout') {
        st.solved = true;
        st.roundMsg = '⏰ Time up! The word was: ' + String(pkt.word || '');
      }
    },
    render: function(root) {
      if (!st) initState();
      const top = document.createElement('div');
      top.className = 'g-bar';

      const left = document.createElement('div');
      left.className = 'draw-tools';
      const score = document.createElement('span');
      score.className = 'g-score-pill';
      score.textContent = 'Co-op Score: ' + st.youScore;
      left.appendChild(score);

      const timer = document.createElement('span');
      timer.className = 'g-score-pill';
      timer.id = 'dgTimerLbl';
      timer.textContent = st.endsAt && !st.solved ? (Math.max(0, Math.ceil((st.endsAt - Date.now()) / 1000)) + 's') : '--';
      left.appendChild(timer);

      const right = document.createElement('div');
      right.className = 'draw-tools';
      const catSel = document.createElement('select');
      catSel.className = 'cam-select';
      catSel.style.width = 'auto';
      [['movies','Movies'],['bollywood','Bollywood'],['anime','Anime'],['everyday','Everyday']].forEach(function(p) {
        const o = document.createElement('option');
        o.value = p[0]; o.textContent = p[1];
        catSel.appendChild(o);
      });
      catSel.value = st.cat;
      catSel.onchange = function() { st.cat = this.value; };
      right.appendChild(catSel);

      const drawRnd = document.createElement('button');
      drawRnd.type = 'button';
      drawRnd.className = 'g-btn primary';
      drawRnd.textContent = '✏️ Draw Random Word';
      drawRnd.onclick = function() {
        const list = WORDS[st.cat] || WORDS.movies;
        const pick = list[Math.floor(Math.random() * list.length)];
        beginDrawingWord(pick);
      };
      right.appendChild(drawRnd);

      const customIn = document.createElement('input');
      customIn.className = 'g-input';
      customIn.style.width = '126px';
      customIn.placeholder = 'Custom word...';
      customIn.maxLength = 28;
      const customGo = document.createElement('button');
      customGo.type = 'button';
      customGo.className = 'g-btn';
      customGo.textContent = 'Draw It';
      customGo.onclick = function() { if (customIn.value.trim()) beginDrawingWord(customIn.value); };
      right.appendChild(customIn);
      right.appendChild(customGo);

      top.appendChild(left);
      top.appendChild(right);
      root.appendChild(top);

      const banner = document.createElement('div');
      banner.className = 'g-status-banner';
      banner.textContent = st.roundMsg;
      root.appendChild(banner);

      if (st.role === 'drawer' || st.role === 'idle') {
        const bar = document.createElement('div');
        bar.className = 'g-bar';
        const sw = document.createElement('div');
        sw.className = 'draw-tools';
        COLORS.forEach(function(col) {
          const b = document.createElement('button');
          b.type = 'button';
          b.className = 'swatch-btn' + (!st.eraser && st.color === col ? ' active' : '');
          b.style.background = col;
          b.onclick = function() { st.eraser = false; st.color = col; renderArenaView(); };
          sw.appendChild(b);
        });
        [[3,'S'],[6,'M'],[12,'L']].forEach(function(p) {
          const b = document.createElement('button');
          b.type = 'button';
          b.className = 'g-btn' + (st.size === p[0] ? ' active' : '');
          b.textContent = p[1];
          b.onclick = function() { st.size = p[0]; renderArenaView(); };
          sw.appendChild(b);
        });
        const er = document.createElement('button');
        er.type = 'button';
        er.className = 'g-btn' + (st.eraser ? ' active' : '');
        er.textContent = 'Eraser';
        er.onclick = function() { st.eraser = !st.eraser; renderArenaView(); };
        sw.appendChild(er);

        const acts = document.createElement('div');
        acts.className = 'draw-tools';
        const undo = document.createElement('button');
        undo.type = 'button'; undo.className = 'g-btn'; undo.textContent = 'Undo';
        undo.onclick = function() {
          st.strokes.pop();
          redrawCanvas();
          sendGamePacket('draw', { action: 'undo', rerender: false });
        };
        const clr = document.createElement('button');
        clr.type = 'button'; clr.className = 'g-btn'; clr.textContent = 'Clear';
        clr.onclick = function() {
          st.strokes = [];
          redrawCanvas();
          sendGamePacket('draw', { action: 'clear', rerender: false });
        };
        acts.appendChild(undo);
        acts.appendChild(clr);
        bar.appendChild(sw);
        bar.appendChild(acts);
        root.appendChild(bar);
      }

      const box = document.createElement('div');
      box.className = 'draw-canvas-box';
      const cv = document.createElement('canvas');
      cv.className = 'draw-canvas';
      cv.width = W;
      cv.height = H;
      canvasRef = cv;
      box.appendChild(cv);
      root.appendChild(box);
      redrawCanvas();

      let drawing = false;
      let curPts = [];
      function canvasPos(e) {
        const r = cv.getBoundingClientRect();
        return [
          Math.round(((e.clientX - r.left) / (r.width || 1)) * W),
          Math.round(((e.clientY - r.top) / (r.height || 1)) * H)
        ];
      }
      cv.addEventListener('pointerdown', function(e) {
        if (st.role === 'guesser') return;
        e.preventDefault();
        drawing = true;
        try { cv.setPointerCapture(e.pointerId); } catch (_) {}
        const pt = canvasPos(e);
        curPts = [pt, [pt[0] + 1, pt[1] + 1]];
        const c = st.eraser ? '#10131c' : st.color;
        const s = st.eraser ? st.size * 3 : st.size;
        drawSegOnCanvas(c, s, curPts);
      });
      cv.addEventListener('pointermove', function(e) {
        if (!drawing) return;
        const pt = canvasPos(e);
        const last = curPts[curPts.length - 1];
        if (Math.hypot(pt[0] - last[0], pt[1] - last[1]) < 3) return;
        const c = st.eraser ? '#10131c' : st.color;
        const s = st.eraser ? st.size * 3 : st.size;
        drawSegOnCanvas(c, s, [last, pt]);
        curPts.push(pt);
        if (curPts.length >= 10) {
          const seg = { c: c, s: s, pts: curPts.slice() };
          st.strokes.push(seg);
          strokeBuf.push(seg);
          curPts = [pt];
          if (!flushTimer) flushTimer = setTimeout(flushStrokeBuf, 85);
        }
      });
      function endStroke(e) {
        if (!drawing) return;
        drawing = false;
        try { cv.releasePointerCapture(e.pointerId); } catch (_) {}
        if (curPts.length >= 2) {
          const c = st.eraser ? '#10131c' : st.color;
          const s = st.eraser ? st.size * 3 : st.size;
          const seg = { c: c, s: s, pts: curPts.slice() };
          st.strokes.push(seg);
          strokeBuf.push(seg);
        }
        curPts = [];
        flushStrokeBuf();
      }
      cv.addEventListener('pointerup', endStroke);
      cv.addEventListener('pointercancel', endStroke);
    }
  });
})();

// ── Arena Game 2: 🚢 Battleship (Dual 8×8 Naval Duel) ────────────────────────
(function registerBattleshipGame() {
  const SHIPS = [4, 3, 3, 2];
  let st = null;

  function makeEmptyGrid() { return new Array(64).fill(0); }

  function placeRandomShips() {
    const g = makeEmptyGrid();
    for (let s = 0; s < SHIPS.length; s++) {
      const len = SHIPS[s];
      for (let tries = 0; tries < 200; tries++) {
        const horiz = Math.random() < 0.5;
        const r = Math.floor(Math.random() * (horiz ? 8 : (9 - len)));
        const c = Math.floor(Math.random() * (horiz ? (9 - len) : 8));
        let ok = true;
        for (let k = 0; k < len; k++) {
          const idx = (r + (horiz ? 0 : k)) * 8 + (c + (horiz ? k : 0));
          if (g[idx] !== 0) { ok = false; break; }
        }
        if (ok) {
          for (let k = 0; k < len; k++) {
            g[(r + (horiz ? 0 : k)) * 8 + (c + (horiz ? k : 0))] = 1;
          }
          break;
        }
      }
    }
    return g;
  }

  function initState() {
    st = {
      youWins: 0,
      peerWins: 0,
      phase: 'setup', // 'setup' | 'play' | 'over'
      myFleet: placeRandomShips(), // 0 empty, 1 ship, 2 hit, 3 miss
      myRadar: makeEmptyGrid(),    // 0 unknown, 2 hit, 3 miss
      myReady: false,
      peerReady: false,
      myTurn: false,
      winner: '',
      status: 'Arrange your 4 ships (or click Randomize), then click Ready!'
    };
  }

  function startBattleIfBothReady() {
    if (st.myReady && st.peerReady && st.phase === 'setup') {
      st.phase = 'play';
      st.myTurn = isHostRoom;
      st.status = st.myTurn ? '🎯 Battle started! Fire on Enemy Radar!' : '⏳ Battle started! Partner fires first...';
      playSoftChime('turn');
    }
  }

  registerArenaGame({
    id: 'battleship',
    icon: '🚢',
    title: 'Battleship',
    tag: 'Strategy',
    desc: '8×8 Naval Duel with dual fleet & attack radar. Sink all 12 enemy ship cells first!',
    init: initState,
    onPacket: function(pkt) {
      if (!st) initState();
      if (pkt.action === 'ready') {
        st.peerReady = true;
        if (!st.myReady) st.status = 'Partner\'s fleet is ready! Lock yours to begin.';
        startBattleIfBothReady();
      } else if (pkt.action === 'fire' && st.phase === 'play') {
        const idx = Number(pkt.idx);
        if (idx < 0 || idx >= 64) return;
        const hit = st.myFleet[idx] === 1;
        st.myFleet[idx] = hit ? 2 : 3;
        const remaining = st.myFleet.filter(x => x === 1).length;
        sendGamePacket('battleship', { action: 'result', idx: idx, hit: hit, lost: remaining === 0 });
        if (remaining === 0) {
          st.phase = 'over';
          st.winner = 'partner';
          st.peerWins++;
          st.status = '💥 Partner sank your last ship!';
        } else {
          st.myTurn = true;
          st.status = hit ? '💥 Partner HIT your ship! Your turn to fire!' : '💦 Partner missed! Your turn to fire!';
          playSoftChime('turn');
        }
      } else if (pkt.action === 'result' && st.phase === 'play') {
        const idx = Number(pkt.idx);
        if (idx < 0 || idx >= 64) return;
        st.myRadar[idx] = pkt.hit ? 2 : 3;
        if (pkt.lost) {
          st.phase = 'over';
          st.winner = 'you';
          st.youWins++;
          st.status = '🏆 Direct hit! You sank Partner\'s entire fleet!';
          playSoftChime('win');
          sendReaction('🎉');
        } else {
          st.myTurn = false;
          st.status = pkt.hit ? '🔥 Direct HIT! Waiting for partner\'s shot...' : '💦 Splash (Miss). Waiting for partner\'s shot...';
        }
      } else if (pkt.action === 'rematch') {
        const yw = st.youWins, pw = st.peerWins;
        initState();
        st.youWins = yw; st.peerWins = pw;
        st.status = 'New battle! Randomize your fleet and click Ready.';
      }
    },
    render: function(root) {
      if (!st) initState();
      const top = document.createElement('div');
      top.className = 'g-bar';
      const sc = document.createElement('span');
      sc.className = 'g-score-pill';
      sc.textContent = 'Wins: You ' + st.youWins + ' – ' + st.peerWins + ' Partner';
      top.appendChild(sc);

      const ctrls = document.createElement('div');
      ctrls.className = 'draw-tools';
      if (st.phase === 'setup') {
        const rnd = document.createElement('button');
        rnd.type = 'button'; rnd.className = 'g-btn'; rnd.textContent = '🎲 Randomize Fleet';
        rnd.onclick = function() {
          if (st.myReady) return;
          st.myFleet = placeRandomShips();
          renderArenaView();
        };
        const rdy = document.createElement('button');
        rdy.type = 'button'; rdy.className = 'g-btn primary'; rdy.textContent = st.myReady ? '✅ Fleet Locked' : '🔒 Ready for Battle';
        rdy.onclick = function() {
          if (st.myReady) return;
          st.myReady = true;
          st.status = 'Fleet locked — waiting for partner...';
          sendGamePacket('battleship', { action: 'ready' });
          startBattleIfBothReady();
          renderArenaView();
        };
        ctrls.appendChild(rnd);
        ctrls.appendChild(rdy);
      } else {
        const rem = document.createElement('button');
        rem.type = 'button'; rem.className = 'g-btn primary'; rem.textContent = '🔄 New Battle';
        rem.onclick = function() {
          const yw = st.youWins, pw = st.peerWins;
          initState();
          st.youWins = yw; st.peerWins = pw;
          sendGamePacket('battleship', { action: 'rematch' });
          renderArenaView();
        };
        ctrls.appendChild(rem);
      }
      top.appendChild(ctrls);
      root.appendChild(top);

      const banner = document.createElement('div');
      banner.className = 'g-status-banner';
      banner.textContent = st.status;
      root.appendChild(banner);

      const boards = document.createElement('div');
      boards.className = 'bs-boards';

      // Panel 1: Your Fleet
      const p1 = document.createElement('div');
      p1.className = 'bs-panel';
      const t1 = document.createElement('div');
      t1.className = 'bs-panel-title';
      t1.textContent = '🛡️ Your Fleet (' + st.myFleet.filter(x => x === 1).length + ' left)';
      const g1 = document.createElement('div');
      g1.className = 'bs-grid';
      st.myFleet.forEach(function(val) {
        const c = document.createElement('div');
        c.className = 'bs-cell' + (val === 1 ? ' ship' : (val === 2 ? ' hit' : (val === 3 ? ' miss' : '')));
        c.textContent = val === 2 ? '💥' : (val === 3 ? '•' : '');
        g1.appendChild(c);
      });
      p1.appendChild(t1);
      p1.appendChild(g1);

      // Panel 2: Attack Radar
      const p2 = document.createElement('div');
      p2.className = 'bs-panel';
      const t2 = document.createElement('div');
      t2.className = 'bs-panel-title';
      t2.textContent = '🎯 Enemy Radar (' + st.myRadar.filter(x => x === 2).length + '/12 hits)';
      const g2 = document.createElement('div');
      g2.className = 'bs-grid';
      st.myRadar.forEach(function(val, idx) {
        const c = document.createElement('button');
        c.type = 'button';
        c.className = 'bs-cell' + (val === 2 ? ' hit' : (val === 3 ? ' miss' : ''));
        c.textContent = val === 2 ? '🔥' : (val === 3 ? '•' : '');
        c.onclick = function() {
          if (st.phase !== 'play' || !st.myTurn || val !== 0) return;
          st.myTurn = false;
          st.status = '🚀 Torpedo away...';
          sendGamePacket('battleship', { action: 'fire', idx: idx });
          renderArenaView();
        };
        g2.appendChild(c);
      });
      p2.appendChild(t2);
      p2.appendChild(g2);

      boards.appendChild(p1);
      boards.appendChild(p2);
      root.appendChild(boards);
    }
  });
})();

// ── Arena Game 3: 🔴🟡 Connect 4 (Full-Stage 7×6 Gravity Board) ──────────────
(function registerConnect4Game() {
  let st = null;
  function myRole() { return isHostRoom ? 'H' : 'G'; }

  function initState() {
    st = {
      youScore: 0,
      peerScore: 0,
      round: 1,
      scoredRound: 0,
      turn: 'H',
      board: new Array(42).fill('') // 6 rows x 7 cols
    };
  }

  function checkWinner(b) {
    const dirs = [[0,1],[1,0],[1,1],[1,-1]];
    for (let r = 0; r < 6; r++) {
      for (let c = 0; c < 7; c++) {
        const v = b[r * 7 + c];
        if (!v) continue;
        for (let d = 0; d < dirs.length; d++) {
          const [dr, dc] = dirs[d];
          const line = [r * 7 + c];
          for (let k = 1; k < 4; k++) {
            const nr = r + dr * k, nc = c + dc * k;
            if (nr < 0 || nr >= 6 || nc < 0 || nc >= 7 || b[nr * 7 + nc] !== v) break;
            line.push(nr * 7 + nc);
          }
          if (line.length === 4) return { role: v, line: line };
        }
      }
    }
    if (b.every(x => x !== '')) return { role: 'draw', line: [] };
    return null;
  }

  registerArenaGame({
    id: 'connect4',
    icon: '🔴',
    title: 'Connect 4',
    tag: 'Quick Match',
    desc: 'Classic 7×6 gravity-drop duel. Connect 4 glowing discs horizontally, vertically, or diagonally!',
    init: initState,
    onPacket: function(pkt) {
      if (!st) initState();
      if (pkt.action === 'state' && Array.isArray(pkt.board) && pkt.board.length === 42) {
        st.board = pkt.board.map(x => (x === 'H' || x === 'G') ? x : '');
        st.turn = pkt.turn === 'G' ? 'G' : 'H';
        st.round = Number(pkt.round || st.round);
        const w = checkWinner(st.board);
        if (w && st.scoredRound !== st.round) {
          st.scoredRound = st.round;
          if (w.role === myRole()) { st.youScore++; playSoftChime('win'); }
          else if (w.role !== 'draw') st.peerScore++;
        } else if (!w && st.turn === myRole()) {
          playSoftChime('turn');
        }
      }
    },
    render: function(root) {
      if (!st) initState();
      const me = myRole();
      const win = checkWinner(st.board);

      const top = document.createElement('div');
      top.className = 'g-bar';
      const sc = document.createElement('span');
      sc.className = 'g-score-pill';
      sc.textContent = 'You ' + st.youScore + ' – ' + st.peerScore + ' Partner';
      const rem = document.createElement('button');
      rem.type = 'button'; rem.className = 'g-btn primary'; rem.textContent = '🔄 New Board';
      rem.onclick = function() {
        st.round++;
        st.board = new Array(42).fill('');
        st.turn = (st.round % 2 === 1) ? 'H' : 'G';
        sendGamePacket('connect4', { action: 'state', board: st.board, turn: st.turn, round: st.round });
        renderArenaView();
      };
      top.appendChild(sc);
      top.appendChild(rem);
      root.appendChild(top);

      const banner = document.createElement('div');
      banner.className = 'g-status-banner';
      if (win) {
        banner.textContent = win.role === 'draw' ? 'Draw! Board is full.' : (win.role === me ? '🏆 You connected 4!' : 'Partner connected 4!');
      } else {
        banner.textContent = st.turn === me
          ? ('Your turn (' + (me === 'H' ? 'Pink' : 'Gold') + ') — click any column to drop!')
          : ('Partner\'s turn...');
      }
      root.appendChild(banner);

      const grid = document.createElement('div');
      grid.className = 'c4-board';
      st.board.forEach(function(val, idx) {
        const col = idx % 7;
        const cell = document.createElement('button');
        cell.type = 'button';
        cell.className = 'c4-cell' + (val === 'H' ? ' p1' : (val === 'G' ? ' p2' : '')) + (win && win.line.includes(idx) ? ' win' : '');
        cell.onclick = function() {
          if (win || st.turn !== me) return;
          let targetRow = -1;
          for (let r = 5; r >= 0; r--) {
            if (st.board[r * 7 + col] === '') { targetRow = r; break; }
          }
          if (targetRow === -1) return;
          st.board[targetRow * 7 + col] = me;
          st.turn = me === 'H' ? 'G' : 'H';
          const w = checkWinner(st.board);
          if (w && st.scoredRound !== st.round) {
            st.scoredRound = st.round;
            if (w.role === me) { st.youScore++; playSoftChime('win'); sendReaction('🎉'); }
            else if (w.role !== 'draw') st.peerScore++;
          }
          sendGamePacket('connect4', { action: 'state', board: st.board, turn: st.turn, round: st.round });
          renderArenaView();
        };
        grid.appendChild(cell);
      });
      root.appendChild(grid);
    }
  });
})();

// ── Arena Game 4: 🟩 Wordle Duel (Pick Secret 5-Letter Word & Watch Live!) ───
(function registerWordleDuelGame() {
  const BANK = [
    'MOVIE','DRAMA','SCENE','ACTOR','MAGIC','HEART','SMILE','DREAM','PIZZA','SNACK',
    'NIGHT','STARS','MUSIC','DANCE','LAUGH','SWEET','COUCH','LIGHT','SOUND','FRAME',
    'STORY','COMIC','GHOST','ALIEN','ROBOT','SWORD','CROWN','FLAME','OCEAN','STORM',
    'RIVER','CLOUD','TRAIN','SPACE','PLANET'.slice(0,5),'PEARL','TIGER','PANDA','ANGEL','HONEY'
  ].filter(w => w.length === 5);

  const KB_ROWS = ['QWERTYUIOP','ASDFGHJKL','ENTERZXCVBNM⌫'];
  let st = null;

  function initState() {
    st = {
      role: 'idle', // 'idle' | 'setter' | 'guesser'
      secret: '',
      guesses: [], // [{word, marks}]
      cur: '',
      done: false,
      msg: 'Set a secret 5-letter word for your partner to crack in 6 tries!'
    };
  }

  function scoreGuess(guess, secret) {
    const marks = ['x','x','x','x','x'];
    const rem = secret.split('');
    for (let i = 0; i < 5; i++) {
      if (guess[i] === secret[i]) { marks[i] = 'g'; rem[i] = ''; }
    }
    for (let i = 0; i < 5; i++) {
      if (marks[i] === 'g') continue;
      const pos = rem.indexOf(guess[i]);
      if (pos !== -1) { marks[i] = 'y'; rem[pos] = ''; }
    }
    return marks;
  }

  function startSecretWord(raw) {
    const w = raw.trim().toUpperCase().replace(/[^A-Z]/g, '');
    if (w.length !== 5) {
      gameNotice('Wordle Duel requires an exact 5-letter word (A-Z).');
      return;
    }
    st.role = 'setter';
    st.secret = w;
    st.guesses = [];
    st.cur = '';
    st.done = false;
    st.msg = 'Secret word "' + w + '" sent! Watch your partner guess live below.';
    sendGamePacket('wordle', { action: 'new' });
    renderArenaView();
  }

  function submitCurrentGuess() {
    if (st.role !== 'guesser' || st.done || st.cur.length !== 5) return;
    const g = st.cur;
    st.cur = '';
    sendGamePacket('wordle', { action: 'guess', word: g });
    renderArenaView();
  }

  registerArenaGame({
    id: 'wordle',
    icon: '🟩',
    title: 'Wordle Duel',
    tag: 'Word Game',
    desc: 'Pick a secret 5-letter word (or roll random) and watch your partner crack it tile-by-tile!',
    init: initState,
    onPacket: function(pkt) {
      if (!st) initState();
      if (pkt.action === 'new') {
        st.role = 'guesser';
        st.secret = '';
        st.guesses = [];
        st.cur = '';
        st.done = false;
        st.msg = 'Partner set a secret 5-letter word! Use the keyboard below to guess.';
        playSoftChime('turn');
      } else if (pkt.action === 'guess' && st.role === 'setter' && !st.done) {
        const g = String(pkt.word || '').toUpperCase().replace(/[^A-Z]/g, '');
        if (g.length !== 5) return;
        const marks = scoreGuess(g, st.secret);
        st.guesses.push({ word: g, marks: marks });
        const won = g === st.secret;
        const lost = !won && st.guesses.length >= 6;
        if (won || lost) st.done = true;
        st.msg = won ? ('🎉 Partner cracked "' + st.secret + '" in ' + st.guesses.length + '/6!')
          : (lost ? ('Out of tries! Word was "' + st.secret + '".') : ('Partner guessed ' + g + ' (' + st.guesses.length + '/6)'));
        sendGamePacket('wordle', { action: 'eval', word: g, marks: marks, won: won, lost: lost, reveal: (won || lost) ? st.secret : '' });
        if (won) playSoftChime('win');
      } else if (pkt.action === 'eval' && st.role === 'guesser') {
        if (Array.isArray(pkt.marks) && pkt.marks.length === 5) {
          st.guesses.push({ word: String(pkt.word || ''), marks: pkt.marks });
        }
        if (pkt.won) {
          st.done = true;
          st.msg = '🏆 You cracked "' + String(pkt.reveal || '') + '" in ' + st.guesses.length + '/6!';
          playSoftChime('win');
          sendReaction('🎉');
        } else if (pkt.lost) {
          st.done = true;
          st.msg = 'Out of tries! The secret word was "' + String(pkt.reveal || '') + '".';
        } else {
          st.msg = 'Keep going! (' + (6 - st.guesses.length) + ' guesses left)';
        }
      }
    },
    render: function(root) {
      if (!st) initState();
      const top = document.createElement('div');
      top.className = 'g-bar';
      const wIn = document.createElement('input');
      wIn.className = 'g-input';
      wIn.style.width = '145px';
      wIn.maxLength = 5;
      wIn.placeholder = '5-letter word...';
      const setB = document.createElement('button');
      setB.type = 'button'; setB.className = 'g-btn primary'; setB.textContent = 'Set Secret Word';
      setB.onclick = function() { startSecretWord(wIn.value); };
      const rndB = document.createElement('button');
      rndB.type = 'button'; rndB.className = 'g-btn'; rndB.textContent = '🎲 Random Word';
      rndB.onclick = function() { startSecretWord(BANK[Math.floor(Math.random() * BANK.length)]); };
      top.appendChild(wIn);
      top.appendChild(setB);
      top.appendChild(rndB);
      root.appendChild(top);

      const banner = document.createElement('div');
      banner.className = 'g-status-banner';
      banner.textContent = st.msg;
      root.appendChild(banner);

      const grid = document.createElement('div');
      grid.className = 'wd-grid';
      const keyColor = {};
      for (let r = 0; r < 6; r++) {
        const rowEl = document.createElement('div');
        rowEl.className = 'wd-row';
        const gObj = st.guesses[r];
        for (let c = 0; c < 5; c++) {
          const tile = document.createElement('div');
          tile.className = 'wd-tile' + (gObj ? (' ' + gObj.marks[c]) : '');
          if (gObj) {
            const ch = gObj.word[c] || '';
            tile.textContent = ch;
            const prev = keyColor[ch];
            if (gObj.marks[c] === 'g' || (gObj.marks[c] === 'y' && prev !== 'g') || (!prev)) {
              keyColor[ch] = gObj.marks[c];
            }
          } else if (r === st.guesses.length && st.role === 'guesser') {
            tile.textContent = st.cur[c] || '';
          }
          rowEl.appendChild(tile);
        }
        grid.appendChild(rowEl);
      }
      root.appendChild(grid);

      if (st.role === 'guesser' && !st.done) {
        const kb = document.createElement('div');
        kb.className = 'wd-kb';
        [['Q','W','E','R','T','Y','U','I','O','P'],
         ['A','S','D','F','G','H','J','K','L'],
         ['ENTER','Z','X','C','V','B','N','M','⌫']].forEach(function(keys) {
          const rEl = document.createElement('div');
          rEl.className = 'wd-kb-row';
          keys.forEach(function(k) {
            const b = document.createElement('button');
            b.type = 'button';
            b.className = 'wd-key' + (k.length > 1 ? ' wide' : '') + (keyColor[k] ? (' ' + keyColor[k]) : '');
            b.textContent = k;
            b.onclick = function() {
              if (k === 'ENTER') { submitCurrentGuess(); return; }
              if (k === '⌫') { st.cur = st.cur.slice(0, -1); renderArenaView(); return; }
              if (st.cur.length < 5) { st.cur += k; renderArenaView(); }
            };
            rEl.appendChild(b);
          });
          kb.appendChild(rEl);
        });
        root.appendChild(kb);
      }
    }
  });
})();

// ── Arena Game 5: ♟️ Checkers (Full-Stage 8×8 Classic) ───────────────────────
(function registerCheckersGame() {
  let st = null;
  function mySide() { return isHostRoom ? 'h' : 'g'; }

  function initialBoard() {
    const b = new Array(64).fill('');
    for (let r = 0; r < 8; r++) {
      for (let c = 0; c < 8; c++) {
        if ((r + c) % 2 === 1) {
          if (r < 3) b[r * 8 + c] = 'g';
          else if (r > 4) b[r * 8 + c] = 'h';
        }
      }
    }
    return b;
  }

  function initState() {
    st = { board: initialBoard(), turn: 'h', sel: -1 };
  }

  function pieceOwner(p) { return p ? p.toLowerCase() : ''; }

  function legalMovesFrom(b, idx) {
    const p = b[idx];
    if (!p) return [];
    const owner = pieceOwner(p);
    const isKing = p === p.toUpperCase();
    const r = Math.floor(idx / 8), c = idx % 8;
    const dirs = isKing ? [[-1,-1],[-1,1],[1,-1],[1,1]] : (owner === 'h' ? [[-1,-1],[-1,1]] : [[1,-1],[1,1]]);
    const moves = [];
    dirs.forEach(function(d) {
      const nr = r + d[0], nc = c + d[1];
      if (nr >= 0 && nr < 8 && nc >= 0 && nc < 8) {
        const ni = nr * 8 + nc;
        if (!b[ni]) {
          moves.push({ to: ni, cap: -1 });
        } else if (pieceOwner(b[ni]) !== owner) {
          const jr = nr + d[0], jc = nc + d[1];
          if (jr >= 0 && jr < 8 && jc >= 0 && jc < 8 && !b[jr * 8 + jc]) {
            moves.push({ to: jr * 8 + jc, cap: ni });
          }
        }
      }
    });
    return moves;
  }

  registerArenaGame({
    id: 'checkers',
    icon: '♟️',
    title: 'Checkers',
    tag: 'Board Game',
    desc: 'Full 8×8 checkers board with move highlights, jump captures, and King crowns.',
    init: initState,
    onPacket: function(pkt) {
      if (!st) initState();
      if (pkt.action === 'state' && Array.isArray(pkt.board) && pkt.board.length === 64) {
        st.board = pkt.board.map(x => ['','h','H','g','G'].includes(x) ? x : '');
        st.turn = pkt.turn === 'g' ? 'g' : 'h';
        st.sel = -1;
        if (st.turn === mySide()) playSoftChime('turn');
      }
    },
    render: function(root) {
      if (!st) initState();
      const me = mySide();
      const hCnt = st.board.filter(x => pieceOwner(x) === 'h').length;
      const gCnt = st.board.filter(x => pieceOwner(x) === 'g').length;

      const top = document.createElement('div');
      top.className = 'g-bar';
      const sc = document.createElement('span');
      sc.className = 'g-score-pill';
      sc.textContent = 'Pink: ' + hCnt + ' · Purple: ' + gCnt;
      const rst = document.createElement('button');
      rst.type = 'button'; rst.className = 'g-btn primary'; rst.textContent = '🔄 New Game';
      rst.onclick = function() {
        initState();
        sendGamePacket('checkers', { action: 'state', board: st.board, turn: st.turn });
        renderArenaView();
      };
      top.appendChild(sc);
      top.appendChild(rst);
      root.appendChild(top);

      const banner = document.createElement('div');
      banner.className = 'g-status-banner';
      if (hCnt === 0 || gCnt === 0) {
        const won = (me === 'h' && gCnt === 0) || (me === 'g' && hCnt === 0);
        banner.textContent = won ? '🏆 You won Checkers!' : 'Partner won Checkers!';
      } else {
        banner.textContent = st.turn === me
          ? ('Your turn (' + (me === 'h' ? 'Pink' : 'Purple') + ') — tap a piece to move!')
          : ('Partner\'s turn...');
      }
      root.appendChild(banner);

      const valid = st.sel >= 0 ? legalMovesFrom(st.board, st.sel) : [];
      const boardEl = document.createElement('div');
      boardEl.className = 'chk-board';

      for (let viewIdx = 0; viewIdx < 64; viewIdx++) {
        // Flip board perspective for guest so your pieces are always at the bottom!
        const idx = me === 'h' ? viewIdx : (63 - viewIdx);
        const r = Math.floor(idx / 8), c = idx % 8;
        const p = st.board[idx];
        const moveHit = valid.find(m => m.to === idx);

        const sq = document.createElement('button');
        sq.type = 'button';
        sq.className = 'chk-sq ' + ((r + c) % 2 === 1 ? 'dark' : 'light') + (st.sel === idx ? ' sel' : '') + (moveHit ? ' hint' : '');
        if (p) {
          const pcEl = document.createElement('div');
          pcEl.className = 'chk-piece ' + (pieceOwner(p) === 'h' ? 'p1' : 'p2');
          pcEl.textContent = p === p.toUpperCase() ? '👑' : '';
          sq.appendChild(pcEl);
        }
        sq.onclick = function() {
          if (st.turn !== me || hCnt === 0 || gCnt === 0) return;
          if (moveHit) {
            let movedP = st.board[st.sel];
            st.board[st.sel] = '';
            if (moveHit.cap >= 0) st.board[moveHit.cap] = '';
            const destR = Math.floor(idx / 8);
            if (movedP === 'h' && destR === 0) movedP = 'H';
            if (movedP === 'g' && destR === 7) movedP = 'G';
            st.board[idx] = movedP;
            st.sel = -1;
            st.turn = me === 'h' ? 'g' : 'h';
            sendGamePacket('checkers', { action: 'state', board: st.board, turn: st.turn });
            renderArenaView();
          } else if (pieceOwner(p) === me) {
            st.sel = (st.sel === idx) ? -1 : idx;
            renderArenaView();
          }
        };
        boardEl.appendChild(sq);
      }
      root.appendChild(boardEl);
    }
  });
})();

// ── Arena Game 6: 🍿 Who Picks? (Blind RPS + Emoji Tic-Tac-Toe) ──────────────
(function registerWhoPicksArenaGame() {
  const RPS_META = {
    rock:     { emo: '🪨', name: 'Rock',     beats: 'scissors' },
    paper:    { emo: '📄', name: 'Paper',    beats: 'rock' },
    scissors: { emo: '✂️', name: 'Scissors', beats: 'paper' }
  };
  let st = null;
  function initState() {
    st = {
      mode: 'rps', youScore: 0, peerScore: 0, round: 1,
      myMove: '', peerLocked: false, peerMove: '', revealedSent: false, scoredRound: 0,
      tttBoard: ['','','','','','','','',''], tttTurn: 'H', tttRound: 1, tttScoredRound: 0
    };
  }
  function checkRpsOutcome() {
    if (!st.myMove || !st.peerMove || st.scoredRound === st.round) return;
    st.scoredRound = st.round;
    if (st.myMove === st.peerMove) return;
    if (RPS_META[st.myMove].beats === st.peerMove) { st.youScore++; playSoftChime('win'); }
    else st.peerScore++;
  }
  function checkTttWinner(b) {
    const lines = [[0,1,2],[3,4,5],[6,7,8],[0,3,6],[1,4,7],[2,5,8],[0,4,8],[2,4,6]];
    for (let i = 0; i < lines.length; i++) {
      const [a, c, d] = lines[i];
      if (b[a] && b[a] === b[c] && b[a] === b[d]) return { role: b[a], line: lines[i] };
    }
    return b.every(x => x !== '') ? { role: 'draw', line: [] } : null;
  }
  function myTttRole() { return isHostRoom ? 'H' : 'G'; }
  function roleEmoji(r) { return r === 'H' ? '🍿' : (r === 'G' ? '🎬' : ''); }

  registerArenaGame({
    id: 'whopicks',
    icon: '🍿',
    title: 'Who Picks?',
    tag: 'Movie Decider',
    desc: 'Blind-pick Rock-Paper-Scissors & Emoji Tic-Tac-Toe to settle who picks tonight\'s movie!',
    init: initState,
    onPacket: function(pkt) {
      if (!st) initState();
      if (pkt.sub === 'mode' && (pkt.mode === 'rps' || pkt.mode === 'ttt')) { st.mode = pkt.mode; return; }
      if (pkt.sub === 'rps') {
        if (pkt.action === 'next' && pkt.round > st.round) {
          st.round = pkt.round; st.myMove = ''; st.peerLocked = false; st.peerMove = ''; st.revealedSent = false;
        } else if (pkt.action === 'locked' && pkt.round === st.round) {
          st.peerLocked = true;
          if (st.myMove && !st.revealedSent) {
            st.revealedSent = true;
            sendGamePacket('whopicks', { sub: 'rps', action: 'reveal', round: st.round, move: st.myMove });
          }
        } else if (pkt.action === 'reveal' && pkt.round === st.round && RPS_META[pkt.move]) {
          st.peerLocked = true; st.peerMove = pkt.move;
          if (st.myMove && !st.revealedSent) {
            st.revealedSent = true;
            sendGamePacket('whopicks', { sub: 'rps', action: 'reveal', round: st.round, move: st.myMove });
          }
          checkRpsOutcome();
        } else if (pkt.action === 'reset') {
          st.youScore = 0; st.peerScore = 0; st.round = 1;
          st.myMove = ''; st.peerLocked = false; st.peerMove = ''; st.revealedSent = false; st.scoredRound = 0;
        }
      } else if (pkt.sub === 'ttt' && pkt.action === 'state' && Array.isArray(pkt.board) && pkt.board.length === 9) {
        st.mode = 'ttt';
        st.tttBoard = pkt.board.map(x => (x === 'H' || x === 'G') ? x : '');
        st.tttTurn = pkt.turn === 'G' ? 'G' : 'H';
        st.tttRound = Number(pkt.round || st.tttRound);
        const res = checkTttWinner(st.tttBoard);
        if (res && st.tttScoredRound !== st.tttRound) {
          st.tttScoredRound = st.tttRound;
          if (res.role === myTttRole()) { st.youScore++; playSoftChime('win'); }
          else if (res.role !== 'draw') st.peerScore++;
        } else if (!res && st.tttTurn === myTttRole()) {
          playSoftChime('turn');
        }
      }
    },
    render: function(root) {
      if (!st) initState();
      const top = document.createElement('div');
      top.className = 'g-bar';
      const subTabs = document.createElement('div');
      subTabs.className = 'draw-tools';
      [['rps','✊✋✌️ RPS'],['ttt','🍿🎬 Tic-Tac-Toe']].forEach(function(pair) {
        const b = document.createElement('button');
        b.type = 'button';
        b.className = 'g-btn' + (st.mode === pair[0] ? ' active' : '');
        b.textContent = pair[1];
        b.onclick = function() {
          st.mode = pair[0];
          sendGamePacket('whopicks', { sub: 'mode', mode: st.mode });
          renderArenaView();
        };
        subTabs.appendChild(b);
      });
      const sc = document.createElement('span');
      sc.className = 'g-score-pill';
      sc.textContent = 'You ' + st.youScore + ' – ' + st.peerScore + ' Partner';
      top.appendChild(subTabs);
      top.appendChild(sc);
      root.appendChild(top);

      if (st.mode === 'rps') {
        const status = document.createElement('div');
        status.className = 'g-status-banner';
        if (st.myMove && st.peerMove) {
          const m1 = RPS_META[st.myMove], m2 = RPS_META[st.peerMove];
          let v = "It's a tie!";
          if (m1.beats === st.peerMove) v = 'You win Round ' + st.round + '!';
          else if (m2.beats === st.myMove) v = 'Partner wins Round ' + st.round + '!';
          status.textContent = 'You ' + m1.emo + ' vs ' + m2.emo + ' Partner — ' + v;
        } else if (st.myMove) status.textContent = 'Locked ' + RPS_META[st.myMove].emo + ' — waiting for partner...';
        else if (st.peerLocked) status.textContent = 'Partner locked in! Pick yours to reveal:';
        else status.textContent = 'Round ' + st.round + ': Pick secretly!';
        root.appendChild(status);

        const grid = document.createElement('div');
        grid.className = 'rps-choices';
        ['rock','paper','scissors'].forEach(function(k) {
          const btn = document.createElement('button');
          btn.type = 'button';
          btn.className = 'rps-btn' + (st.myMove === k ? ' picked' : '');
          const emo = document.createElement('span'); emo.className = 'rps-emo'; emo.textContent = RPS_META[k].emo;
          const lbl = document.createElement('span'); lbl.textContent = RPS_META[k].name;
          btn.appendChild(emo); btn.appendChild(lbl);
          btn.onclick = function() {
            if (st.myMove) return;
            st.myMove = k;
            sendGamePacket('whopicks', { sub: 'rps', action: 'locked', round: st.round });
            if (st.peerLocked && !st.revealedSent) {
              st.revealedSent = true;
              sendGamePacket('whopicks', { sub: 'rps', action: 'reveal', round: st.round, move: st.myMove });
              checkRpsOutcome();
            }
            renderArenaView();
          };
          grid.appendChild(btn);
        });
        root.appendChild(grid);

        const acts = document.createElement('div');
        acts.className = 'g-chip-wrap';
        const nx = document.createElement('button'); nx.type = 'button'; nx.className = 'g-btn primary'; nx.textContent = 'Next Round';
        nx.onclick = function() {
          st.round++; st.myMove = ''; st.peerLocked = false; st.peerMove = ''; st.revealedSent = false;
          sendGamePacket('whopicks', { sub: 'rps', action: 'next', round: st.round });
          renderArenaView();
        };
        const rs = document.createElement('button'); rs.type = 'button'; rs.className = 'g-btn'; rs.textContent = 'Reset Score';
        rs.onclick = function() {
          st.youScore = 0; st.peerScore = 0; st.round = 1;
          st.myMove = ''; st.peerLocked = false; st.peerMove = ''; st.revealedSent = false; st.scoredRound = 0;
          sendGamePacket('whopicks', { sub: 'rps', action: 'reset' });
          renderArenaView();
        };
        acts.appendChild(nx); acts.appendChild(rs);
        root.appendChild(acts);
      } else {
        const myRole = myTttRole();
        const winInfo = checkTttWinner(st.tttBoard);
        const status = document.createElement('div');
        status.className = 'g-status-banner';
        if (winInfo) {
          status.textContent = winInfo.role === 'draw' ? 'Draw!' : (winInfo.role === myRole ? '🏆 You won!' : 'Partner won!');
        } else {
          status.textContent = st.tttTurn === myRole ? ('Your turn (' + roleEmoji(myRole) + ')') : ('Partner\'s turn...');
        }
        root.appendChild(status);

        const bEl = document.createElement('div');
        bEl.className = 'ttt-grid';
        st.tttBoard.forEach(function(cell, idx) {
          const b = document.createElement('button');
          b.type = 'button';
          b.className = 'ttt-cell' + (winInfo && winInfo.line.includes(idx) ? ' win' : '');
          b.textContent = roleEmoji(cell);
          b.onclick = function() {
            if (winInfo || st.tttBoard[idx] !== '' || st.tttTurn !== myRole) return;
            st.tttBoard[idx] = myRole;
            st.tttTurn = myRole === 'H' ? 'G' : 'H';
            const res = checkTttWinner(st.tttBoard);
            if (res && st.tttScoredRound !== st.tttRound) {
              st.tttScoredRound = st.tttRound;
              if (res.role === myRole) { st.youScore++; playSoftChime('win'); }
              else if (res.role !== 'draw') st.peerScore++;
            }
            sendGamePacket('whopicks', { sub: 'ttt', action: 'state', board: st.tttBoard, turn: st.tttTurn, round: st.tttRound });
            renderArenaView();
          };
          bEl.appendChild(b);
        });
        root.appendChild(bEl);

        const acts = document.createElement('div');
        acts.className = 'g-chip-wrap';
        const rem = document.createElement('button'); rem.type = 'button'; rem.className = 'g-btn primary'; rem.textContent = 'New Board';
        rem.onclick = function() {
          st.tttRound++; st.tttBoard = ['','','','','','','','','']; st.tttTurn = (st.tttRound % 2 === 1) ? 'H' : 'G';
          sendGamePacket('whopicks', { sub: 'ttt', action: 'state', board: st.tttBoard, turn: st.tttTurn, round: st.tttRound });
          renderArenaView();
        };
        acts.appendChild(rem);
        root.appendChild(acts);
      }
    }
  });
})();

// ── Arena Game 7: 💕 Date Prompts & 🎬 Scene Prediction Bets ──────────────────
(function registerDateCardsAndBetsGame() {
  const DECKS = {
    movie: { label: '🍿 Movie', cards: [
      'Which movie world would you move into together for a year?',
      'What is your ultimate guilty-pleasure comfort movie?',
      'If our story had a movie soundtrack, what song plays over the credits?',
      'Which movie character reminds you most of your partner (in the best way)?',
      'What movie plot twist caught you completely off guard the first time?',
      'If we co-starred in a heist, rom-com, or sci-fi thriller, which do we pick?'
    ]},
    couples: { label: '💕 Date', cards: [
      'What is a tiny everyday moment together that you always look forward to?',
      'If we could teleport anywhere for dinner right after this, where are we going?',
      'What was your very first impression of me vs. what surprised you later?',
      'What is a dream trip or weekend adventure we should plan next?',
      'What is your favorite inside joke or memory of ours so far?',
      'If we had a completely free Sunday with zero obligations, describe the ideal day.'
    ]},
    wyr: { label: '🤔 WYR', cards: [
      'Would you rather pause a movie to debate a plot hole, or save it all for the end?',
      'Would you rather survive a zombie movie together or a stranded-on-an-island movie?',
      'Would you rather have a private rooftop cinema or a cozy cabin home-theater?',
      'Would you rather star in a Studio Ghibli world or a Pixar world?'
    ]}
  };
  const TEMPLATES = [
    { q: 'Plot twist in the next 5 mins?', a: 'Yes, twist!', b: 'No twist yet' },
    { q: 'Do they make it out of this scene?', a: 'Safe!', b: 'Trouble!' },
    { q: 'What happens next?', a: 'Action / Chaos', b: 'Emotional moment' }
  ];

  let st = null;
  function initState() {
    st = {
      sub: 'prompts', cat: 'movie',
      text: 'Click "Draw Synced Card" — both screens flip to the same question!',
      drawnBy: '',
      youPts: 0, peerPts: 0, betId: 0, question: '', optA: '', optB: '',
      myPick: '', peerLocked: false, peerPick: '', revealSent: false, outcome: '', scoredId: 0, creating: false
    };
  }

  registerArenaGame({
    id: 'datecards',
    icon: '💕',
    title: 'Date Prompts & Bets',
    tag: 'Couple Cards',
    desc: 'Synced conversation cards (Movie / Date / Would You Rather) + Scene Prediction Wagers.',
    init: initState,
    onPacket: function(pkt) {
      if (!st) initState();
      if (pkt.action === 'draw' && typeof pkt.text === 'string') {
        st.sub = 'prompts';
        if (DECKS[pkt.cat]) st.cat = pkt.cat;
        st.text = pkt.text.slice(0, 240);
        st.drawnBy = 'Partner drew';
        playSoftChime('turn');
      } else if (pkt.action === 'new' && pkt.betId) {
        st.sub = 'bets';
        st.betId = Number(pkt.betId);
        st.question = String(pkt.q || '').slice(0, 120);
        st.optA = String(pkt.a || 'Yes').slice(0, 48);
        st.optB = String(pkt.b || 'No').slice(0, 48);
        st.myPick = ''; st.peerLocked = false; st.peerPick = ''; st.revealSent = false; st.outcome = ''; st.creating = false;
        playSoftChime('turn');
      } else if (pkt.action === 'locked' && pkt.betId === st.betId) {
        st.peerLocked = true;
        if (st.myPick && !st.revealSent) {
          st.revealSent = true;
          sendGamePacket('datecards', { action: 'reveal', betId: st.betId, pick: st.myPick });
        }
      } else if (pkt.action === 'reveal' && pkt.betId === st.betId && (pkt.pick === 'A' || pkt.pick === 'B')) {
        st.peerLocked = true; st.peerPick = pkt.pick;
        if (st.myPick && !st.revealSent) {
          st.revealSent = true;
          sendGamePacket('datecards', { action: 'reveal', betId: st.betId, pick: st.myPick });
        }
      } else if (pkt.action === 'resolve' && pkt.betId === st.betId && (pkt.outcome === 'A' || pkt.outcome === 'B')) {
        st.outcome = pkt.outcome;
        if (st.scoredId !== st.betId) {
          st.scoredId = st.betId;
          if (st.myPick === st.outcome) { st.youPts++; playSoftChime('win'); }
          if (st.peerPick === st.outcome) st.peerPts++;
        }
      }
    },
    render: function(root) {
      if (!st) initState();
      const top = document.createElement('div');
      top.className = 'g-bar';
      const sw = document.createElement('div');
      sw.className = 'draw-tools';
      [['prompts','💕 Prompt Deck'],['bets','🎬 Scene Bets']].forEach(function(p) {
        const b = document.createElement('button');
        b.type = 'button';
        b.className = 'g-btn' + (st.sub === p[0] ? ' active' : '');
        b.textContent = p[1];
        b.onclick = function() { st.sub = p[0]; renderArenaView(); };
        sw.appendChild(b);
      });
      top.appendChild(sw);
      const sc = document.createElement('span');
      sc.className = 'g-score-pill';
      sc.textContent = st.sub === 'bets' ? ('Oracle: You ' + st.youPts + ' – ' + st.peerPts + ' Partner') : (st.drawnBy || 'Synced Deck');
      top.appendChild(sc);
      root.appendChild(top);

      if (st.sub === 'prompts') {
        const cats = document.createElement('div');
        cats.className = 'g-chip-wrap';
        Object.keys(DECKS).forEach(function(k) {
          const b = document.createElement('button');
          b.type = 'button';
          b.className = 'g-btn' + (st.cat === k ? ' active' : '');
          b.textContent = DECKS[k].label;
          b.onclick = function() { st.cat = k; renderArenaView(); };
          cats.appendChild(b);
        });
        root.appendChild(cats);

        const card = document.createElement('div');
        card.className = 'prompt-card';
        card.textContent = st.text;
        root.appendChild(card);

        const draw = document.createElement('button');
        draw.type = 'button'; draw.className = 'g-btn primary'; draw.textContent = '✨ Draw Synced Card';
        draw.onclick = function() {
          const arr = DECKS[st.cat].cards;
          let pick = arr[Math.floor(Math.random() * arr.length)];
          if (arr.length > 1 && pick === st.text) pick = arr[(arr.indexOf(pick) + 1) % arr.length];
          st.text = pick; st.drawnBy = 'You drew';
          sendGamePacket('datecards', { action: 'draw', cat: st.cat, text: pick });
          renderArenaView();
        };
        root.appendChild(draw);
      } else {
        const chips = document.createElement('div');
        chips.className = 'g-chip-wrap';
        TEMPLATES.forEach(function(tpl, idx) {
          const c = document.createElement('button');
          c.type = 'button'; c.className = 'g-btn';
          c.textContent = idx === 0 ? '⚡ Twist in 5m?' : (idx === 1 ? '🛡️ Survive scene?' : '🎭 Next vibe?');
          c.onclick = function() {
            const id = Date.now();
            st.betId = id; st.question = tpl.q; st.optA = tpl.a; st.optB = tpl.b;
            st.myPick = ''; st.peerLocked = false; st.peerPick = ''; st.revealSent = false; st.outcome = ''; st.creating = false;
            sendGamePacket('datecards', { action: 'new', betId: id, q: tpl.q, a: tpl.a, b: tpl.b });
            renderArenaView();
          };
          chips.appendChild(c);
        });
        const cust = document.createElement('button');
        cust.type = 'button'; cust.className = 'g-btn primary'; cust.textContent = '+ Custom Bet';
        cust.onclick = function() { st.creating = !st.creating; renderArenaView(); };
        chips.appendChild(cust);
        root.appendChild(chips);

        if (st.creating) {
          const qIn = document.createElement('input'); qIn.className = 'g-input'; qIn.placeholder = 'Prediction question...'; qIn.maxLength = 120;
          const row = document.createElement('div'); row.className = 'bet-options';
          const aIn = document.createElement('input'); aIn.className = 'g-input'; aIn.placeholder = 'Option A'; aIn.maxLength = 40;
          const bIn = document.createElement('input'); bIn.className = 'g-input'; bIn.placeholder = 'Option B'; bIn.maxLength = 40;
          row.appendChild(aIn); row.appendChild(bIn);
          const go = document.createElement('button'); go.type = 'button'; go.className = 'g-btn primary'; go.textContent = 'Start Synced Bet';
          go.onclick = function() {
            const q = qIn.value.trim();
            if (!q) return;
            const id = Date.now(), a = aIn.value.trim() || 'Yes', b = bIn.value.trim() || 'No';
            st.betId = id; st.question = q; st.optA = a; st.optB = b;
            st.myPick = ''; st.peerLocked = false; st.peerPick = ''; st.revealSent = false; st.outcome = ''; st.creating = false;
            sendGamePacket('datecards', { action: 'new', betId: id, q: q, a: a, b: b });
            renderArenaView();
          };
          root.appendChild(qIn); root.appendChild(row); root.appendChild(go);
          return;
        }
        if (!st.betId) {
          const b = document.createElement('div'); b.className = 'g-status-banner';
          b.textContent = 'Pick a quick prediction above (or + Custom Bet) to wager on the next scene!';
          root.appendChild(b); return;
        }
        const qBox = document.createElement('div'); qBox.className = 'g-status-banner'; qBox.textContent = st.question;
        root.appendChild(qBox);
        const opts = document.createElement('div'); opts.className = 'bet-options';
        [['A', st.optA], ['B', st.optB]].forEach(function(pair) {
          const code = pair[0];
          const btn = document.createElement('button');
          btn.type = 'button';
          btn.className = 'bet-opt-btn' + (st.myPick === code ? ' picked' : '');
          let lbl = pair[1];
          if (st.myPick && st.peerPick) {
            const tags = [];
            if (st.myPick === code) tags.push('You');
            if (st.peerPick === code) tags.push('Partner');
            if (tags.length) lbl += ' (' + tags.join(' & ') + ')';
          }
          btn.textContent = lbl;
          btn.onclick = function() {
            if (st.myPick || st.outcome) return;
            st.myPick = code;
            sendGamePacket('datecards', { action: 'locked', betId: st.betId });
            if (st.peerLocked && !st.revealSent) {
              st.revealSent = true;
              sendGamePacket('datecards', { action: 'reveal', betId: st.betId, pick: st.myPick });
            }
            renderArenaView();
          };
          opts.appendChild(btn);
        });
        root.appendChild(opts);

        if ((st.myPick || st.peerPick) && !st.outcome) {
          const res = document.createElement('div'); res.className = 'bet-options';
          [['A', '✅ ' + st.optA + ' happened'], ['B', '✅ ' + st.optB + ' happened']].forEach(function(pair) {
            const b = document.createElement('button'); b.type = 'button'; b.className = 'g-btn'; b.textContent = pair[1];
            b.onclick = function() {
              st.outcome = pair[0];
              if (st.scoredId !== st.betId) {
                st.scoredId = st.betId;
                if (st.myPick === st.outcome) { st.youPts++; playSoftChime('win'); }
                if (st.peerPick === st.outcome) st.peerPts++;
              }
              sendGamePacket('datecards', { action: 'resolve', betId: st.betId, outcome: pair[0] });
              renderArenaView();
            };
            res.appendChild(b);
          });
          root.appendChild(res);
        }
      }
    }
  });
})();

// ── 4-Layer Anti-Echo Pipeline + Decoupled Audio/Video WebRTC Engine ─────────

function toggleAntiEcho() {
  antiEchoEnabled = !antiEchoEnabled;
  const btn = document.getElementById('antiEchoBtn');
  btn.textContent = 'Anti-Echo: ' + (antiEchoEnabled ? 'ON' : 'OFF');
  btn.classList.toggle('on', antiEchoEnabled);
  if (micWanted) queueMediaUpdate();
}

function toggleAutoDuck() {
  autoDuckEnabled = !autoDuckEnabled;
  const btn = document.getElementById('autoDuckBtn');
  btn.textContent = 'Auto-Duck: ' + (autoDuckEnabled ? 'ON' : 'OFF');
  btn.classList.toggle('on', autoDuckEnabled);
  if (!autoDuckEnabled && isCurrentlyDucked) {
    isCurrentlyDucked = false;
    if (window.go_setVlcDuck) window.go_setVlcDuck(false);
  }
}

function togglePTT() {
  pttEnabled = !pttEnabled;
  pttPressed = false;
  const btn = document.getElementById('pttBtn');
  btn.textContent = 'PTT (V): ' + (pttEnabled ? 'ON' : 'OFF');
  btn.classList.toggle('on', pttEnabled);
  syncPttHoldButton();
  refreshSelfTileLabel();
}

function setPttActive(active) {
  if (!pttEnabled || !micWanted) return;
  pttPressed = !!active;
  const holdBtn = document.getElementById('pttHoldBtn');
  if (holdBtn) holdBtn.classList.toggle('talking', pttPressed);
}

function syncPttHoldButton() {
  const holdBtn = document.getElementById('pttHoldBtn');
  if (holdBtn) {
    holdBtn.classList.toggle('visible', pttEnabled && micWanted);
    holdBtn.classList.toggle('talking', pttPressed);
  }
}

const pttHoldEl = document.getElementById('pttHoldBtn');
pttHoldEl.addEventListener('pointerdown', function(e) { e.preventDefault(); setPttActive(true); });
pttHoldEl.addEventListener('pointerup', function() { setPttActive(false); });
pttHoldEl.addEventListener('pointerleave', function() { setPttActive(false); });

function ensureAudioContext() {
  const Ctx = window.AudioContext || window.webkitAudioContext;
  if (!Ctx) return null;
  if (!audioCtx) audioCtx = new Ctx();
  if (audioCtx.state === 'suspended') audioCtx.resume().catch(function() {});
  return audioCtx;
}

function computeRMS(analyser) {
  if (!analyser) return 0;
  const buf = new Float32Array(analyser.fftSize);
  analyser.getFloatTimeDomainData(buf);
  let sum = 0;
  for (let i = 0; i < buf.length; i++) sum += buf[i] * buf[i];
  return Math.sqrt(sum / buf.length);
}

function buildMicDSPTrack(micTrack) {
  teardownMicDSPOnly();
  const ctx = ensureAudioContext();
  if (!ctx) {
    startAudioMeterLoop();
    return micTrack;
  }

  const micOnlyStream = new MediaStream([micTrack]);
  micSourceNode = ctx.createMediaStreamSource(micOnlyStream);

  const hp = ctx.createBiquadFilter();
  hp.type = 'highpass';
  hp.frequency.value = antiEchoEnabled ? 95 : 40;

  const lp = ctx.createBiquadFilter();
  lp.type = 'lowpass';
  lp.frequency.value = 7200;

  micAnalyser = ctx.createAnalyser();
  micAnalyser.fftSize = 512;

  micGateNode = ctx.createGain();
  micGateNode.gain.value = pttEnabled ? 0.0 : (antiEchoEnabled ? 0.0 : 1.0);

  const dest = ctx.createMediaStreamDestination();
  micSourceNode.connect(hp);
  hp.connect(lp);
  lp.connect(micAnalyser);
  micAnalyser.connect(micGateNode);
  micGateNode.connect(dest);

  startAudioMeterLoop();
  const outTracks = dest.stream.getAudioTracks();
  return outTracks.length > 0 ? outTracks[0] : micTrack;
}

function attachRemoteAudioAnalyser(stream) {
  if (!stream || stream.getAudioTracks().length === 0) {
    remoteAnalyser = null;
    remoteSourceStreamId = '';
    startAudioMeterLoop();
    return;
  }
  if (remoteSourceStreamId === stream.id && remoteAnalyser) {
    startAudioMeterLoop();
    return;
  }
  const ctx = ensureAudioContext();
  if (!ctx) { startAudioMeterLoop(); return; }
  try {
    const audioOnly = new MediaStream([stream.getAudioTracks()[0]]);
    const src = ctx.createMediaStreamSource(audioOnly);
    remoteAnalyser = ctx.createAnalyser();
    remoteAnalyser.fftSize = 512;
    const silentSink = ctx.createGain();
    silentSink.gain.value = 0.0;
    src.connect(remoteAnalyser);
    remoteAnalyser.connect(silentSink);
    silentSink.connect(ctx.destination);
    remoteSourceStreamId = stream.id;
  } catch (_) {}
  startAudioMeterLoop();
}

function readWebRtcRemoteAudioLevel() {
  if (!pc || !pc.getReceivers) return 0;
  let maxLvl = 0;
  const receivers = pc.getReceivers();
  for (let i = 0; i < receivers.length; i++) {
    const r = receivers[i];
    if (!r.track || r.track.kind !== 'audio' || !r.getSynchronizationSources) continue;
    const srcs = r.getSynchronizationSources();
    for (let j = 0; j < srcs.length; j++) {
      if (typeof srcs[j].audioLevel === 'number' && srcs[j].audioLevel > maxLvl) {
        maxLvl = srcs[j].audioLevel;
      }
    }
  }
  return maxLvl;
}

function startAudioMeterLoop() {
  if (audioMeterTimer) return;
  audioMeterTimer = setInterval(function() {
    const now = Date.now();

    let partnerSpeaking = false;
    if (remoteHasAudio && !partnerAudioMuted && userPartnerVolPct > 0) {
      const rtpLvl = readWebRtcRemoteAudioLevel();
      const rRms = remoteAnalyser ? computeRMS(remoteAnalyser) : 0;
      if (rtpLvl > 0.015 || rRms > 0.014) remoteVoiceHoldUntil = now + 300;
      partnerSpeaking = now < remoteVoiceHoldUntil;
    }
    document.getElementById('partnerTile').classList.toggle('speaking', partnerSpeaking);

    let localSpeaking = false;
    const meterEl = document.getElementById('micMeterFill');
    if (micWanted && micAnalyser && micGateNode && audioCtx) {
      const lRms = computeRMS(micAnalyser);
      if (meterEl) {
        meterEl.style.width = Math.min(100, Math.round((lRms / 0.06) * 100)) + '%';
      }
      const baseThresh = micGateThreshold;
      const effThresh = (antiEchoEnabled && partnerSpeaking) ? (baseThresh * 2.25) : baseThresh;

      if (pttEnabled) {
        localSpeaking = pttPressed;
      } else if (antiEchoEnabled) {
        if (lRms > effThresh) localVoiceHoldUntil = now + 340;
        localSpeaking = now < localVoiceHoldUntil;
      } else {
        localSpeaking = lRms > 0.012;
      }

      const targetGain = pttEnabled ? (pttPressed ? 1.0 : 0.0) : (antiEchoEnabled ? (localSpeaking ? 1.0 : 0.0) : 1.0);
      micGateNode.gain.setTargetAtTime(targetGain, audioCtx.currentTime, targetGain > 0.5 ? 0.015 : 0.045);

      const gateOpenNow = targetGain > 0.5 && localSpeaking;
      if (gateOpenNow !== gateCurrentlyOpen) {
        gateCurrentlyOpen = gateOpenNow;
        document.getElementById('gateDot').classList.toggle('open', gateOpenNow);
        document.getElementById('selfTile').classList.toggle('speaking', gateOpenNow);
      }
    } else {
      if (meterEl) meterEl.style.width = '0%';
      if (gateCurrentlyOpen) {
        gateCurrentlyOpen = false;
        document.getElementById('gateDot').classList.remove('open');
        document.getElementById('selfTile').classList.remove('speaking');
      }
    }

    if (autoDuckEnabled && (localSpeaking || partnerSpeaking)) {
      duckReleaseUntil = now + 850;
    }
    const wantDuck = autoDuckEnabled && (now < duckReleaseUntil);
    if (wantDuck !== isCurrentlyDucked) {
      isCurrentlyDucked = wantDuck;
      if (window.go_setVlcDuck) window.go_setVlcDuck(wantDuck);
    }
  }, 45);
}

function teardownMicDSPOnly() {
  if (micSourceNode) { try { micSourceNode.disconnect(); } catch (_) {} micSourceNode = null; }
  if (micGateNode) { try { micGateNode.disconnect(); } catch (_) {} micGateNode = null; }
  if (processedMicTrack && processedMicTrack !== rawMicTrack) {
    try { processedMicTrack.stop(); } catch (_) {}
  }
  processedMicTrack = null;
  micAnalyser = null;
  gateCurrentlyOpen = false;
  document.getElementById('gateDot').classList.remove('open');
  document.getElementById('selfTile').classList.remove('speaking');
}

function refreshSelfTileLabel() {
  const lbl = document.getElementById('selfLabelTxt');
  const sub = document.getElementById('selfTileSub');
  const selfAv = document.getElementById('selfAvatar');
  const hasLiveCam = camWanted && !!rawCamTrack && rawCamTrack.readyState === 'live';
  selfAv.classList.toggle('hidden', hasLiveCam);

  if (!camWanted && !micWanted) {
    lbl.textContent = 'You (Muted)'; sub.textContent = 'Cam & Mic off';
  } else if (micWanted && pttEnabled) {
    lbl.textContent = 'You (Hold V)'; sub.textContent = hasLiveCam ? '' : 'PTT ready';
  } else if (micWanted && antiEchoEnabled) {
    lbl.textContent = 'You (Anti-Echo)'; sub.textContent = hasLiveCam ? '' : 'Voice Gate on';
  } else if (micWanted) {
    lbl.textContent = 'You (Mic Live)'; sub.textContent = hasLiveCam ? '' : 'Mic active';
  } else {
    lbl.textContent = 'You (Cam On)'; sub.textContent = '';
  }
}

function getActiveOutboundVideoTrack() {
  if (shareTrack && shareTrack.readyState === 'live') return shareTrack;
  if (camWanted && rawCamTrack && rawCamTrack.readyState === 'live') return rawCamTrack;
  return null;
}
function updateLocalPreviewVideo() {
  const lv = document.getElementById('localVideo');
  const activeVid = getActiveOutboundVideoTrack();
  if (activeVid) {
    if (!lv.srcObject || lv.srcObject.getVideoTracks()[0] !== activeVid) lv.srcObject = new MediaStream([activeVid]);
    lv.classList.toggle('mirror', !shareMode);
    lv.classList.add('show');
    lv.play().catch(function() {});
  } else if (lv) { lv.srcObject = null; lv.classList.remove('show'); }
}
function updateCamUI(badgeText, badgeKind, partnerSubText) {
  const badge = document.getElementById('camBadge');
  badge.textContent = badgeText + (badgeKind === 'live' && callSafetyEmojis ? (' ' + callSafetyEmojis) : '');
  badge.className = 'tile-badge-top' + (badgeKind ? ' ' + badgeKind : '');
  const camBtn = document.getElementById('camToggleBtn'); camBtn.textContent = camWanted ? 'Cam On' : 'Cam Off'; camBtn.classList.toggle('on', camWanted);
  const micBtn = document.getElementById('micToggleBtn'); micBtn.textContent = micWanted ? 'Mic On' : 'Mic Off'; micBtn.classList.toggle('on', micWanted);
  const shBtn = document.getElementById('shareToggleBtn');
  if (shBtn) { shBtn.textContent = shareMode ? '⏹ Stop' : '🖥️ Share'; shBtn.classList.toggle('sharing', !!shareMode); }
  if (partnerSubText !== undefined) document.getElementById('partnerTileSub').textContent = partnerSubText;
  syncPttHoldButton();
  refreshSelfTileLabel();
}
function sendRtcPayload(obj) { if (window.go_sendRTC) window.go_sendRTC(JSON.stringify(obj)); }
function broadcastLocalMediaState() {
  const hasVid = !!getActiveOutboundVideoTrack();
  const hasMic = !!(micWanted && processedMicTrack && processedMicTrack.readyState === 'live' && currentQualityKey() !== 'lite');
  if (!hasVid && !hasMic) sendRtcPayload({ type: 'media_off' });
  else sendRtcPayload({ type: 'media_state', cam: hasVid, mic: hasMic, sharing: !!shareMode });
}
function isPolitePeer() { return (mySid && peerSid && mySid !== peerSid) ? (mySid < peerSid) : !isHostRoom; }
function currentQualityKey() { return document.getElementById('camQuality').value || 'auto'; }
function effectiveVideoPresetKey() {
  let k = currentQualityKey();
  if (k === 'lite') return 'lite';
  if (k === 'auto') k = '540p';
  if (remoteRequestedTxCap && QUALITY_PRESETS[remoteRequestedTxCap]) {
    const cr = QUALITY_RANK.indexOf(k), rr = QUALITY_RANK.indexOf(remoteRequestedTxCap);
    if (cr !== -1 && rr !== -1 && rr < cr) k = remoteRequestedTxCap;
  }
  return k;
}
function toggleCam() { camWanted = !camWanted; queueMediaUpdate(); }
function toggleMic() { micWanted = !micWanted; if (micWanted) ensureAudioContext(); queueMediaUpdate(); }
function onQualityChange() { if (camWanted || micWanted || shareMode) queueMediaUpdate(); }
function queueMediaUpdate() { mediaOpQueue = mediaOpQueue.then(applyDesiredMediaState).catch(function() {}); }

function openShareModal() {
  if (shareMode) { stopScreenShare(); return; }
  document.getElementById('shareModal').classList.add('open');
  requestAnimationFrame(reportVlcViewport);
}
function toggleShareModal(open) {
  document.getElementById('shareModal').classList.toggle('open', !!open);
  requestAnimationFrame(reportVlcViewport);
}
async function startOsScreenShare() {
  toggleShareModal(false);
  if (!navigator.mediaDevices || typeof navigator.mediaDevices.getDisplayMedia !== 'function') {
    chatNotice('OS screen capture unavailable — try Video Clip / Slide Stream.');
    return;
  }
  try {
    const s = await navigator.mediaDevices.getDisplayMedia({ video: { width: { ideal: 1920 }, height: { ideal: 1080 }, frameRate: { ideal: 24, max: 30 } }, audio: false });
    const tr = s.getVideoTracks()[0];
    if (!tr) return;
    stopScreenShareInternal();
    shareTrack = tr; shareMode = 'os';
    try { shareTrack.contentHint = 'detail'; } catch (_) {}
    shareTrack.onended = function() { stopScreenShare(); };
    document.getElementById('shareBannerTxt').textContent = '🔴 Sharing Screen — Enable Do Not Disturb to hide notifications';
    document.getElementById('shareBanner').classList.add('show');
    requestAnimationFrame(reportVlcViewport);
    queueMediaUpdate();
  } catch (_) { chatNotice('Screen share cancelled.'); }
}
function triggerClipSlideShare() { toggleShareModal(false); document.getElementById('clipSlideInput').click(); }
function startClipOrSlideShare(file) {
  stopScreenShareInternal();
  const cv = document.getElementById('clipShareCanvas'), ctx = cv.getContext('2d');
  if (typeof cv.captureStream !== 'function') { chatNotice('Canvas capture unsupported.'); return; }
  clipShareObjUrl = URL.createObjectURL(file);
  if (file.type.startsWith('image/')) {
    const img = new Image();
    img.onload = function() {
      cv.width = Math.min(1280, img.naturalWidth || 960); cv.height = Math.min(720, img.naturalHeight || 540);
      shareMode = 'clip';
      function loop() { if (shareMode !== 'clip') return; ctx.drawImage(img, 0, 0, cv.width, cv.height); clipShareRaf = setTimeout(loop, 200); }
      loop();
      shareTrack = cv.captureStream(10).getVideoTracks()[0] || null;
      if (shareTrack) {
        try { shareTrack.contentHint = 'detail'; } catch (_) {}
        document.getElementById('shareBannerTxt').textContent = '🔴 Sharing Slide: ' + file.name;
        document.getElementById('shareBanner').classList.add('show');
        requestAnimationFrame(reportVlcViewport);
        queueMediaUpdate();
      }
    };
    img.src = clipShareObjUrl;
  } else {
    const vid = document.getElementById('clipShareSource');
    vid.src = clipShareObjUrl;
    vid.onloadedmetadata = function() {
      cv.width = Math.min(960, vid.videoWidth || 960); cv.height = Math.min(540, vid.videoHeight || 540);
      vid.play().catch(function() {});
      shareMode = 'clip';
      function loop() { if (shareMode !== 'clip') return; if (vid.readyState >= 2) ctx.drawImage(vid, 0, 0, cv.width, cv.height); clipShareRaf = setTimeout(loop, 66); }
      loop();
      shareTrack = cv.captureStream(15).getVideoTracks()[0] || null;
      if (shareTrack) {
        document.getElementById('shareBannerTxt').textContent = '🔴 Streaming Clip: ' + file.name;
        document.getElementById('shareBanner').classList.add('show');
        requestAnimationFrame(reportVlcViewport);
        queueMediaUpdate();
      }
    };
  }
}
function startRearCamShare() {
  toggleShareModal(false); stopScreenShareInternal();
  shareMode = 'rear'; camWanted = true;
  document.getElementById('shareBannerTxt').textContent = '🔴 Sharing Un-Mirrored Camera';
  document.getElementById('shareBanner').classList.add('show');
  requestAnimationFrame(reportVlcViewport);
  queueMediaUpdate();
}
function stopScreenShareInternal() {
  if (clipShareRaf) { clearTimeout(clipShareRaf); clipShareRaf = 0; }
  const vid = document.getElementById('clipShareSource');
  if (vid) { try { vid.pause(); vid.removeAttribute('src'); } catch (_) {} }
  if (clipShareObjUrl) { try { URL.revokeObjectURL(clipShareObjUrl); } catch (_) {} clipShareObjUrl = ''; }
  if (shareTrack) {
    outboundStream.getVideoTracks().forEach(t => { if (t === shareTrack) outboundStream.removeTrack(t); });
    try { shareTrack.stop(); } catch (_) {}
    shareTrack = null;
  }
  shareMode = '';
  document.getElementById('shareBanner').classList.remove('show');
  requestAnimationFrame(reportVlcViewport);
}
function stopScreenShare() { stopScreenShareInternal(); queueMediaUpdate(); }
function stopCamHardwareOnly() {
  if (rawCamTrack) {
    outboundStream.getVideoTracks().forEach(t => { if (t === rawCamTrack) outboundStream.removeTrack(t); });
    try { rawCamTrack.stop(); } catch (_) {}
    rawCamTrack = null;
  }
  activeCamQuality = ''; activeCamDeviceUsed = '';
}
function stopMicHardwareOnly() {
  outboundStream.getAudioTracks().forEach(t => outboundStream.removeTrack(t));
  teardownMicDSPOnly();
  if (rawMicTrack) { try { rawMicTrack.stop(); } catch (_) {} rawMicTrack = null; }
  activeMicAntiEcho = null; activeMicDeviceUsed = '';
}

async function applyDesiredMediaState() {
  const qKey = currentQualityKey();
  const effKey = effectiveVideoPresetKey();
  const preset = QUALITY_PRESETS[effKey] || QUALITY_PRESETS['480p'];
  if (qKey === 'lite' && micWanted) {
    micWanted = false;
    chatNotice('Lite Relay mode is silent video. Switch quality to 144p–1080p for voice.');
  }
  if (!camWanted && !micWanted && !shareMode) {
    stopLiteRelayTx(); stopFallbackWatchdog(); stopCamHardwareOnly(); stopMicHardwareOnly();
    updateLocalPreviewVideo();
    await syncTracksToPeerConnection();
    broadcastLocalMediaState();
    refreshCamStatusDisplay();
    return;
  }
  if (!navigator.mediaDevices || !navigator.mediaDevices.getUserMedia) {
    if (!shareTrack) { camWanted = false; micWanted = false; updateCamUI('unsupported', '', 'Camera/Mic API unavailable'); return; }
  }
  if (camWanted && !shareTrack) {
    const vConstraints = {
      width: { ideal: preset.width },
      height: { ideal: preset.height },
      frameRate: { ideal: preset.fps, max: preset.fps }
    };
    if (selectedCamId) vConstraints.deviceId = { ideal: selectedCamId };

    const camLive = rawCamTrack && rawCamTrack.readyState === 'live';
    if (camLive && activeCamDeviceUsed !== selectedCamId) {
      stopCamHardwareOnly();
    } else if (camLive && activeCamQuality !== effKey) {
      try {
        await rawCamTrack.applyConstraints(vConstraints);
        activeCamQuality = effKey;
      } catch (_) {
        stopCamHardwareOnly();
      }
    }
    if (!rawCamTrack || rawCamTrack.readyState !== 'live') {
      try {
        const camStream = await navigator.mediaDevices.getUserMedia({ video: vConstraints, audio: false });
        rawCamTrack = camStream.getVideoTracks()[0] || null;
        activeCamQuality = qKey;
        activeCamDeviceUsed = selectedCamId;
        if (rawCamTrack) {
          rawCamTrack.onended = function() {
            if (camWanted) { camWanted = false; queueMediaUpdate(); }
          };
        }
        refreshMediaDeviceLists();
      } catch (_) {
        camWanted = false;
        stopCamHardwareOnly();
        chatNotice('Camera permission denied or webcam is busy.');
      }
    }
    const lv = document.getElementById('localVideo');
    if (rawCamTrack && rawCamTrack.readyState === 'live') {
      if (!lv.srcObject || lv.srcObject.getVideoTracks()[0] !== rawCamTrack) {
        lv.srcObject = new MediaStream([rawCamTrack]);
      }
      lv.classList.add('show');
      outboundStream.getVideoTracks().forEach(t => { if (t !== rawCamTrack) outboundStream.removeTrack(t); });
      if (!outboundStream.getVideoTracks().includes(rawCamTrack)) outboundStream.addTrack(rawCamTrack);
    }
  } else {
    stopCamHardwareOnly();
  }

  // 2. Reconcile Microphone Track independently (respecting chosen Mic deviceId)
  if (micWanted && qKey !== 'lite') {
    const micLive = rawMicTrack && rawMicTrack.readyState === 'live';
    if (!micLive || activeMicAntiEcho !== antiEchoEnabled || activeMicDeviceUsed !== selectedMicId) {
      stopMicHardwareOnly();
      try {
        const aConstraints = {
          echoCancellation: { ideal: true },
          noiseSuppression: { ideal: true },
          autoGainControl: { ideal: !antiEchoEnabled },
          channelCount: { ideal: 1 }
        };
        if (selectedMicId) aConstraints.deviceId = { ideal: selectedMicId };
        const micStream = await navigator.mediaDevices.getUserMedia({ video: false, audio: aConstraints });
        rawMicTrack = micStream.getAudioTracks()[0] || null;
        activeMicAntiEcho = antiEchoEnabled;
        activeMicDeviceUsed = selectedMicId;
        if (rawMicTrack) {
          processedMicTrack = buildMicDSPTrack(rawMicTrack);
          outboundStream.getAudioTracks().forEach(t => outboundStream.removeTrack(t));
          if (processedMicTrack) outboundStream.addTrack(processedMicTrack);
        }
        refreshMediaDeviceLists();
      } catch (_) {
        micWanted = false;
        stopMicHardwareOnly();
        chatNotice('Microphone permission denied or device busy.');
      }
    }
  } else {
    stopMicHardwareOnly();
  }

  const activeVid = getActiveOutboundVideoTrack();
  outboundStream.getVideoTracks().forEach(t => { if (t !== activeVid) outboundStream.removeTrack(t); });
  if (activeVid && !outboundStream.getVideoTracks().includes(activeVid)) outboundStream.addTrack(activeVid);
  updateLocalPreviewVideo();
  refreshSelfTileLabel();

  if (qKey === 'lite') {
    closePeerConnectionOnly();
    if (activeVid) {
      startLiteRelayTx();
      updateCamUI('Lite Relay (E2EE)', 'lite', remoteHasVideo ? '' : 'Sending encrypted Lite video...');
    } else refreshCamStatusDisplay();
    return;
  }

  stopLiteRelayTx();
  ensurePeerConnection();
  await syncTracksToPeerConnection();
  await applySenderBitrateLimits();
  broadcastLocalMediaState();
  startFallbackWatchdog();
  refreshCamStatusDisplay();
}

function getActiveIceServers() {
  const base = Array.isArray(iceServersConfig) ? iceServersConfig.slice() : [];
  const tUrl = loadLocalStr('closeby_turn_url', '');
  if (tUrl) {
    const entry = { urls: tUrl };
    const tu = loadLocalStr('closeby_turn_user', ''), tp = loadLocalStr('closeby_turn_pass', '');
    if (tu) entry.username = tu;
    if (tp) entry.credential = tp;
    base.push(entry);
  }
  return base;
}
function saveTurnSettings() {
  saveLocalPref('closeby_turn_url', (document.getElementById('turnUrlIn').value || '').trim());
  saveLocalPref('closeby_turn_user', (document.getElementById('turnUserIn').value || '').trim());
  saveLocalPref('closeby_turn_pass', (document.getElementById('turnPassIn').value || '').trim());
  chatNotice('Saved custom TURN settings locally.');
  if (pc && (camWanted || micWanted || shareMode)) { closePeerConnectionOnly(); queueMediaUpdate(); }
}
function onRxCapChange(val) {
  partnerRxCap = val || '';
  saveLocalPref('closeby_rx_cap', partnerRxCap);
  if (p2pConnected || partnerInfo.online) sendRtcPayload({ type: 'rx_cap', key: partnerRxCap });
}
function preferHardwareVideoCodecs() {
  if (!pc || !pc.getTransceivers || typeof RTCRtpReceiver === 'undefined' || !RTCRtpReceiver.getCapabilities) return;
  try {
    const caps = RTCRtpReceiver.getCapabilities('video');
    if (!caps || !caps.codecs) return;
    const h264 = caps.codecs.filter(c => /h264/i.test(c.mimeType));
    const vp9 = caps.codecs.filter(c => /vp9/i.test(c.mimeType));
    const rest = caps.codecs.filter(c => !/h264|vp9/i.test(c.mimeType));
    const ordered = h264.concat(vp9, rest);
    pc.getTransceivers().forEach(function(tr) {
      if (tr.receiver && tr.receiver.track && tr.receiver.track.kind === 'video' && typeof tr.setCodecPreferences === 'function') {
        try { tr.setCodecPreferences(ordered); } catch (_) {}
      }
    });
  } catch (_) {}
}
const SAS_EMOJIS = ['🦊','🍿','🚀','🌙','🎧','🐼','🔥','💎','🌈','🐙','🎸','🍓','🦋','⚡','🌻','🎯','🐳','🍩','🎭','👑','🍀','🧸','🎈','🛸','🐯','🍕','⭐','🌊','🎨','🍒','🦄','🔔'];
async function computeCallSafetyEmojis() {
  if (!pc || !pc.localDescription || !pc.remoteDescription || !crypto || !crypto.subtle) return;
  const f1 = (pc.localDescription.sdp.match(/a=fingerprint:[^\r\n]+/i) || [''])[0].trim();
  const f2 = (pc.remoteDescription.sdp.match(/a=fingerprint:[^\r\n]+/i) || [''])[0].trim();
  if (!f1 || !f2) return;
  try {
    const dig = new Uint8Array(await crypto.subtle.digest('SHA-256', new TextEncoder().encode([f1, f2].sort().join('|'))));
    callSafetyEmojis = SAS_EMOJIS[dig[0] % SAS_EMOJIS.length] + SAS_EMOJIS[dig[1] % SAS_EMOJIS.length] + SAS_EMOJIS[dig[2] % SAS_EMOJIS.length];
    refreshCamStatusDisplay();
  } catch (_) {}
}
async function showCallStatsToast() {
  if (!pc) { chatNotice('No active P2P call yet.'); return; }
  let rxInfo = '', txInfo = '', rttMs = '';
  try {
    const stats = await pc.getStats();
    stats.forEach(function(rep) {
      if (rep.type === 'inbound-rtp' && rep.kind === 'video' && rep.frameWidth) rxInfo = 'RX ' + rep.frameWidth + 'x' + rep.frameHeight + '@' + Math.round(rep.framesPerSecond || 0) + 'fps';
      if (rep.type === 'outbound-rtp' && rep.kind === 'video' && rep.frameWidth) txInfo = 'TX ' + rep.frameWidth + 'x' + rep.frameHeight + '@' + Math.round(rep.framesPerSecond || 0) + 'fps';
      if (rep.type === 'candidate-pair' && rep.state === 'succeeded' && typeof rep.currentRoundTripTime === 'number') rttMs = Math.round(rep.currentRoundTripTime * 1000) + 'ms';
    });
  } catch (_) {}
  const parts = [txInfo, rxInfo, rttMs ? ('Ping ' + rttMs) : '', callSafetyEmojis ? ('DTLS Verify: ' + callSafetyEmojis) : ''].filter(Boolean);
  chatNotice('📊 ' + (parts.join(' · ') || 'P2P Connected'));
}
function triggerIceRestart() {
  if (!pc || currentQualityKey() === 'lite') return;
  try { if (typeof pc.restartIce === 'function') pc.restartIce(); scheduleNegotiation(true); } catch (_) {}
}
async function scheduleNegotiation(iceRestart) {
  if (!pc || currentQualityKey() === 'lite') return;
  if (makingOffer || pc.signalingState !== 'stable' || isSettingRemoteAnswerPending) { negotiationQueued = true; return; }
  try {
    makingOffer = true; negotiationQueued = false;
    preferHardwareVideoCodecs();
    const offer = await pc.createOffer(iceRestart ? { iceRestart: true } : undefined);
    if (!pc || pc.signalingState !== 'stable') { negotiationQueued = true; return; }
    await pc.setLocalDescription(offer);
    sendRtcPayload({ type: 'sdp', description: pc.localDescription });
  } catch (_) {
  } finally {
    makingOffer = false;
    if (negotiationQueued && pc && pc.signalingState === 'stable' && !isSettingRemoteAnswerPending) setTimeout(function() { scheduleNegotiation(false); }, 40);
  }
}
function wireDataChannel(ch) {
  dataCh = ch; ch.binaryType = 'arraybuffer'; ch.bufferedAmountLowThreshold = 262144;
  ch.onopen = function() { if (activeTxXfer && activeTxXfer.waitingForDc) pumpFileTransferLoop(); };
  ch.onmessage = function(ev) {
    if (typeof ev.data === 'string') { let msg = null; try { msg = JSON.parse(ev.data); } catch (_) { return; } handleDataChannelJson(msg); }
    else if (ev.data instanceof ArrayBuffer) handleDataChannelBinary(new Uint8Array(ev.data));
  };
  ch.onclose = function() { if (dataCh === ch) dataCh = null; };
}
function ensurePeerConnection() {
  if (pc) return pc;
  if (typeof RTCPeerConnection === 'undefined') return null;
  pc = new RTCPeerConnection({ iceServers: getActiveIceServers() });
  videoSender = null; audioSender = null; dataCh = null;
  if (!isPolitePeer()) { try { wireDataChannel(pc.createDataChannel('CloseBy-data', { ordered: true })); } catch (_) {} }
  pc.ondatachannel = function(ev) { if (ev.channel) wireDataChannel(ev.channel); };
  pc.onicecandidate = function(ev) { if (ev.candidate) sendRtcPayload({ type: 'ice', candidate: ev.candidate }); };
  pc.onnegotiationneeded = function() { scheduleNegotiation(false); };
  pc.onsignalingstatechange = function() { if (pc && pc.signalingState === 'stable' && negotiationQueued && !makingOffer) scheduleNegotiation(false); };

  pc.ontrack = function(ev) {
    const track = ev.track;
    if (track.kind === 'video') {
      const rv = document.getElementById('remoteVideo');
      if (!remoteVideoStream) remoteVideoStream = new MediaStream();
      remoteVideoStream.getVideoTracks().forEach(t => { if (t.id !== track.id) remoteVideoStream.removeTrack(t); });
      if (!remoteVideoStream.getVideoTracks().includes(track)) remoteVideoStream.addTrack(track);
      rv.muted = true;
      if (rv.srcObject !== remoteVideoStream) rv.srcObject = remoteVideoStream;
      remotePeerCamOn = true;
      remoteHasVideo = true;
      document.getElementById('remoteLiteImg').classList.remove('show');
      rv.classList.add('show');
      rv.play().catch(function() {});
      if (remoteOnStage) attachRemoteToStageVideo();

      track.onunmute = function() {
        if (remotePeerCamOn) {
          remoteHasVideo = true;
          rv.classList.add('show');
          rv.play().catch(function() {});
          refreshCamStatusDisplay();
        }
      };
      track.onended = function() {
        remoteHasVideo = false;
        rv.classList.remove('show');
        refreshCamStatusDisplay();
      };
    } else if (track.kind === 'audio') {
      const ra = document.getElementById('remoteAudio');
      if (!remoteAudioStream) remoteAudioStream = new MediaStream();
      remoteAudioStream.getAudioTracks().forEach(t => { if (t.id !== track.id) remoteAudioStream.removeTrack(t); });
      if (!remoteAudioStream.getAudioTracks().includes(track)) remoteAudioStream.addTrack(track);
      if (ra.srcObject !== remoteAudioStream) ra.srcObject = remoteAudioStream;
      applyPartnerAudioVolume();
      applySpeakerOutputDevice();
      remotePeerMicOn = true;
      remoteHasAudio = true;
      attachRemoteAudioAnalyser(remoteAudioStream);
      ra.play().catch(function() {});

      track.onended = function() {
        remoteHasAudio = false;
        refreshCamStatusDisplay();
      };
    }
    refreshCamStatusDisplay();
  };

  pc.oniceconnectionstatechange = function() {
    if (!pc) return;
    const st = pc.iceConnectionState;
    if (st === 'connected' || st === 'completed') {
      p2pConnected = true;
      stopFallbackWatchdog();
      stopLiteRelayTx();
      applySenderBitrateLimits();
      broadcastLocalMediaState();
      computeCallSafetyEmojis();
      if (partnerRxCap) sendRtcPayload({ type: 'rx_cap', key: partnerRxCap });
      refreshCamStatusDisplay();
    } else if (st === 'failed') {
      p2pConnected = false;
      triggerIceRestart();
      activateFirewallLiteFallback();
    } else if (st === 'disconnected' || st === 'closed') {
      p2pConnected = false;
      if ((camWanted || shareMode) && currentQualityKey() !== 'lite') startFallbackWatchdog();
      refreshCamStatusDisplay();
    }
  };

  return pc;
}

async function syncTracksToPeerConnection() {
  if (!pc) return;
  let needNeg = false;
  const desiredVideo = getActiveOutboundVideoTrack();
  const desiredAudio = (micWanted && processedMicTrack && processedMicTrack.readyState === 'live' && currentQualityKey() !== 'lite') ? processedMicTrack : null;

  if (desiredVideo) {
    if (videoSender && pc.getSenders().includes(videoSender)) {
      if (videoSender.track !== desiredVideo) {
        try { await videoSender.replaceTrack(desiredVideo); } catch (_) {
          videoSender = pc.addTrack(desiredVideo, outboundStream); needNeg = true;
        }
      }
    } else {
      videoSender = pc.addTrack(desiredVideo, outboundStream); needNeg = true;
    }
  } else if (videoSender && videoSender.track) {
    try { await videoSender.replaceTrack(null); } catch (_) {}
  }

  if (desiredAudio) {
    if (audioSender && pc.getSenders().includes(audioSender)) {
      if (audioSender.track !== desiredAudio) {
        try { await audioSender.replaceTrack(desiredAudio); } catch (_) {
          audioSender = pc.addTrack(desiredAudio, outboundStream); needNeg = true;
        }
      }
    } else {
      audioSender = pc.addTrack(desiredAudio, outboundStream); needNeg = true;
    }
  } else if (audioSender && audioSender.track) {
    try { await audioSender.replaceTrack(null); } catch (_) {}
  }

  if (pc.getTransceivers) {
    pc.getTransceivers().forEach(function(tr) {
      if (tr.sender && tr.sender.track && (tr.direction === 'recvonly' || tr.direction === 'inactive')) {
        try { tr.direction = 'sendrecv'; needNeg = true; } catch (_) {}
      }
    });
  }
  if (needNeg) scheduleNegotiation();
}

setInterval(function() {
  if (!partnerInfo.online || currentQualityKey() === 'lite') return;
  if (!camWanted && !micWanted) return;
  if (!pc) { ensurePeerConnection(); syncTracksToPeerConnection(); return; }
  if (pc.signalingState === 'stable' && !makingOffer && pc.getTransceivers) {
    let unnegotiatedSend = false;
    pc.getTransceivers().forEach(function(tr) {
      if (tr.sender && tr.sender.track && tr.sender.track.readyState === 'live') {
        const cur = tr.currentDirection || '';
        if (cur !== 'sendrecv' && cur !== 'sendonly') unnegotiatedSend = true;
      }
    });
    if (unnegotiatedSend) scheduleNegotiation();
  }
}, 4500);

async function applySenderBitrateLimits() {
  if (!pc) return;
  const effKey = effectiveVideoPresetKey();
  const preset = QUALITY_PRESETS[effKey] || QUALITY_PRESETS['480p'];
  for (const sender of pc.getSenders()) {
    if (!sender.track) continue;
    try {
      const params = sender.getParameters();
      if (!params.encodings || params.encodings.length === 0) params.encodings = [{}];
      if (sender.track.kind === 'video') {
        if (shareMode === 'os') {
          params.encodings[0].maxBitrate = 2600000;
          params.encodings[0].maxFramerate = 24;
          params.degradationPreference = 'maintain-resolution';
        } else {
          if (preset.maxBitrate > 0) params.encodings[0].maxBitrate = preset.maxBitrate;
          else delete params.encodings[0].maxBitrate;
          params.encodings[0].maxFramerate = preset.fps;
          params.degradationPreference = 'balanced';
        }
      } else if (sender.track.kind === 'audio') {
        params.encodings[0].maxBitrate = 40000;
      }
      await sender.setParameters(params);
    } catch (_) {}
  }
}

async function onRtcSignal(fromSid, rawPayload) {
  if (fromSid) peerSid = fromSid;
  let data = null;
  try { data = JSON.parse(rawPayload); } catch (_) { return; }
  if (!data || !data.type) return;

  if (data.type === 'hello') {
    if ((camWanted || micWanted || shareMode) && currentQualityKey() !== 'lite') {
      ensurePeerConnection();
      await syncTracksToPeerConnection();
      broadcastLocalMediaState();
      scheduleNegotiation(false);
    }
    return;
  }
  if (data.type === 'rx_cap') {
    remoteRequestedTxCap = String(data.key || '');
    if (camWanted && !shareMode) queueMediaUpdate();
    return;
  }
  if (data.type === 'bg_pause') {
    document.getElementById('partnerTileSub').textContent = 'Partner in background (camera paused)';
    return;
  }
  if (data.type === 'media_state') {
    remotePeerCamOn = !!data.cam;
    remotePeerMicOn = !!data.mic;
    const wasSharing = remotePeerSharing;
    remotePeerSharing = !!data.sharing;
    const rv = document.getElementById('remoteVideo');
    const hasLiveRemoteVid = !!(remoteVideoStream && remoteVideoStream.getVideoTracks().some(t => t.readyState === 'live'));
    remoteHasVideo = remotePeerCamOn && hasLiveRemoteVid;
    if (remoteHasVideo) {
      document.getElementById('remoteLiteImg').classList.remove('show');
      rv.classList.add('show');
      rv.play().catch(function() {});
      if (remotePeerSharing && !wasSharing) {
        tileCoverFit = false;
        document.getElementById('tilesArea').classList.remove('cover-fit');
        if (!remoteOnStage && !hasLoadedLocalMedia()) toggleRemoteOnStage(true);
      }
    } else {
      rv.classList.remove('show');
      if (remoteOnStage) toggleRemoteOnStage(false);
    }
    const hasLiveRemoteAud = !!(remoteAudioStream && remoteAudioStream.getAudioTracks().some(t => t.readyState === 'live'));
    remoteHasAudio = remotePeerMicOn && hasLiveRemoteAud;
    refreshCamStatusDisplay();
    return;
  }
  if (data.type === 'media_off') {
    remotePeerCamOn = false; remotePeerMicOn = false; remotePeerSharing = false;
    remoteHasVideo = false; remoteHasAudio = false;
    document.getElementById('remoteVideo').classList.remove('show');
    document.getElementById('remoteLiteImg').classList.remove('show');
    if (remoteOnStage) toggleRemoteOnStage(false);
    refreshCamStatusDisplay();
    return;
  }

  if (currentQualityKey() === 'lite') return;
  const conn = ensurePeerConnection();
  if (!conn) return;

  try {
    if (data.type === 'sdp' && data.description) {
      const desc = data.description;
      const readyForOffer = !makingOffer && (conn.signalingState === 'stable' || isSettingRemoteAnswerPending);
      const offerCollision = desc.type === 'offer' && !readyForOffer;
      ignoreOffer = !isPolitePeer() && offerCollision;
      if (ignoreOffer) return;

      isSettingRemoteAnswerPending = desc.type === 'answer';
      if (offerCollision && conn.signalingState !== 'stable') {
        await Promise.all([conn.setLocalDescription({ type: 'rollback' }), conn.setRemoteDescription(desc)]);
      } else {
        await conn.setRemoteDescription(desc);
      }
      isSettingRemoteAnswerPending = false;

      while (pendingIceCandidates.length > 0) {
        const c = pendingIceCandidates.shift();
        try { await conn.addIceCandidate(c); } catch (_) {}
      }

      if (desc.type === 'offer') {
        await syncTracksToPeerConnection();
        const answer = await conn.createAnswer();
        await conn.setLocalDescription(answer);
        sendRtcPayload({ type: 'sdp', description: conn.localDescription });
        broadcastLocalMediaState();
        computeCallSafetyEmojis();
      } else {
        computeCallSafetyEmojis();
        if (negotiationQueued && conn.signalingState === 'stable') scheduleNegotiation(false);
      }
    } else if (data.type === 'ice' && data.candidate) {
      if (ignoreOffer) return;
      if (!conn.remoteDescription || !conn.remoteDescription.type) pendingIceCandidates.push(data.candidate);
      else await conn.addIceCandidate(data.candidate);
    }
  } catch (_) {
    isSettingRemoteAnswerPending = false;
  }
}

function startFallbackWatchdog() {
  stopFallbackWatchdog();
  if (!camWanted || currentQualityKey() === 'lite') return;
  p2pFallbackTimer = setTimeout(function() {
    p2pFallbackTimer = null;
    if (!p2pConnected && camWanted && partnerInfo.online && currentQualityKey() !== 'lite') {
      activateFirewallLiteFallback();
    }
  }, 10000);
}
function stopFallbackWatchdog() {
  if (p2pFallbackTimer) { clearTimeout(p2pFallbackTimer); p2pFallbackTimer = null; }
}
function activateFirewallLiteFallback() {
  if (!camWanted || p2pConnected) return;
  startLiteRelayTx();
  updateCamUI('Lite Relay (fallback)', 'lite', remoteHasVideo ? '' : 'Strict firewall — Lite video active');
}

function startLiteRelayTx() {
  if (liteTxTimer) return;
  const canvas = document.getElementById('liteCanvas');
  const ctx = canvas.getContext('2d');
  const lv = document.getElementById('localVideo');

  liteTxTimer = setInterval(function() {
    if (!camWanted || !rawCamTrack || !partnerInfo.online) return;
    if (p2pConnected && currentQualityKey() !== 'lite') { stopLiteRelayTx(); return; }
    if (!lv.videoWidth || !lv.videoHeight) return;
    try {
      ctx.filter = lowLightBoost ? 'brightness(1.3) contrast(1.1)' : 'none';
      ctx.drawImage(lv, 0, 0, 160, 120);
      ctx.filter = 'none';
      let dataUrl = canvas.toDataURL('image/webp', 0.36);
      if (!dataUrl.startsWith('data:image/webp;base64,')) dataUrl = canvas.toDataURL('image/jpeg', 0.36);
      if (dataUrl.length <= 20000 && window.go_sendCamFrame) window.go_sendCamFrame(dataUrl);
    } catch (_) {}
  }, 650);
}
function stopLiteRelayTx() {
  if (liteTxTimer) { clearInterval(liteTxTimer); liteTxTimer = null; }
}

function onLiteCamFrame(dataUrl) {
  if (!dataUrl || (!dataUrl.startsWith('data:image/webp;base64,') && !dataUrl.startsWith('data:image/jpeg;base64,'))) return;
  if (p2pConnected && remoteHasVideo) return;
  const img = document.getElementById('remoteLiteImg');
  img.src = dataUrl;
  img.classList.add('show');
  document.getElementById('remoteVideo').classList.remove('show');
  document.getElementById('partnerAvatar').classList.add('hidden');
  if (!liteTxTimer) updateCamUI('Lite Relay (E2EE)', 'lite');
  if (liteRxTimeout) clearTimeout(liteRxTimeout);
  liteRxTimeout = setTimeout(function() {
    img.classList.remove('show');
    refreshCamStatusDisplay();
  }, 4000);
}

function refreshCamStatusDisplay() {
  const pAvatar = document.getElementById('partnerAvatar');
  const liteShowing = document.getElementById('remoteLiteImg').classList.contains('show');
  pAvatar.classList.toggle('hidden', remoteHasVideo || liteShowing);

  let subText = partnerInfo.online ? 'Connected · camera off' : 'Waiting for partner...';
  if (remoteHasAudio && !remoteHasVideo) subText = 'Voice live (cam off)';

  if (liteTxTimer || liteShowing) updateCamUI('Lite Relay', 'lite', subText);
  else if (p2pConnected && (camWanted || micWanted || shareMode || remoteHasVideo || remoteHasAudio)) updateCamUI(remotePeerSharing ? 'Screen P2P' : 'P2P Live', 'live', subText);
  else if (camWanted || micWanted || shareMode) updateCamUI('connecting...', '', subText);
  else updateCamUI('cam & mic off', '', subText);
}

function closePeerConnectionOnly() {
  p2pConnected = false; makingOffer = false; negotiationQueued = false;
  pendingIceCandidates = []; videoSender = null; audioSender = null;
  dataCh = null; callSafetyEmojis = '';
  remoteAnalyser = null; remoteSourceStreamId = '';
  if (pc) { try { pc.close(); } catch (_) {} pc = null; }
  remoteVideoStream = null; remoteAudioStream = null;
  const rv = document.getElementById('remoteVideo');
  if (rv) { rv.srcObject = null; rv.classList.remove('show'); }
  const ra = document.getElementById('remoteAudio');
  if (ra) ra.srcObject = null;
  remotePeerCamOn = false; remotePeerMicOn = false; remotePeerSharing = false;
  remoteHasVideo = false; remoteHasAudio = false;
}

function teardownMedia(notifyPeer) {
  if (notifyPeer && (camWanted || micWanted || shareMode)) sendRtcPayload({ type: 'media_off' });
  camWanted = false; micWanted = false; pttPressed = false;
  stopScreenShareInternal();
  stopFallbackWatchdog();
  stopLiteRelayTx();
  if (liteRxTimeout) { clearTimeout(liteRxTimeout); liteRxTimeout = null; }
  if (audioMeterTimer) { clearInterval(audioMeterTimer); audioMeterTimer = null; }
  if (isCurrentlyDucked) { isCurrentlyDucked = false; if (window.go_setVlcDuck) window.go_setVlcDuck(false); }
  stopCamHardwareOnly();
  stopMicHardwareOnly();
  updateLocalPreviewVideo();
  outboundStream = new MediaStream();
  closePeerConnectionOnly();
  if (remoteOnStage) toggleRemoteOnStage(false);
  const img = document.getElementById('remoteLiteImg');
  if (img) { img.removeAttribute('src'); img.classList.remove('show'); }
  document.getElementById('partnerAvatar').classList.remove('hidden');
  document.getElementById('partnerTile').classList.remove('speaking');
  updateCamUI('cam & mic off', '', partnerInfo.online ? 'Connected · camera off' : 'Waiting for partner...');
}

// ── Help & Keyboard Shortcuts ─────────────────────────────────────────────────

function toggleHelp(open) {
  const modal = document.getElementById('helpModal');
  if (open) modal.classList.add('open');
  else modal.classList.remove('open');
  requestAnimationFrame(reportVlcViewport);
}

function openHelpTab(name, btn) {
  document.querySelectorAll('.help-tab').forEach(t => t.classList.remove('active'));
  document.querySelectorAll('.help-pane').forEach(p => p.classList.remove('active'));
  if (btn) btn.classList.add('active');
  const pane = document.getElementById('pane-' + name);
  if (pane) pane.classList.add('active');
}

document.getElementById('codeIn').addEventListener('keydown', function(e) { if (e.key === 'Enter') joinRoom(); });
document.getElementById('chatIn').addEventListener('keydown', function(e) {
  if (e.key === 'Enter') { e.preventDefault(); sendChat(); }
});

document.addEventListener('keydown', function(e) {
  if (e.key === 'Escape') {
    if (emojiPickerOpen) { closeEmojiPicker(); return; }
    if (document.getElementById('settingsPopover').classList.contains('open')) { toggleSettingsPopover(false); return; }
    if (document.getElementById('syncPopover').classList.contains('open')) { toggleSyncPopover(false); return; }
    if (document.getElementById('qrModal').classList.contains('open')) { toggleQrModal(false); return; }
    if (document.getElementById('shareModal').classList.contains('open')) { toggleShareModal(false); return; }
    if (document.getElementById('xferConsentModal').classList.contains('open')) { rejectIncomingTransfer(); return; }
    if (document.getElementById('rateModal').classList.contains('open')) { toggleRateModal(false); return; }
    if (document.getElementById('helpModal').classList.contains('open')) { toggleHelp(false); return; }
    if (isFullscreenMode) { toggleFullscreen(); return; }
  }
  const tag = (document.activeElement && document.activeElement.tagName) || '';
  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return;

  if ((e.key === 'v' || e.key === 'V') && pttEnabled && micWanted) {
    if (!e.repeat) setPttActive(true);
    return;
  }
  if (e.key === '?') {
    toggleHelp(!document.getElementById('helpModal').classList.contains('open'));
  } else if (document.getElementById('sRoom').classList.contains('on')) {
    if (e.key === 'm' || e.key === 'M') setMiniMode(!isMiniMode);
    else if (e.key === 'f' || e.key === 'F') toggleFullscreen();
    else if (e.code === 'Space' && activeStageMode === 'cinema') {
      e.preventDefault();
      togglePlayPause();
    }
  }
});

document.addEventListener('keyup', function(e) {
  if (e.key === 'v' || e.key === 'V') setPttActive(false);
});

// ── Go -> JS Callbacks ────────────────────────────────────────────────────────

function vlcLaunchNotice(ok, msg) {
  const p = document.getElementById('pill');
  p.className = 'pill ' + (ok ? 'ok' : 'err');
  document.getElementById('pillTxt').textContent = msg;
}

function legacyVlcNotice(showBanner, msg) {
  const banner = document.getElementById('legacyBanner');
  document.getElementById('legacyBannerTxt').textContent = msg;
  if (showBanner) banner.classList.add('show');
  else { banner.classList.remove('show'); vlcLaunchNotice(true, msg); }
}

function showJoinError(msg) { document.getElementById('joinError').textContent = msg; }

function localVlcStatus(ok, msg, filename, duration, curSec, timeStr, state, volPct, ducked, embedded) {
  localInfo = {
    ok: ok, filename: filename || '', duration: duration || 0,
    curSec: curSec || 0, time: timeStr || '0:00:00', state: state || '', embedded: !!embedded
  };
  isEmbeddedVlc = !!embedded;

  const p = document.getElementById('pill');
  p.className = 'pill ' + (ok ? 'ok' : 'err');
  document.getElementById('pillTxt').textContent = filename ? (msg + ' · ' + filename) : msg;

  setCheck('setupVlc', 'setupVlcTxt', ok, ok ? (embedded ? 'embedded ready' : 'pop-out ready') : 'standby');
  setCheck('setupMedia', 'setupMediaTxt', ok && duration > 0, duration > 0 ? fmtDuration(duration) : 'choose or drag');

  const playBtn = document.getElementById('playPauseBtn');
  const miniPlay = document.getElementById('miniPlayBtn');
  const label = (!ok) ? 'Play' : (state === 'playing' ? 'Pause' : 'Play');
  if (playBtn) playBtn.textContent = label;
  if (miniPlay) miniPlay.textContent = label + ' VLC';

  document.getElementById('durTimeLbl').textContent = duration > 0 ? fmtSecJS(duration) : '0:00:00';
  const slider = document.getElementById('scrubSlider');
  slider.max = duration > 0 ? String(duration) : '100';
  if (!isScrubbing) {
    slider.value = String(Math.floor(curSec || 0));
    document.getElementById('curTimeLbl').textContent = timeStr || '0:00:00';
  }
  applyDuckUI(!!ducked);

  const modeBtn = document.getElementById('vlcModeBtn');
  if (modeBtn) modeBtn.textContent = isEmbeddedVlc ? 'Pop Out VLC' : 'Embed in App';

  updateStageOverlay();
  updateMatchHealth();
  requestAnimationFrame(reportVlcViewport);
}

function relayStatus(ok) {
  setCheck('setupRelay', 'setupRelayTxt', ok, ok ? 'E2EE connected' : 'reconnecting / offline');
  document.getElementById('chatStateTxt').textContent = ok ? 'E2EE live' : 'reconnecting...';
  if (!ok) updateMiniStatus('Reconnecting...', false);
}

function reconnectingStatus(msg, detail) { setStatus(msg, detail, '...', true); updateMiniStatus(msg, false); }
function waitingForPartnerNotice() { setStatus('Waiting for partner...', '', '...', true); updateMiniStatus('Waiting for partner...', false); }

function reconnectedNotice(partnerOnline) {
  partnerInfo.online = !!partnerOnline;
  if (partnerInfo.online) {
    document.getElementById('partnerHealth').textContent = 'Partner: Connected';
    setStatus('Connected (E2EE)', '', 'OK', false);
    updateMiniStatus('Partner connected', true);
    if ((camWanted || micWanted) && currentQualityKey() !== 'lite') sendRtcPayload({ type: 'hello' });
  } else {
    document.getElementById('partnerHealth').textContent = 'Partner: Waiting';
    setStatus('Waiting for partner...', '', '...', true);
    updateMiniStatus('Waiting for partner...', false);
  }
  refreshCamStatusDisplay();
}

function roomCreated(code, sid, seat) {
  clearSyncTimeout();
  stopBreakTimer(false);
  teardownMedia(false);
  pendingAdmitSeat = '';
  document.getElementById('admitModal').classList.remove('open');
  roomCode = code; mySid = sid || ''; mySeatId = seat || ''; peerSid = ''; isHostRoom = true;
  localReady = false; remoteReady = false;
  partnerInfo = { online: false, filename: '', duration: 0, time: '', state: '' };
  keyPeekVisible = false; handoffStandby = false;
  updateKeyBadgeUI();
  document.getElementById('readyBtn').classList.remove('active');
  document.getElementById('partnerHealth').textContent = 'Partner: Waiting';
  document.getElementById('partnerTileTime').textContent = '';
  resetChat();
  resetAllArenaGames();
  switchStageMode('cinema', true);
  updateMatchHealth();
  setStatus('Waiting for partner...', '', '...', true);
  updateMiniStatus('Waiting for partner...', false);
  if (window.go_setVlcVolume) window.go_setVlcVolume(userMovieVolPct);
  show('sRoom');
}

function roomJoined(code, sid, seat) {
  clearSyncTimeout();
  stopBreakTimer(false);
  teardownMedia(false);
  pendingAdmitSeat = '';
  document.getElementById('admitModal').classList.remove('open');
  roomCode = code; mySid = sid || ''; mySeatId = seat || ''; peerSid = ''; isHostRoom = false;
  localReady = false; remoteReady = false;
  partnerInfo = { online: false, filename: '', duration: 0, time: '', state: '' };
  keyPeekVisible = false; handoffStandby = false;
  updateKeyBadgeUI();
  document.getElementById('readyBtn').classList.remove('active');
  document.getElementById('partnerHealth').textContent = 'Partner: Connecting';
  document.getElementById('partnerTileTime').textContent = '';
  resetChat();
  resetAllArenaGames();
  switchStageMode('cinema', true);
  updateMatchHealth();
  setStatus('Joining room...', '', '...', true);
  updateMiniStatus('Joining room...', false);
  if (window.go_setVlcVolume) window.go_setVlcVolume(userMovieVolPct);
  show('sRoom');
}

function partnerJoined() {
  partnerInfo.online = true;
  document.getElementById('partnerHealth').textContent = 'Partner: Connected';
  setStatus('Connected (E2EE)', '', 'OK', false);
  updateMiniStatus('Partner connected', true);
  playSoftChime('join');
  if ((camWanted || micWanted || shareMode) && currentQualityKey() !== 'lite') {
    closePeerConnectionOnly();
    ensurePeerConnection();
    syncTracksToPeerConnection().then(function() {
      startFallbackWatchdog();
      sendRtcPayload({ type: 'hello' });
      broadcastLocalMediaState();
    });
  }
  refreshCamStatusDisplay();
}

function partnerLeft() {
  partnerInfo.online = false; remoteReady = false;
  document.getElementById('partnerHealth').textContent = 'Partner: Offline';
  document.getElementById('partnerTileTime').textContent = '';
  setStatus('Partner disconnected', '', '!', true);
  updateMiniStatus('Partner offline', false);
  closePeerConnectionOnly();
  document.getElementById('remoteLiteImg').classList.remove('show');
  refreshCamStatusDisplay();
}

function roomFull() { clearSyncTimeout(); setStatus('Room is full', '', '!', false); updateMiniStatus('Room full', false); }
function partnerReady() {
  remoteReady = true;
  setStatus(localReady ? 'Both ready!' : 'Partner is ready', '', 'OK', false);
  chatNotice(localReady ? 'Both of you are ready — press Play!' : 'Partner marked Ready.');
  playSoftChime('turn');
}

function partnerStatus(filename, duration, time, state, durationText, sid) {
  if (sid) peerSid = sid;
  partnerInfo = { online: true, filename: filename || '', duration: duration || 0, time: time || '', state: state || '' };
  const label = (filename ? filename + ' ' : '') + (time ? '@ ' + time : 'Connected');
  document.getElementById('partnerHealth').textContent = 'Partner: ' + label;
  document.getElementById('partnerTileTime').textContent = time ? ('· ' + (state || 'open') + ' @ ' + time) : '';
  updateMiniStatus('Partner ' + (state || 'online') + (time ? ' @ ' + time : ''), true);
  refreshCamStatusDisplay();
  updateMatchHealth();
}

function chatMessage(dir, text, timeStr) {
  const feed = document.getElementById('chatFeed');
  const empty = feed.querySelector('.chat-empty');
  if (empty) empty.remove();

  const wrap = document.createElement('div');
  wrap.className = 'chat-msg ' + (dir === 'sent' ? 'sent' : 'recv');

  const body = document.createElement('div');
  body.textContent = text;

  const meta = document.createElement('span');
  meta.className = 'chat-meta';
  meta.textContent = (dir === 'sent' ? 'You' : 'Partner') + ' · ' + timeStr;

  wrap.appendChild(body);
  wrap.appendChild(meta);
  feed.appendChild(wrap);

  while (feed.children.length > 80) feed.firstChild.remove();
  feed.scrollTop = feed.scrollHeight;

  if (dir === 'recv') {
    checkDrawGuessFromChat('recv', text);
    if (document.hidden || sidebarCollapsed) playSoftChime('chat');
  }
}

function chatNotice(text) {
  const feed = document.getElementById('chatFeed');
  const empty = feed.querySelector('.chat-empty');
  if (empty) empty.remove();
  const wrap = document.createElement('div');
  wrap.className = 'chat-msg sys';
  wrap.textContent = text;
  feed.appendChild(wrap);
  while (feed.children.length > 80) feed.firstChild.remove();
  feed.scrollTop = feed.scrollHeight;
}

function resetChat() {
  const feed = document.getElementById('chatFeed');
  feed.textContent = '';
  const empty = document.createElement('div');
  empty.className = 'chat-empty';
  empty.textContent = 'Private AES-256-GCM chat. Stays visible during movies & games!';
  feed.appendChild(empty);
  closeEmojiPicker();
}

function setCheck(rowId, textId, ok, text) {
  const row = document.getElementById(rowId);
  row.className = 'check-item ' + (ok ? 'ok' : 'warn');
  document.getElementById(textId).textContent = text;
}

function fmtDuration(seconds) {
  seconds = Number(seconds || 0);
  if (!seconds) return 'unknown';
  const h = Math.floor(seconds / 3600);
  const m = Math.floor((seconds % 3600) / 60);
  return h ? h + 'h ' + m + 'm' : m + 'm';
}

function fmtSecJS(secs) {
  const s = Math.max(0, Math.floor(Number(secs || 0)));
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const r = s % 60;
  return h + ':' + (m < 10 ? '0' + m : m) + ':' + (r < 10 ? '0' + r : r);
}

function updateMatchHealth() {
  const el = document.getElementById('matchHealth');
  if (!el) return;
  if (!localInfo.duration || !partnerInfo.duration) {
    el.textContent = 'Match: Unknown';
    el.className = 'h-pill';
    return;
  }
  const diff = Math.abs(localInfo.duration - partnerInfo.duration);
  if (diff <= 2) { el.textContent = 'Match: Same cut'; el.className = 'h-pill good'; }
  else if (diff <= 10) { el.textContent = 'Match: Close'; el.className = 'h-pill warn'; }
  else { el.textContent = 'Match: Differs!'; el.className = 'h-pill warn'; }
}

function syncEvent(dir, event, time) {
  if (dir === 'recv') clearSyncTimeout();
  const actor = dir === 'recv' ? 'Partner ' : 'You ';
  const verb = event === 'play' ? 'played' : (event === 'pause' ? 'paused' : 'seeked');
  setStatus(actor + verb + ' @ ' + time, '', 'OK', false);
  updateMiniStatus(actor + verb + ' @ ' + time, true);
}

function showError(msg) {
  clearSyncTimeout();
  setStatus(msg, '', '!', false);
  if (!document.getElementById('sRoom').classList.contains('on')) vlcLaunchNotice(false, msg);
}

function setStatus(msg, detail, icon, pulse) {
  const el = document.getElementById('roomStatus');
  if (!el) return;
  el.textContent = msg;
  const isGood = icon === 'OK';
  el.className = 'h-pill ' + (isGood ? 'good' : 'warn') + (pulse ? ' pulse' : '');
}

// ── Stage Screen Viewer, Native PiP, Laser Pointer, Media Chat & Direct-to-Disk File Transfer ──

function attachRemoteToStageVideo() {
  const sv = document.getElementById('stageShareVideo');
  if (sv && remoteVideoStream) { sv.srcObject = remoteVideoStream; sv.classList.add('show'); sv.play().catch(function() {}); }
}
function toggleRemoteOnStage(force) {
  remoteOnStage = typeof force === 'boolean' ? force : !remoteOnStage;
  const sv = document.getElementById('stageShareVideo');
  document.getElementById('stagePinBtn').classList.toggle('active', remoteOnStage);
  if (remoteOnStage && remoteVideoStream) {
    switchStageMode('cinema', true);
    document.getElementById('stageCard').classList.add('hidden');
    attachRemoteToStageVideo();
  } else {
    remoteOnStage = false;
    sv.classList.remove('show');
    sv.srcObject = null;
    updateStageOverlay();
  }
  requestAnimationFrame(reportVlcViewport);
}
async function toggleNativePiP() {
  const rv = document.getElementById('remoteVideo');
  try {
    if (document.pictureInPictureElement) await document.exitPictureInPicture();
    else if (rv && rv.srcObject && typeof rv.requestPictureInPicture === 'function') await rv.requestPictureInPicture();
    else chatNotice('Turn on Partner video first to pop out Picture-in-Picture.');
  } catch (_) {}
}
function toggleLaserMode() {
  laserEnabled = !laserEnabled;
  document.getElementById('laserBtn').classList.toggle('accent', laserEnabled);
  document.getElementById('laserCanvas').classList.toggle('interactive', laserEnabled);
}
function addLaserPoint(nx, ny, col) {
  laserPoints.push({ x: nx, y: ny, c: col, t: Date.now() });
  if (laserPoints.length > 48) laserPoints.shift();
  if (!laserAnimId) laserAnimId = requestAnimationFrame(renderLaserLoop);
}
function renderLaserLoop() {
  laserAnimId = 0;
  const cv = document.getElementById('laserCanvas'), vp = document.getElementById('vlcViewport');
  if (!cv || !vp) return;
  const w = Math.max(1, Math.round(vp.clientWidth)), h = Math.max(1, Math.round(vp.clientHeight));
  if (cv.width !== w || cv.height !== h) { cv.width = w; cv.height = h; }
  const ctx = cv.getContext('2d');
  ctx.clearRect(0, 0, w, h);
  const now = Date.now();
  laserPoints = laserPoints.filter(p => now - p.t < 950);
  laserPoints.forEach(function(p) {
    const a = Math.max(0, 1 - (now - p.t) / 950);
    ctx.beginPath(); ctx.arc(p.x * w, p.y * h, 7 + (1 - a) * 4, 0, Math.PI * 2);
    ctx.fillStyle = p.c; ctx.globalAlpha = a * 0.85; ctx.fill();
  });
  ctx.globalAlpha = 1;
  if (laserPoints.length > 0) laserAnimId = requestAnimationFrame(renderLaserLoop);
}
(function initLaserEvents() {
  const cv = document.getElementById('laserCanvas');
  let drawing = false, lastSend = 0;
  function emit(e) {
    const r = cv.getBoundingClientRect();
    const nx = Math.max(0, Math.min(1, (e.clientX - r.left) / (r.width || 1)));
    const ny = Math.max(0, Math.min(1, (e.clientY - r.top) / (r.height || 1)));
    addLaserPoint(nx, ny, '#ec4899');
    const now = Date.now();
    if (now - lastSend > 60) { lastSend = now; sendGamePacket('_laser', { x: Number(nx.toFixed(3)), y: Number(ny.toFixed(3)) }); }
  }
  cv.addEventListener('pointerdown', function(e) { if (!laserEnabled) return; drawing = true; emit(e); });
  cv.addEventListener('pointermove', function(e) { if (drawing && laserEnabled) emit(e); });
  window.addEventListener('pointerup', function() { drawing = false; });
})();

function nowHHMM() { const d = new Date(); return String(d.getHours()).padStart(2, '0') + ':' + String(d.getMinutes()).padStart(2, '0'); }
function hexOfBuf(buf) { return Array.from(new Uint8Array(buf)).map(b => b.toString(16).padStart(2, '0')).join(''); }
function randHexId(n) { const u = new Uint8Array(n); crypto.getRandomValues(u); return hexOfBuf(u); }

function chatMediaMessage(dir, kind, dataUrl, timeStr) {
  const feed = document.getElementById('chatFeed');
  const empty = feed.querySelector('.chat-empty'); if (empty) empty.remove();
  const wrap = document.createElement('div'); wrap.className = 'chat-msg ' + (dir === 'sent' ? 'sent' : 'recv');
  if (kind === 'img') { const img = document.createElement('img'); img.className = 'chat-img'; img.src = dataUrl; img.alt = 'Shared photo'; wrap.appendChild(img); }
  else { const aud = document.createElement('audio'); aud.className = 'chat-audio'; aud.controls = true; aud.src = dataUrl; wrap.appendChild(aud); }
  const meta = document.createElement('span'); meta.className = 'chat-meta'; meta.textContent = (dir === 'sent' ? 'You' : 'Partner') + ' · ' + timeStr;
  wrap.appendChild(meta); feed.appendChild(wrap);
  while (feed.children.length > 80) feed.firstChild.remove();
  feed.scrollTop = feed.scrollHeight;
}
function triggerChatPhotoPick() { document.getElementById('chatPhotoInput').click(); }
document.getElementById('chatPhotoInput').addEventListener('change', function() { const f = this.files && this.files[0]; this.value = ''; if (f) compressAndSendChatImage(f); });
document.getElementById('clipSlideInput').addEventListener('change', function() { const f = this.files && this.files[0]; this.value = ''; if (f) startClipOrSlideShare(f); });
document.addEventListener('paste', function(e) {
  if (!roomCode) return;
  const items = e.clipboardData && e.clipboardData.items; if (!items) return;
  for (let i = 0; i < items.length; i++) {
    if (items[i].type && items[i].type.startsWith('image/')) { const f = items[i].getAsFile(); if (f) { e.preventDefault(); compressAndSendChatImage(f); return; } }
  }
});
function compressAndSendChatImage(file) {
  const reader = new FileReader();
  reader.onload = function() {
    const img = new Image();
    img.onload = function() {
      const maxDim = 760; let w = img.naturalWidth || 400, h = img.naturalHeight || 300;
      if (w > maxDim || h > maxDim) { const s = maxDim / Math.max(w, h); w = Math.round(w * s); h = Math.round(h * s); }
      const cv = document.createElement('canvas'); cv.width = w; cv.height = h; cv.getContext('2d').drawImage(img, 0, 0, w, h);
      let dUrl = cv.toDataURL('image/webp', 0.72);
      if (!dUrl.startsWith('data:image/webp')) dUrl = cv.toDataURL('image/jpeg', 0.72);
      chatMediaMessage('sent', 'img', dUrl, nowHHMM());
      sendSmallBinaryViaDcOrRelay('img', 'photo.webp', dUrl);
    };
    img.src = reader.result;
  };
  reader.readAsDataURL(file);
}
async function toggleVoiceNoteRecord() {
  const btn = document.getElementById('voiceNoteBtn');
  if (voiceRecorder && voiceRecorder.state === 'recording') { voiceRecorder.stop(); return; }
  if (!navigator.mediaDevices || !navigator.mediaDevices.getUserMedia || typeof MediaRecorder === 'undefined') { chatNotice('Voice note recording unavailable.'); return; }
  try {
    const stream = await navigator.mediaDevices.getUserMedia({ audio: true, video: false });
    const mime = MediaRecorder.isTypeSupported('audio/webm;codecs=opus') ? 'audio/webm;codecs=opus' : '';
    voiceChunks = [];
    voiceRecorder = mime ? new MediaRecorder(stream, { mimeType: mime, audioBitsPerSecond: 24000 }) : new MediaRecorder(stream);
    btn.classList.add('rec');
    voiceRecorder.ondataavailable = function(ev) { if (ev.data && ev.data.size > 0) voiceChunks.push(ev.data); };
    voiceRecorder.onstop = function() {
      btn.classList.remove('rec');
      if (voiceRecTimer) { clearTimeout(voiceRecTimer); voiceRecTimer = null; }
      stream.getTracks().forEach(t => { try { t.stop(); } catch (_) {} });
      const fr = new FileReader();
      fr.onload = function() {
        const dUrl = String(fr.result || '');
        if (dUrl.length > 0 && dUrl.length < 360000) { chatMediaMessage('sent', 'audio', dUrl, nowHHMM()); sendSmallBinaryViaDcOrRelay('audio', 'voice.webm', dUrl); }
        else chatNotice('Voice note too long (keep under 20s).');
      };
      fr.readAsDataURL(new Blob(voiceChunks, { type: voiceRecorder.mimeType || 'audio/webm' }));
    };
    voiceRecorder.start();
    voiceRecTimer = setTimeout(function() { if (voiceRecorder && voiceRecorder.state === 'recording') voiceRecorder.stop(); }, 20000);
  } catch (_) { chatNotice('Microphone permission needed for voice notes.'); }
}
async function sendSmallBinaryViaDcOrRelay(kind, name, dataUrl) {
  if (dataCh && dataCh.readyState === 'open' && dataUrl.length < 240000) {
    try { dataCh.send(JSON.stringify({ t: 'media_blob', kind: kind, name: name, url: dataUrl })); return; } catch (_) {}
  }
  if (!window.go_sendChunk) return;
  const id = randHexId(6), total = Math.ceil(dataUrl.length / WS_CHUNK_RAW);
  for (let i = 0; i < total; i++) {
    window.go_sendChunk(JSON.stringify({ id: id, kind: kind, name: name, i: i, n: total, d: dataUrl.slice(i * WS_CHUNK_RAW, (i + 1) * WS_CHUNK_RAW) }));
    if (i % 4 === 3) await new Promise(r => setTimeout(r, 90));
  }
}
function onRelayChunkPacket(rawPayload) {
  let pkt = null; try { pkt = JSON.parse(rawPayload); } catch (_) { return; }
  if (!pkt || !pkt.id || typeof pkt.i !== 'number' || typeof pkt.n !== 'number' || pkt.n <= 0 || pkt.n > 220) return;
  let rec = wsRelayChunks.get(pkt.id);
  if (!rec) {
    if (wsRelayChunks.size >= 8) wsRelayChunks.delete(wsRelayChunks.keys().next().value);
    rec = { kind: pkt.kind, name: pkt.name || '', n: pkt.n, parts: new Array(pkt.n), got: 0 };
    wsRelayChunks.set(pkt.id, rec);
  }
  if (pkt.i >= 0 && pkt.i < rec.n && rec.parts[pkt.i] === undefined) { rec.parts[pkt.i] = String(pkt.d || ''); rec.got++; }
  if (rec.got === rec.n) {
    wsRelayChunks.delete(pkt.id);
    const full = rec.parts.join('');
    if (rec.kind === 'img' && (full.startsWith('data:image/webp;base64,') || full.startsWith('data:image/jpeg;base64,'))) { chatMediaMessage('recv', 'img', full, nowHHMM()); playSoftChime('chat'); }
    else if (rec.kind === 'audio' && full.startsWith('data:audio/')) { chatMediaMessage('recv', 'audio', full, nowHHMM()); playSoftChime('chat'); }
    else if (rec.kind === 'srt') {
      const a = document.createElement('a'); a.href = URL.createObjectURL(new Blob([full], { type: 'text/plain' }));
      a.download = sanitizeXferFilename(rec.name || 'subtitle.srt') || 'subtitle.srt'; a.click();
      chatNotice('📦 Downloaded subtitle "' + a.download + '"!');
    }
  }
}
window.onRelayChunkPacket = onRelayChunkPacket;

function sanitizeXferFilename(raw) {
  const base = String(raw || 'media.mp4').split(/[\\/]/).pop().replace(/[\x00-\x1f<>:\x22|?*]/g, '_').trim();
  const safe = base || 'media.mp4', dot = safe.lastIndexOf('.');
  const ext = dot >= 0 ? safe.slice(dot).toLowerCase() : '';
  return ALLOWED_XFER_EXTS.has(ext) ? safe.slice(0, 120) : '';
}
function fmtBytes(n) {
  if (n >= 1073741824) return (n / 1073741824).toFixed(2) + ' GB';
  if (n >= 1048576) return (n / 1048576).toFixed(1) + ' MB';
  if (n >= 1024) return Math.round(n / 1024) + ' KB';
  return n + ' B';
}
function openSendFilePicker() { document.getElementById('sendFileInput').click(); }
document.getElementById('sendFileInput').addEventListener('change', async function() {
  const f = this.files && this.files[0]; this.value = ''; if (!f) return;
  const safeName = sanitizeXferFilename(f.name);
  if (!safeName) { chatNotice('Only video (.mkv, .mp4, .mov, .webm, .avi, .ts) & subtitle (.srt, .vtt, .ass) files are allowed.'); return; }
  const ext = safeName.slice(safeName.lastIndexOf('.')).toLowerCase();
  if (SUB_EXTS.has(ext) && f.size <= 2 * 1024 * 1024 && (!dataCh || dataCh.readyState !== 'open')) {
    chatNotice('📦 Sending subtitle "' + safeName + '" via E2EE relay...');
    await sendSmallBinaryViaDcOrRelay('srt', safeName, await f.text());
    chatNotice('✅ Sent subtitle "' + safeName + '"!');
    return;
  }
  ensurePeerConnection(); scheduleNegotiation(false);
  const xferId = randHexId(6);
  activeTxXfer = { id: xferId, file: f, name: safeName, size: f.size, offset: 0, accepted: false, cancelled: false, waitingForDc: false };
  document.getElementById('xferLoadBtn').style.display = 'none';
  showXferBar('⏳ Waiting for partner to accept ' + safeName + ' (' + fmtBytes(f.size) + ')...', 0);
  sendGamePacket('_xfer', { action: 'offer', id: xferId, name: safeName, size: f.size });
});
function toggleXferThrottle() { xferThrottleCallSafe = !xferThrottleCallSafe; document.getElementById('xferSpeedBtn').textContent = xferThrottleCallSafe ? 'Call-Safe' : 'Full Speed'; }
function showXferBar(label, pct) { document.getElementById('xferBar').classList.add('show'); document.getElementById('xferLabel').textContent = label; document.getElementById('xferProgFill').style.width = Math.max(0, Math.min(100, pct)) + '%'; }
function hideXferBar() { document.getElementById('xferBar').classList.remove('show'); }
function loadLastSavedMedia() { if (lastSavedXferPath && window.go_loadSavedMedia) window.go_loadSavedMedia(lastSavedXferPath); }
function cancelActiveTransfer() {
  if (activeTxXfer) { activeTxXfer.cancelled = true; sendGamePacket('_xfer', { action: 'cancel', id: activeTxXfer.id }); activeTxXfer = null; }
  if (activeRxXfer) { const rx = activeRxXfer; activeRxXfer = null; sendGamePacket('_xfer', { action: 'cancel', id: rx.id }); if (window.go_xferFinishSave) window.go_xferFinishSave(rx.id, false); }
  hideXferBar();
}
function handleXferSignaling(pkt) {
  if (pkt.action === 'offer') {
    const safeName = sanitizeXferFilename(pkt.name), size = Number(pkt.size || 0);
    if (!safeName || size <= 0) return;
    pendingRxOffer = { id: String(pkt.id), name: safeName, size: size };
    document.getElementById('xferOfferInfo').textContent = 'Partner wants to send: "' + safeName + '" (' + fmtBytes(size) + ')';
    document.getElementById('xferConsentModal').classList.add('open');
    requestAnimationFrame(reportVlcViewport); playSoftChime('turn');
  } else if (pkt.action === 'accept' && activeTxXfer && pkt.id === activeTxXfer.id) {
    activeTxXfer.accepted = true; activeTxXfer.offset = Math.max(0, Math.min(activeTxXfer.size, Number(pkt.offset || 0)));
    pumpFileTransferLoop();
  } else if (pkt.action === 'reject' && activeTxXfer && pkt.id === activeTxXfer.id) {
    chatNotice('Partner declined file "' + activeTxXfer.name + '".'); activeTxXfer = null; hideXferBar();
  } else if (pkt.action === 'cancel') {
    if (activeTxXfer && pkt.id === activeTxXfer.id) { activeTxXfer.cancelled = true; activeTxXfer = null; }
    if (activeRxXfer && pkt.id === activeRxXfer.id) { const r = activeRxXfer; activeRxXfer = null; if (window.go_xferFinishSave) window.go_xferFinishSave(r.id, false); }
    hideXferBar(); chatNotice('File transfer cancelled.');
  }
}
function rejectIncomingTransfer() {
  document.getElementById('xferConsentModal').classList.remove('open');
  requestAnimationFrame(reportVlcViewport);
  if (pendingRxOffer) { sendGamePacket('_xfer', { action: 'reject', id: pendingRxOffer.id }); pendingRxOffer = null; }
}
async function acceptIncomingTransfer() {
  document.getElementById('xferConsentModal').classList.remove('open');
  requestAnimationFrame(reportVlcViewport);
  const offer = pendingRxOffer; if (!offer) return;
  if (!localXferApiToken && window.go_getXferToken) { try { localXferApiToken = await window.go_getXferToken(); } catch (_) {} }
  if (window.go_xferBeginSave) window.go_xferBeginSave(offer.id, offer.name, offer.size);
}
function onGoXferBeginResult(rawJson) {
  const offer = pendingRxOffer; pendingRxOffer = null;
  let res = null; try { res = JSON.parse(rawJson); } catch (_) { return; }
  if (!offer || !res || !res.ok) { if (offer) sendGamePacket('_xfer', { action: 'reject', id: offer.id }); return; }
  const resumeOffset = Number(res.offset || 0);
  activeRxXfer = { id: offer.id, name: offer.name, size: offer.size, path: String(res.path || ''), received: resumeOffset, blockBuf: [], blockBytes: 0, writeChain: Promise.resolve() };
  document.getElementById('xferLoadBtn').style.display = 'none';
  ensurePeerConnection();
  showXferBar('📥 Saving ' + offer.name + ' (' + Math.round((resumeOffset / offer.size) * 100) + '%)', Math.round((resumeOffset / offer.size) * 100));
  sendGamePacket('_xfer', { action: 'accept', id: offer.id, offset: resumeOffset });
}
window.onGoXferBeginResult = onGoXferBeginResult;

async function pumpFileTransferLoop() {
  const tx = activeTxXfer; if (!tx || tx.cancelled || !tx.accepted) return;
  if (!dataCh || dataCh.readyState !== 'open') { tx.waitingForDc = true; showXferBar('⏳ Connecting P2P channel for ' + tx.name + '...', Math.round((tx.offset / tx.size) * 100)); scheduleNegotiation(false); return; }
  tx.waitingForDc = false;
  let blockChunks = [], blockBytes = 0;
  while (tx === activeTxXfer && !tx.cancelled && tx.offset < tx.size) {
    if (!dataCh || dataCh.readyState !== 'open') { tx.waitingForDc = true; return; }
    if (dataCh.bufferedAmount > 524288) { await new Promise(r => setTimeout(r, 25)); continue; }
    const end = Math.min(tx.size, tx.offset + DC_CHUNK_SIZE);
    const ab = await tx.file.slice(tx.offset, end).arrayBuffer();
    const u8 = new Uint8Array(ab);
    dataCh.send(ab); tx.offset = end;
    blockChunks.push(u8); blockBytes += u8.length;
    if (blockBytes >= BLOCK_SIZE || tx.offset === tx.size) {
      const merged = new Uint8Array(blockBytes); let pos = 0;
      blockChunks.forEach(c => { merged.set(c, pos); pos += c.length; });
      const hashHex = hexOfBuf(await crypto.subtle.digest('SHA-256', merged));
      dataCh.send(JSON.stringify({ t: 'xfer_blk', id: tx.id, hash: hashHex, off: tx.offset }));
      blockChunks = []; blockBytes = 0;
    }
    const pct = Math.round((tx.offset / tx.size) * 100);
    showXferBar('📤 Sending ' + tx.name + ' (' + pct + '% · ' + fmtBytes(tx.offset) + ')', pct);
    if (xferThrottleCallSafe && (camWanted || micWanted || shareMode)) await new Promise(r => setTimeout(r, 8));
  }
  if (tx === activeTxXfer && !tx.cancelled && tx.offset >= tx.size) {
    dataCh.send(JSON.stringify({ t: 'xfer_done', id: tx.id }));
    chatNotice('✅ Sent "' + tx.name + '" (' + fmtBytes(tx.size) + ')!');
    activeTxXfer = null; hideXferBar(); playSoftChime('win');
  }
}
function handleDataChannelJson(msg) {
  if (msg.t === 'media_blob') {
    if (msg.kind === 'img' && (String(msg.url).startsWith('data:image/webp') || String(msg.url).startsWith('data:image/jpeg'))) { chatMediaMessage('recv', 'img', msg.url, nowHHMM()); playSoftChime('chat'); }
    else if (msg.kind === 'audio' && String(msg.url).startsWith('data:audio/')) { chatMediaMessage('recv', 'audio', msg.url, nowHHMM()); playSoftChime('chat'); }
    return;
  }
  if (msg.t === 'xfer_blk' && activeRxXfer && msg.id === activeRxXfer.id) {
    const rx = activeRxXfer;
    rx.writeChain = rx.writeChain.then(async function() {
      const merged = new Uint8Array(rx.blockBytes); let pos = 0;
      rx.blockBuf.forEach(c => { merged.set(c, pos); pos += c.length; });
      const h = hexOfBuf(await crypto.subtle.digest('SHA-256', merged));
      rx.blockBuf = []; rx.blockBytes = 0;
      if (h !== msg.hash) { chatNotice('⚠️ Checksum mismatch on "' + rx.name + '". Aborting.'); cancelActiveTransfer(); }
    });
    return;
  }
  if (msg.t === 'xfer_done' && activeRxXfer && msg.id === activeRxXfer.id) {
    const rx = activeRxXfer; activeRxXfer = null;
    rx.writeChain.then(async function() {
      let fin = { ok: false };
      if (window.go_xferFinishSave) { try { fin = JSON.parse(await window.go_xferFinishSave(rx.id, true)); } catch (_) {} }
      if (fin && fin.ok) {
        lastSavedXferPath = String(fin.path || rx.path || '');
        showXferBar('✅ Saved: ' + rx.name, 100);
        document.getElementById('xferLoadBtn').style.display = 'inline-block';
        chatNotice('✅ Saved "' + rx.name + '" to disk! Click 🎬 Load on the transfer bar anytime to watch.');
        playSoftChime('win');
      } else { hideXferBar(); chatNotice('⚠️ Could not finalize file save.'); }
    });
  }
}
function handleDataChannelBinary(u8) {
  const rx = activeRxXfer; if (!rx) return;
  if (rx.received + u8.length > rx.size) { chatNotice('⚠️ File exceeded declared size. Aborting.'); cancelActiveTransfer(); return; }
  rx.received += u8.length; rx.blockBuf.push(u8); rx.blockBytes += u8.length;
  const pct = Math.round((rx.received / rx.size) * 100);
  showXferBar('📥 Saving ' + rx.name + ' (' + pct + '% · ' + fmtBytes(rx.received) + ')', pct);
  const copy = u8.slice();
  rx.writeChain = rx.writeChain.then(async function() {
    const resp = await fetch('/api/xfer/chunk?id=' + encodeURIComponent(rx.id), { method: 'POST', headers: { 'X-CloseBy-Token': localXferApiToken }, body: copy });
    if (!resp.ok) throw new Error('disk write failed');
  }).catch(function() { cancelActiveTransfer(); });
}
window.addEventListener('online', function() {
  if (roomCode && !handoffStandby) { if (window.go_reconnectRelay) window.go_reconnectRelay(); triggerIceRestart(); }
});
if (navigator.connection && navigator.connection.addEventListener) {
  navigator.connection.addEventListener('change', function() { if (roomCode && pc && (camWanted || micWanted || shareMode)) triggerIceRestart(); });
}

// Boot UI subsystems
document.getElementById('rxCapSel').value = partnerRxCap;
document.getElementById('turnUrlIn').value = loadLocalStr('closeby_turn_url', '');
document.getElementById('turnUserIn').value = loadLocalStr('closeby_turn_user', '');
document.getElementById('turnPassIn').value = loadLocalStr('closeby_turn_pass', '');
applySavedLayoutAndVolumes();
initEmojiPickerUI();
resetAllArenaGames();
</script>
</body>
</html>`


