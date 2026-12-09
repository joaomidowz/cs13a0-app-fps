package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const createNoWindow = 0x08000000

var (
	kernel32                 = windows.NewLazySystemDLL("kernel32.dll")
	user32                   = windows.NewLazySystemDLL("user32.dll")
	procGlobalMemoryStatusEx = kernel32.NewProc("GlobalMemoryStatusEx")
	procGetDpiForSystem      = user32.NewProc("GetDpiForSystem")
	procGetSystemMetrics     = user32.NewProc("GetSystemMetrics")
	procGetExtendedTcpTable  = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")
)

// hiddenCmd roda um programa de linha de comando (powercfg, taskkill) sem piscar janela preta.
func hiddenCmd(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	return cmd
}

func knownFolder(id *windows.KNOWNFOLDERID, fallbackEnv string) string {
	if p, err := windows.KnownFolderPath(id, 0); err == nil && p != "" {
		return p
	}
	return os.Getenv(fallbackEnv)
}

// appDataDir é %LOCALAPPDATA%\CS13A0Client: backup dos ajustes, log e último benchmark.
func appDataDir() string {
	dir := filepath.Join(knownFolder(windows.FOLDERID_LocalAppData, "LOCALAPPDATA"), "CS13A0Client")
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

// resultsDir é Documentos\CS13A0 Client: os relatórios ficam onde o usuário acha fácil.
func resultsDir() string {
	return filepath.Join(knownFolder(windows.FOLDERID_Documents, "USERPROFILE"), "CS13A0 Client")
}

func shellOpen(target string) error {
	verb, _ := windows.UTF16PtrFromString("open")
	file, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, file, nil, nil, windows.SW_SHOWNORMAL)
}

func messageBox(title, text string, flags uint32) int32 {
	t, _ := windows.UTF16PtrFromString(title)
	m, _ := windows.UTF16PtrFromString(text)
	ret, _ := windows.MessageBox(0, m, t, flags)
	return ret
}

// windowSize converte um tamanho pensado para 100% de escala para pixels reais e garante que
// a janela caiba na tela (notebook 1366×768 com 125%, por exemplo).
func windowSize(w, h uint) (uint, uint) {
	dpi := uintptr(96)
	if procGetDpiForSystem.Find() == nil {
		if d, _, _ := procGetDpiForSystem.Call(); d > 0 {
			dpi = d
		}
	}
	w, h = w*uint(dpi)/96, h*uint(dpi)/96
	const smCxFullscreen, smCyFullscreen = 16, 17
	sw, _, _ := procGetSystemMetrics.Call(smCxFullscreen)
	sh, _, _ := procGetSystemMetrics.Call(smCyFullscreen)
	if sw > 0 && w > uint(sw)*94/100 {
		w = uint(sw) * 94 / 100
	}
	if sh > 0 && h > uint(sh)*94/100 {
		h = uint(sh) * 94 / 100
	}
	return w, h
}

type memoryStatusEx struct {
	Length, MemoryLoad                       uint32
	TotalPhys, AvailPhys                     uint64
	TotalPageFile, AvailPageFile             uint64
	TotalVirtual, AvailVirtual, AvailExtVirt uint64
}

func totalRAM() uint64 {
	var m memoryStatusEx
	m.Length = uint32(unsafe.Sizeof(m))
	if r, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&m))); r == 0 {
		return 0
	}
	return m.TotalPhys
}

// ---------- processos ----------

func findProcess(exe string) (uint32, bool) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0, false
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		if strings.EqualFold(windows.UTF16ToString(pe.ExeFile[:]), exe) {
			return pe.ProcessID, true
		}
	}
	return 0, false
}

// waitProcess espera o processo aparecer: o -applaunch da Steam leva alguns segundos.
func waitProcess(ctx context.Context, exe string, timeout time.Duration) (uint32, error) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if pid, ok := findProcess(exe); ok {
			return pid, nil
		}
		select {
		case <-ctx.Done():
			return 0, errors.New("cancelado")
		case <-time.After(2 * time.Second):
		}
	}
	return 0, fmt.Errorf("o CS2 não abriu em %d minutos", int(timeout.Minutes()))
}

type proc struct {
	h   windows.Handle
	pid uint32
}

func openProc(pid uint32) (*proc, error) {
	const full = windows.PROCESS_SET_INFORMATION | windows.PROCESS_QUERY_LIMITED_INFORMATION | windows.SYNCHRONIZE | windows.PROCESS_TERMINATE
	h, err := windows.OpenProcess(full, false, pid)
	if err != nil {
		// Algum anti-cheat pode negar parte dos direitos; só esperar o jogo fechar já basta.
		h, err = windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	}
	if err != nil {
		return nil, err
	}
	return &proc{h: h, pid: pid}, nil
}

