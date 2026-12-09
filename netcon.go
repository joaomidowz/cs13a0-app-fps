package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// gameConsole é o console do CS2 pela porta local aberta com -netconport: os comandos entram
// como linhas de texto e tudo que o console escreve volta pela mesma conexão. Não depende de
// foco de janela nem de teclado, então funciona igual em qualquer PC.
type gameConsole struct {
	conn  net.Conn
	addr  string // onde conectou (vai para o app.log)
	sendM sync.Mutex
	lines chan string

	logM sync.Mutex
	log  strings.Builder // tudo que o console escreveu (para achar o resultado e para diagnóstico)
}

var (
	errConsoleClosed = errors.New("o console do CS2 fechou")
	errConsoleWait   = errors.New("tempo esgotado esperando o CS2")

	// O CS2 escreve isto quando termina de carregar um mapa.
	mapLoadedRe = regexp.MustCompile(`(?i)OnSwitchLoopModeFinished\(\s*game\s*:\s*success\s*\)`)
)

// freePort pede ao sistema uma porta livre só para este teste, para não esbarrar em outro programa.
func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// consolePort escolhe uma porta baixa e livre para o console do CS2. Os programas que já conversam
// com o CS2 assim usam portas como 2020 e 2121; portas altas (acima de 32767) podem não funcionar.
func consolePort() (int, error) {
	for p := 2121; p <= 2140; p++ {
		addr := fmt.Sprintf("127.0.0.1:%d", p)
		if c, err := net.DialTimeout("tcp", addr, 300*time.Millisecond); err == nil {
			c.Close() // já tem alguém escutando nela
			continue
		}
		if l, err := net.Listen("tcp", addr); err == nil {
			l.Close()
			return p, nil
		}
	}
	return 0, errors.New("nenhuma porta livre entre 2121 e 2140")
}

// tcpListener é uma porta TCP aberta para escuta por um processo.
type tcpListener struct {
	IP   string
	Port int
}

// consoleAddrs monta os endereços onde tentar o console do CS2. A engine abre a porta no IP de
// rede do PC (não necessariamente em 127.0.0.1), então vale, nesta ordem: onde o próprio CS2 está
// escutando, o endereço local (IPv4 e IPv6) e os IPs das placas de rede.
func consoleAddrs(listeners []tcpListener, port int) []string {
	seen := map[string]bool{}
	var out []string
	add := func(ip string) {
		a := net.JoinHostPort(ip, strconv.Itoa(port))
		if !seen[a] {
			seen[a] = true
			out = append(out, a)
		}
	}
	for _, l := range listeners {
		if l.Port != port {
			continue
		}
		if l.IP == "0.0.0.0" || l.IP == "::" {
			add("127.0.0.1")
		} else {
			add(l.IP)
		}
	}
	add("127.0.0.1")
	add("::1")
	ifaces, _ := net.Interfaces()
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && !ipn.IP.IsLinkLocalUnicast() {
				add(ipn.IP.String())
			}
		}
	}
	return out
}

// dialGameConsole tenta conectar até o CS2 abrir a porta (ela abre alguns segundos depois do
// processo). "addrs" é chamada a cada tentativa, porque o lugar onde o jogo escuta pode mudar.
func dialGameConsole(ctx context.Context, addrs func() []string, wait time.Duration, alive func() bool) (*gameConsole, error) {
	deadline := time.Now().Add(wait)
	var lastErr error
	for {
		for _, addr := range addrs() {
			d := net.Dialer{Timeout: 500 * time.Millisecond}
			conn, err := d.DialContext(ctx, "tcp", addr)
			if err == nil {
				c := &gameConsole{conn: conn, addr: addr, lines: make(chan string, 8192)}
				go c.read()
				return c, nil
			}
			lastErr = err
		}
		switch {
		case ctx.Err() != nil:
			return nil, ctx.Err()
		case !alive():
			return nil, errors.New("o CS2 fechou antes de abrir o console")
		case time.Now().After(deadline):
			return nil, fmt.Errorf("o console do CS2 não abriu: %v", lastErr)
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
}

func (c *gameConsole) read() {
	sc := bufio.NewScanner(c.conn)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		c.logM.Lock()
		c.log.WriteString(line)
		c.log.WriteByte('\n')
		c.logM.Unlock()
		select {
		case c.lines <- line:
		default: // ninguém esperando: a linha fica só no log
		}
	}
	close(c.lines)
}

func (c *gameConsole) send(cmd string) error {
	c.sendM.Lock()
	defer c.sendM.Unlock()
	_ = c.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_, err := io.WriteString(c.conn, cmd+"\n")
	return err
}

func (c *gameConsole) text() string {
	c.logM.Lock()
	defer c.logM.Unlock()
	return c.log.String()
}

func (c *gameConsole) close() { _ = c.conn.Close() }

// waitFor espera uma linha que satisfaça match.
func (c *gameConsole) waitFor(ctx context.Context, timeout time.Duration, match func(string) bool) (string, error) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case line, ok := <-c.lines:
			if !ok {
				return "", errConsoleClosed
			}
			if match(line) {
				return line, nil
			}
		case <-timer.C:
			return "", errConsoleWait
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
}

