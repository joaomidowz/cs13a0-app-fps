package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	comdlg32             = windows.NewLazySystemDLL("comdlg32.dll")
	procGetOpenFileNameW = comdlg32.NewProc("GetOpenFileNameW")
	procOpenClipboard    = user32.NewProc("OpenClipboard")
	procEmptyClipboard   = user32.NewProc("EmptyClipboard")
	procSetClipboardData = user32.NewProc("SetClipboardData")
	procCloseClipboard   = user32.NewProc("CloseClipboard")
	procGlobalAlloc      = kernel32.NewProc("GlobalAlloc")
	procGlobalLock       = kernel32.NewProc("GlobalLock")
	procGlobalUnlock     = kernel32.NewProc("GlobalUnlock")
	procRtlMoveMemory    = kernel32.NewProc("RtlMoveMemory")
)

// OPENFILENAMEW do Windows (152 bytes em 64 bits).
type openFileName struct {
	StructSize    uint32
	Owner         uintptr
	Instance      uintptr
	Filter        *uint16
	CustomFilter  *uint16
	MaxCustFilter uint32
	FilterIndex   uint32
	File          *uint16
	MaxFile       uint32
	FileTitle     *uint16
	MaxFileTitle  uint32
	InitialDir    *uint16
	Title         *uint16
	Flags         uint32
	FileOffset    uint16
	FileExtension uint16
	DefExt        *uint16
	CustData      uintptr
	Hook          uintptr
	TemplateName  *uint16
	Reserved      uintptr
	Reserved2     uint32
	FlagsEx       uint32
}

var _ = [1]struct{}{}[unsafe.Sizeof(openFileName{})-152]

// pickDemoFile abre a janela "Abrir" do Windows. Devolve "" se a pessoa cancelar.
func pickDemoFile(owner uintptr, initialDir string) string {
	filter := utf16.Encode([]rune("Demos do CS2 (.dem, .zst, .gz)\x00*.dem;*.zst;*.gz;*.bz2\x00Todos os arquivos\x00*.*\x00\x00"))
	buf := make([]uint16, 4096)
	title, _ := windows.UTF16PtrFromString("Abrir demo do CS2")
	ofn := openFileName{
		Owner: owner, Filter: &filter[0], File: &buf[0], MaxFile: uint32(len(buf)), Title: title,
		Flags: 0x1000 | 0x800 | 0x80000 | 0x8, // arquivo existe, pasta existe, estilo Explorer, não muda a pasta atual
	}
	ofn.StructSize = uint32(unsafe.Sizeof(ofn))
	if initialDir != "" {
		ofn.InitialDir, _ = windows.UTF16PtrFromString(initialDir)
	}
	if r, _, _ := procGetOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn))); r == 0 {
		return ""
	}
	return windows.UTF16ToString(buf)
}

func setClipboard(owner uintptr, text string) error {
	if r, _, err := procOpenClipboard.Call(owner); r == 0 {
		return fmt.Errorf("área de transferência ocupada: %v", err)
	}
	defer procCloseClipboard.Call()
	procEmptyClipboard.Call()
	u := utf16.Encode([]rune(text + "\x00"))
	const gmemMoveable, cfUnicodeText = 0x0002, 13
	h, _, err := procGlobalAlloc.Call(gmemMoveable, uintptr(len(u)*2))
	if h == 0 {
		return err
	}
	p, _, _ := procGlobalLock.Call(h)
	if p == 0 {
		return errors.New("não deu para preparar o texto")
	}
	procRtlMoveMemory.Call(p, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)*2)) // memória do Windows: copia sem virar ponteiro Go
	procGlobalUnlock.Call(h)
	if r, _, err := procSetClipboardData.Call(cfUnicodeText, h); r == 0 {
		return err
	}
	return nil
}

// ---------- estado da aba Estudo de demo ----------

type DemoStatus struct {
	State    string       `json:"state"` // "", "loading", "ready", "error"
	Progress float64      `json:"progress"`
	File     string       `json:"file"`
	Map      string       `json:"map"`
	Players  []DemoPlayer `json:"players"`
	Rounds   []DemoRound  `json:"rounds"`
	Error    string       `json:"error"`
}