func (p *proc) close() { windows.CloseHandle(p.h) }

func (p *proc) setHighPriority() error {
	return windows.SetPriorityClass(p.h, windows.HIGH_PRIORITY_CLASS)
}

func (p *proc) exited(wait time.Duration) bool {
	ev, err := windows.WaitForSingleObject(p.h, uint32(wait.Milliseconds()))
	return err == nil && ev == windows.WAIT_OBJECT_0
}

// commandLine devolve a linha de comando com que o processo foi aberto (para conferir se a Steam
// repassou as opções do app).
func (p *proc) commandLine() (string, error) {
	buf := make([]byte, 64<<10)
	var n uint32
	if err := windows.NtQueryInformationProcess(p.h, windows.ProcessCommandLineInformation, unsafe.Pointer(&buf[0]), uint32(len(buf)), &n); err != nil {
		return "", err
	}
	return (*windows.NTUnicodeString)(unsafe.Pointer(&buf[0])).String(), nil
}

// stop espera até "grace" o CS2 fechar sozinho (comando quit); se não fechar, pede (como clicar
// no X) e, em último caso, encerra à força.
func (p *proc) stop(grace time.Duration) {
	if p.exited(grace) {
		return
	}
	_ = hiddenCmd("taskkill", "/PID", strconv.Itoa(int(p.pid))).Run()
	if !p.exited(20 * time.Second) {
		_ = windows.TerminateProcess(p.h, 1)
		p.exited(10 * time.Second)
	}
}

// tcpListeners lista as portas TCP (IPv4) que o processo abriu para escuta. Serve para achar onde
// o console do CS2 está, e para o diagnóstico dizer se ele abriu alguma porta.
func tcpListeners(pid uint32) []tcpListener {
	const afInet, tcpTableOwnerPidListener = 2, 3
	type row struct{ State, LocalAddr, LocalPort, RemoteAddr, RemotePort, Pid uint32 }
	var size uint32
	procGetExtendedTcpTable.Call(0, uintptr(unsafe.Pointer(&size)), 0, afInet, tcpTableOwnerPidListener, 0)
	if size == 0 {
		return nil
	}
	buf := make([]byte, size+4096) // folga: a tabela pode crescer entre as duas chamadas
	size = uint32(len(buf))
	if r, _, _ := procGetExtendedTcpTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, afInet, tcpTableOwnerPidListener, 0); r != 0 {
		return nil
	}
	n := *(*uint32)(unsafe.Pointer(&buf[0]))
	rowSize := unsafe.Sizeof(row{})
	var out []tcpListener
	for i := uintptr(0); i < uintptr(n); i++ {
		off := 4 + i*rowSize
		if off+rowSize > uintptr(len(buf)) {
			break
		}
		r := (*row)(unsafe.Pointer(&buf[off]))
		if r.Pid != pid {
			continue
		}
		// Endereço e porta vêm na ordem de bytes da rede.
		ip := net.IPv4(byte(r.LocalAddr), byte(r.LocalAddr>>8), byte(r.LocalAddr>>16), byte(r.LocalAddr>>24))
		port := int(r.LocalPort&0xff)<<8 | int(r.LocalPort>>8&0xff)
		out = append(out, tcpListener{IP: ip.String(), Port: port})
	}
	return out
}

// ---------- registro (sempre HKEY_CURRENT_USER: não precisa de administrador) ----------

func readRegBackup(key, name, kind string) regBackup {
	b := regBackup{Key: key, Name: name, Kind: kind}
	k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.QUERY_VALUE)
	if err != nil {
		return b
	}
	defer k.Close()
	if kind == "dword" {
		if v, _, err := k.GetIntegerValue(name); err == nil {
			b.Existed, b.DWord = true, uint32(v)
		}
	} else if v, _, err := k.GetStringValue(name); err == nil {
		b.Existed, b.Str = true, v
	}
	return b
}

func writeReg(key, name, kind string, dword uint32, str string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, key, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if kind == "dword" {
		return k.SetDWordValue(name, dword)
	}
	return k.SetStringValue(name, str)
}

func restoreReg(b regBackup) error {
	if b.Existed {
		return writeReg(b.Key, b.Name, b.Kind, b.DWord, b.Str)
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, b.Key, registry.SET_VALUE)
	if err != nil {
		return nil // a chave nem existe: nada a desfazer
	}
	defer k.Close()
	if err := k.DeleteValue(b.Name); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}