// waitQuiet espera o console ficar "quiet" sem escrever nada (o jogo terminou de carregar o menu),
// com um mínimo e um máximo de espera.
func (c *gameConsole) waitQuiet(ctx context.Context, minWait, quiet, maxWait time.Duration) error {
	start, last := time.Now(), time.Now()
	for time.Since(start) < maxWait {
		if time.Since(start) >= minWait && time.Since(last) >= quiet {
			return nil
		}
		select {
		case _, ok := <-c.lines:
			if !ok {
				return errConsoleClosed
			}
			last = time.Now()
		case <-time.After(250 * time.Millisecond):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

func isResultLine(line string) bool {
	_, _, ok := parseBenchResult(line)
	return ok
}

func mentionsWorkshop(line string) bool {
	l := strings.ToLower(line)
	return strings.Contains(l, workshopID) || strings.Contains(l, "workshop")
}

// runBenchmarkMap entra no mapa de benchmark pelo console e espera o resultado. "note" atualiza
// o texto que aparece na tela.
func runBenchmarkMap(ctx context.Context, c *gameConsole, note func(string), t benchTimings) (avg, p1 float64, err error) {
	note("Esperando o CS2 terminar de carregar…")
	if err := c.waitQuiet(ctx, t.menuMin, t.menuQuiet, t.menuMax); err != nil {
		return 0, 0, err
	}

	note("Entrando no mapa de benchmark…")
	cmd := "map_workshop " + workshopID
	if err := c.send(cmd); err != nil {
		return 0, 0, fmt.Errorf("não deu para mandar o comando ao CS2: %w", err)
	}
	loaded := func(l string) bool { return mapLoadedRe.MatchString(l) || isResultLine(l) }
	_, err = c.waitFor(ctx, t.loadFirst, func(l string) bool { return loaded(l) || mentionsWorkshop(l) })
	switch {
	case errors.Is(err, errConsoleWait):
		// O console não disse nada sobre o mapa: o comando provavelmente chegou cedo demais.
		if err := c.send(cmd); err != nil {
			return 0, 0, fmt.Errorf("não deu para mandar o comando ao CS2: %w", err)
		}
	case err != nil:
		return 0, 0, err
	}
	if _, err := c.waitFor(ctx, t.loadMax, loaded); err != nil && !errors.Is(err, errConsoleWait) {
		return 0, 0, err
	}

	note("Rodando o benchmark (uns 2 minutos). Não mexa no PC.")
	if _, err := c.waitFor(ctx, t.run, isResultLine); err != nil && !errors.Is(err, errConsoleWait) && !errors.Is(err, errConsoleClosed) {
		return 0, 0, err
	}
	if avg, p1, ok := parseBenchResult(c.text()); ok {
		return avg, p1, nil
	}

	// O mapa imprime o resumo quando sai dele; sair força isso se o teste já acabou.
	note("Saindo do mapa para ler o resultado…")
	_ = c.send("disconnect")
	_, _ = c.waitFor(ctx, t.afterDisconnect, isResultLine)
	if avg, p1, ok := parseBenchResult(c.text()); ok {
		return avg, p1, nil
	}
	return 0, 0, errors.New("o mapa não mostrou o resultado no console")
}

type benchTimings struct {
	menuMin, menuQuiet, menuMax time.Duration
	loadFirst, loadMax          time.Duration
	run, afterDisconnect        time.Duration
}

var defaultBenchTimings = benchTimings{
	menuMin: 10 * time.Second, menuQuiet: 5 * time.Second, menuMax: 2 * time.Minute,
	loadFirst: 90 * time.Second, loadMax: 4 * time.Minute,
	run: 5 * time.Minute, afterDisconnect: 20 * time.Second,
}