func (a *App) DemoOpen() error {
	a.mu.Lock()
	if a.demoStatus.State == "loading" {
		a.mu.Unlock()
		return errors.New("Já tem uma demo carregando.")
	}
	env := a.env
	a.mu.Unlock()

	dir := ""
	if env.CS2Exe != "" { // as demos das partidas oficiais ficam em game\csgo\replays
		if d := filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(env.CS2Exe))), "csgo", "replays"); fileExists(d) {
			dir = d
		}
	}
	if dir == "" {
		dir = filepath.Join(knownFolder(windows.FOLDERID_Downloads, "USERPROFILE"))
	}
	path := pickDemoFile(a.hwnd, dir)
	if path == "" {
		return nil
	}
	a.mu.Lock()
	a.demo = nil
	a.demoStatus = DemoStatus{State: "loading", File: filepath.Base(path)}
	a.mu.Unlock()

	go func() {
		start := time.Now()
		d, err := parseDemo(path, func(p float64) {
			a.mu.Lock()
			a.demoStatus.Progress = p
			a.mu.Unlock()
		})
		a.mu.Lock()
		defer a.mu.Unlock()
		if err != nil {
			log.Printf("demo %s: %v", path, err)
			a.demoStatus = DemoStatus{State: "error", File: filepath.Base(path), Error: err.Error()}
			return
		}
		log.Printf("demo %s: %s, %d rounds, %d tiros, %d granadas em %v", path, d.Map, len(d.Rounds), len(d.Shots), len(d.Nades), time.Since(start).Round(time.Millisecond))
		a.demo = d
		a.demoStatus = DemoStatus{State: "ready", Progress: 1, File: filepath.Base(path), Map: d.Map, Players: d.Players, Rounds: d.Rounds}
	}()
	return nil
}

func (a *App) DemoTimeline(slot, round int) (*DemoTimeline, error) {
	a.mu.Lock()
	d := a.demo
	a.mu.Unlock()
	if d == nil {
		return nil, errors.New("Abra uma demo primeiro.")
	}
	return d.timeline(slot, round)
}

func (a *App) DemoNades() []DemoNade {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.demo == nil {
		return nil
	}
	return a.demo.Nades
}

func (a *App) Copy(text string) error { return setClipboard(a.hwnd, text) }

// ---------- biblioteca de granadas (fica salva entre usos) ----------

type SavedNade struct {
	DemoNade
	Key   string `json:"key"`
	Saved string `json:"saved"`
}

func libraryFile() string { return filepath.Join(appDataDir(), "biblioteca-granadas.json") }

func loadLibrary() []SavedNade {
	b, err := os.ReadFile(libraryFile())
	if err != nil {
		return nil
	}
	var lib []SavedNade
	_ = json.Unmarshal(b, &lib)
	return lib
}

func saveLibrary(lib []SavedNade) error {
	b, err := json.MarshalIndent(lib, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(libraryFile(), b, 0o644)
}

func (a *App) LibraryList() []SavedNade { return loadLibrary() }

func (a *App) LibrarySave(n DemoNade) error {
	lib := loadLibrary()
	key := fmt.Sprintf("%s|%s|%.0f|%.0f|%.0f|%.1f|%.1f", strings.ToLower(n.Map), n.Type, n.From[0], n.From[1], n.From[2], n.Pitch, n.Yaw)
	for _, s := range lib {
		if s.Key == key {
			return errors.New("Essa granada já está na biblioteca.")
		}
	}
	lib = append(lib, SavedNade{DemoNade: n, Key: key, Saved: time.Now().Format("02/01/2006")})
	return saveLibrary(lib)
}

func (a *App) LibraryDelete(key string) error {
	lib := loadLibrary()
	out := lib[:0]
	for _, s := range lib {
		if s.Key != key {
			out = append(out, s)
		}
	}
	return saveLibrary(out)
}
