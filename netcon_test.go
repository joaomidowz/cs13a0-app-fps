package main

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

// fakeCS2 imita o console do CS2 pela porta: escreve o boot, e reage ao map_workshop.
type fakeCS2 struct {
	ignoreFirstMap   bool // o primeiro map_workshop chega cedo demais e some
	resultOnlyOnExit bool // o resumo só sai no disconnect
	noResult         bool
	commands         chan string
}

func (f *fakeCS2) serve(t *testing.T, l net.Listener) {
	conn, err := l.Accept()
	if err != nil {
		return
	}
	defer conn.Close()
	w := func(s string) { fmt.Fprint(conn, s+"\r\n") }
	w("[Startup] Loading...")
	w("[Panorama] main menu ready")
	sc := bufio.NewScanner(conn)
	maps := 0
	for sc.Scan() {
		cmd := strings.TrimSpace(sc.Text())
		f.commands <- cmd
		switch {
		case strings.HasPrefix(cmd, "map_workshop "):
			maps++
			if f.ignoreFirstMap && maps == 1 {
				continue
			}
			w("[Workshop] Mounting addon 3240880604")
			w("[HostStateManager] OnSwitchLoopModeFinished( game : success )")
			if !f.resultOnlyOnExit && !f.noResult {
				w("[VProf] FPS: Avg=300.5, P1=120.2")
			}
		case cmd == "disconnect":
			if f.resultOnlyOnExit {
				w("[VProf] FPS: Avg=250.0, P1=99.0")
			}
		}
	}
}

var fastTimings = benchTimings{
	menuMin: 50 * time.Millisecond, menuQuiet: 50 * time.Millisecond, menuMax: time.Second,
	loadFirst: 300 * time.Millisecond, loadMax: time.Second,
	run: 300 * time.Millisecond, afterDisconnect: 500 * time.Millisecond,
}

func runFake(t *testing.T, f *fakeCS2) (float64, float64, error, []string) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	f.commands = make(chan string, 16)
	go f.serve(t, l)
	port := l.Addr().(*net.TCPAddr).Port
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	c, err := dialGameConsole(context.Background(), func() []string { return []string{addr} }, 2*time.Second, func() bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	defer c.close()
	avg, p1, err := runBenchmarkMap(context.Background(), c, func(string) {}, fastTimings)
	var cmds []string
	for {
		select {
		case cmd := <-f.commands:
			cmds = append(cmds, cmd)
			continue
		default:
		}
		break
	}
	return avg, p1, err, cmds
}

func TestNetconBenchmarkHappyPath(t *testing.T) {
	avg, p1, err, cmds := runFake(t, &fakeCS2{})
	if err != nil || avg != 300.5 || p1 != 120.2 {
		t.Fatalf("got %v %v %v", avg, p1, err)
	}
	if len(cmds) != 1 || cmds[0] != "map_workshop 3240880604" {
		t.Fatalf("commands = %q", cmds)
	}
}

func TestNetconBenchmarkResendsIgnoredCommand(t *testing.T) {
	avg, _, err, cmds := runFake(t, &fakeCS2{ignoreFirstMap: true})
	if err != nil || avg != 300.5 {
		t.Fatalf("got %v %v", avg, err)
	}
	if len(cmds) != 2 {
		t.Fatalf("expected the map command twice, got %q", cmds)
	}
}

func TestNetconBenchmarkResultOnDisconnect(t *testing.T) {
	avg, p1, err, cmds := runFake(t, &fakeCS2{resultOnlyOnExit: true})
	if err != nil || avg != 250 || p1 != 99 {
		t.Fatalf("got %v %v %v", avg, p1, err)
	}
	if cmds[len(cmds)-1] != "disconnect" {
		t.Fatalf("expected a disconnect, got %q", cmds)
	}
}

func TestNetconBenchmarkNoResult(t *testing.T) {
	_, _, err, _ := runFake(t, &fakeCS2{noResult: true})
	if err == nil {
		t.Fatal("expected an error when the map never prints a result")
	}
}

func TestDialGivesUpWhenGameCloses(t *testing.T) {
	port, err := freePort()
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	addrs := func() []string { return []string{fmt.Sprintf("127.0.0.1:%d", port)} }
	_, err = dialGameConsole(context.Background(), addrs, time.Minute, func() bool { return false })
	if err == nil || time.Since(start) > 5*time.Second {
		t.Fatalf("err=%v after %v", err, time.Since(start))
	}
}

func TestConsolePortSkipsBusyPort(t *testing.T) {
	first, err := consolePort()
	if err != nil {
		t.Fatal(err)
	}
	if first < 2121 || first > 2140 {
		t.Fatalf("port %d out of range", first)
	}
	// Ocupa a porta escolhida: a próxima escolha tem que ser outra.
	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", first))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	second, err := consolePort()
	if err != nil {
		t.Fatal(err)
	}
	if second == first {
		t.Fatalf("picked busy port %d again", first)
	}
}

func TestConsoleAddrsPrefersWhereTheGameListens(t *testing.T) {
	got := consoleAddrs([]tcpListener{{"10.0.0.7", 27015}, {"192.168.0.33", 2121}}, 2121)
	if len(got) < 3 || got[0] != "192.168.0.33:2121" || got[1] != "127.0.0.1:2121" || got[2] != "[::1]:2121" {
		t.Fatalf("addrs = %q", got)
	}
	for _, a := range got {
		if strings.Contains(a, "27015") {
			t.Fatalf("unrelated listener port leaked: %q", got)
		}
	}
	if got := consoleAddrs([]tcpListener{{"0.0.0.0", 2121}}, 2121); got[0] != "127.0.0.1:2121" {
		t.Fatalf("wildcard listener should map to loopback first: %q", got)
	}
}

func TestDialFindsConsoleOnSecondAddress(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		if c, err := l.Accept(); err == nil {
			defer c.Close()
			time.Sleep(200 * time.Millisecond)
		}
	}()
	dead, _ := freePort()
	addrs := func() []string { return []string{fmt.Sprintf("127.0.0.1:%d", dead), l.Addr().String()} }
	c, err := dialGameConsole(context.Background(), addrs, 3*time.Second, func() bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	defer c.close()
	if c.addr != l.Addr().String() {
		t.Fatalf("connected to %s", c.addr)
	}
}
