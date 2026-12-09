package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Notice struct {
	Text  string `json:"text"`
	Error bool   `json:"error"`
}

type BenchState struct {
	Running bool          `json:"running"`
	Steps   []BenchStep   `json:"steps"`
	Message string        `json:"message"`
	Summary *BenchSummary `json:"summary"`
}

// Status é tudo que a interface precisa; ela pergunta a cada segundo.
type Status struct {
	Steam      bool          `json:"steam"`
	CS2        bool          `json:"cs2"`
	CS2Running bool          `json:"cs2Running"`
	VideoFile  bool          `json:"videoFile"`
	Problem    string        `json:"problem"`
	Session    string        `json:"session"` // "", "launching", "playing"
	SessionMsg string        `json:"sessionMsg"`
	Bench      BenchState    `json:"bench"`
	Last       *BenchSummary `json:"last"`
	System     SystemInfo    `json:"system"`
	Notices    []Notice      `json:"notices"`
	Always     *AlwaysInfo   `json:"always"`
}

// AlwaysInfo descreve o modo "Sempre ativo" ligado.
type AlwaysInfo struct {
	Since  string   `json:"since"`
	Tweaks []string `json:"tweaks"`
}

type App struct {
	mu          sync.Mutex
	env         gameEnv
	envProblem  string
	sys         SystemInfo
	session     string
	sessionMsg  string
	bench       BenchState
	last        *BenchSummary
	notices     []Notice
	always      *AlwaysInfo
	ctx         context.Context
	stop        context.CancelFunc // cancela tudo quando a janela fecha
	benchCancel context.CancelFunc
	wg          sync.WaitGroup
}

func newApp() *App {
	ctx, stop := context.WithCancel(context.Background())
	return &App{ctx: ctx, stop: stop}
}

func (a *App) notify(text string, isErr bool) {
	log.Println(text)
	a.mu.Lock()
	a.notices = append(a.notices, Notice{text, isErr})
	a.mu.Unlock()
}

func (a *App) startup() {
	if st, ok := persistentState(); ok {
		a.always = &AlwaysInfo{Since: st.Since, Tweaks: st.Tweaks} // fica ligado: não é sobra de sessão
	} else if undone, err := restoreBoost(); err != nil {
		a.notify("Erro ao desfazer ajustes da última sessão: "+err.Error(), true)
	} else if undone {
		a.notify("Os ajustes de uma sessão que não terminou direito foram desfeitos.", false)
	}
	a.refreshEnv()
	a.last = loadLastBench()
	go a.refreshSystem()
}

// shutdown roda quando a janela fecha: cancela o que estiver rodando e garante que tudo volta
// ao normal. Se o CS2 estiver aberto numa sessão de jogo, ele continua, só que sem os ajustes.
func (a *App) shutdown() {
	a.stop()
	done := make(chan struct{})
	go func() { a.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(45 * time.Second):
	}
	if _, on := persistentState(); on {
		return // o modo Sempre ativo continua valendo com o app fechado
	}
	if _, err := restoreBoost(); err != nil {
		log.Println("restore no fechamento:", err)
	}
}

func (a *App) refreshEnv() {
	env, problem := detectEnv()
	a.mu.Lock()
	a.env, a.envProblem = env, problem
	a.mu.Unlock()
}

func (a *App) refreshSystem() {
	a.mu.Lock()
	env := a.env
	a.mu.Unlock()
	info := collectSystemInfo(env)
	a.mu.Lock()
	a.sys = info
	a.mu.Unlock()
}

func (a *App) setSession(state, msg string) {
	a.mu.Lock()
	a.session, a.sessionMsg = state, msg
	a.mu.Unlock()
}

func (a *App) isBusy() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.session != "" || a.bench.Running
}

// ---------- chamadas da interface ----------

func (a *App) Status() Status {
	a.mu.Lock()
	recheck := (a.envProblem != "" || a.env.VideoFile == "") && a.session == "" && !a.bench.Running
	a.mu.Unlock()
	if recheck {
		a.refreshEnv() // a Steam pode ter sido aberta ou o CS2 instalado depois que o app abriu
	}
	_, running := findProcess("cs2.exe")

	a.mu.Lock()
	defer a.mu.Unlock()
	s := Status{
		Steam: a.env.SteamExe != "", CS2: a.env.CS2Exe != "", CS2Running: running, VideoFile: a.env.VideoFile != "",
		Problem: a.envProblem, Session: a.session, SessionMsg: a.sessionMsg,
		Bench: a.bench, Last: a.last, System: a.sys, Notices: a.notices, Always: a.always,
	}
	s.Bench.Steps = append([]BenchStep(nil), a.bench.Steps...)
	a.notices = nil
	return s
}

func (a *App) Play(ids []string) error {
	t := parseTweaks(ids)
	a.mu.Lock()
	switch {
	case a.always != nil:
		a.mu.Unlock()
		return errors.New("O modo Sempre ativo está ligado: é só abrir o CS2 por onde quiser.")
	case a.session != "" || a.bench.Running:
		a.mu.Unlock()
		return errors.New("Já tem uma sessão ou um benchmark rodando.")
	case a.envProblem != "":
		p := a.envProblem
		a.mu.Unlock()
		return errors.New(p)
	}
	env := a.env
	a.session, a.sessionMsg = "launching", "Aplicando os ajustes…"
	a.mu.Unlock()

	if _, running := findProcess("cs2.exe"); running {
		a.setSession("", "")
		return errors.New("Feche o CS2 antes: os ajustes entram quando o jogo abre.")
	}
	a.wg.Add(1)
	go a.playSession(env, t)
	return nil
}

func (a *App) playSession(env gameEnv, t tweakSet) {
	defer a.wg.Done()
	undo := func() {
		if _, err := restoreBoost(); err != nil {
			a.notify("Erro ao desfazer ajustes: "+err.Error(), true)
		}
		a.setSession("", "")
		a.refreshSystem()
	}

	warnings, err := applyBoost(t, env)
	for _, w := range warnings {
		a.notify(w, true)
	}
	if err != nil {
		a.notify(err.Error(), true)
		undo()
		return
	}
	var args []string
	if t.FPS {
		args = append(args, "+fps_max", "0")
	}
	a.setSession("launching", "Abrindo o CS2 pela Steam…")
	if err := launchCS2(env, args...); err != nil {
		a.notify("Não deu para abrir a Steam: "+err.Error(), true)
		undo()
		return
	}
	pid, err := waitProcess(a.ctx, "cs2.exe", 5*time.Minute)
	if err != nil {
		if a.ctx.Err() == nil {
			a.notify(err.Error()+". Ajustes desfeitos.", true)
		}
		undo()
		return
	}
	p, err := openProc(pid)
	if err != nil {
		a.notify("Não deu para acompanhar o CS2 ("+err.Error()+"). Ajustes desfeitos.", true)
		undo()
		return
	}
	defer p.close()
	logCommandLine(p, "CS2 aberto pela Steam (FPS+)")
	if t.Prio {
		if err := p.setHighPriority(); err != nil {
			a.notify("Não deu para pôr o CS2 em prioridade alta: "+err.Error(), true)
		}
	}
	a.refreshSystem()
	a.setSession("playing", fmt.Sprintf("CS2 aberto com %d ajuste(s). Deixe o app aberto: quando o jogo fechar, tudo volta ao normal.", t.count()))
	for !p.exited(time.Second) {
		if a.ctx.Err() != nil {
			undo() // app fechando: o jogo continua, só que sem os ajustes
			return
		}
	}
	undo()
	a.notify("CS2 fechado. Ajustes desfeitos, Windows de volta ao normal.", false)
}

func (a *App) BenchStart(runs int) error {
	if runs < 1 || runs > 5 {
		runs = 2
	}
	a.mu.Lock()
	switch {
	case a.always != nil:
		a.mu.Unlock()
		return errors.New("Desligue o modo Sempre ativo antes do benchmark, para o cenário Atual ser o PC sem ajustes.")
	case a.session != "" || a.bench.Running:
		a.mu.Unlock()
		return errors.New("Já tem uma sessão ou um benchmark rodando.")
	case a.envProblem != "":
		p := a.envProblem
		a.mu.Unlock()
		return errors.New(p)
	}
	if _, running := findProcess("cs2.exe"); running {
		a.mu.Unlock()
		return errors.New("Feche o CS2 antes de rodar o benchmark.")
	}
	env := a.env
	ctx, cancel := context.WithCancel(a.ctx)
	a.benchCancel = cancel
	a.bench = BenchState{Running: true, Steps: benchPlan(runs, env.VideoFile != ""), Message: "Preparando…"}
	a.mu.Unlock()

	if env.VideoFile == "" {
		a.notify("Configuração de vídeo do CS2 não encontrada: o cenário Boost+Vídeo vai ser pulado.", true)
	}
	a.wg.Add(1)
	go a.runBench(ctx, env, runs)
	return nil
}

func (a *App) BenchCancel() {
	a.mu.Lock()
	cancel := a.benchCancel
	if a.bench.Running {
		a.bench.Message = "Cancelando… fechando o CS2 e desfazendo os ajustes"
	}
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (a *App) setStep(i int, f func(*BenchStep)) {
	a.mu.Lock()
	f(&a.bench.Steps[i])
	a.mu.Unlock()
}

func (a *App) runBench(ctx context.Context, env gameEnv, runs int) {
	defer a.wg.Done()
	a.mu.Lock()
	total := len(a.bench.Steps)
	a.mu.Unlock()

	for i := 0; i < total && ctx.Err() == nil; i++ {
		var sc scenario
		a.setStep(i, func(s *BenchStep) {
			s.State, s.Note = "running", "Abrindo o CS2…"
			for _, c := range scenarios {
				if c.Name == s.Scenario {
					sc = c
				}
			}
		})
		a.mu.Lock()
		a.bench.Message = fmt.Sprintf("Teste %d de %d", i+1, total)
		a.mu.Unlock()

		avg, p1, err := a.benchOne(ctx, env, sc, func(note string) { a.setStep(i, func(s *BenchStep) { s.Note = note }) })
		a.setStep(i, func(s *BenchStep) {
			switch {
			case ctx.Err() != nil:
				s.State, s.Note = "cancelled", "Cancelado"
			case err != nil:
				s.State, s.Note = "failed", err.Error()
			default:
				s.State, s.Avg, s.P1, s.Note = "done", avg, p1, ""
			}
		})
		if err != nil && ctx.Err() == nil {
			log.Printf("benchmark %s: %v", sc.Name, err)
		}
	}

	a.mu.Lock()
	for i := range a.bench.Steps {
		if a.bench.Steps[i].State == "pending" {
			a.bench.Steps[i].State = "cancelled"
		}
	}
	steps := append([]BenchStep(nil), a.bench.Steps...)
	sys := a.sys
	a.mu.Unlock()

	a.refreshSystem()
	rows := summarize(steps)
	msg := "Concluído"
	var sum *BenchSummary
	if len(rows) > 0 {
		sum = &BenchSummary{When: time.Now().Format("02/01/2006 15:04"), Runs: runs, System: sys.text(), Rows: rows}
		if path, err := saveReport(*sum, steps); err != nil {
			a.notify("Não deu para salvar o relatório: "+err.Error(), true)
		} else {
			msg = "Concluído · relatório salvo"
			log.Println("relatório:", path)
		}
		saveLastBench(*sum)
	} else {
		msg = "Nenhum teste deu resultado"
	}
	if ctx.Err() != nil && a.ctx.Err() == nil {
		msg = "Cancelado"
	}

	a.mu.Lock()
	a.bench.Running, a.bench.Message, a.bench.Summary = false, msg, sum
	if sum != nil {
		a.last = sum
	}
	a.benchCancel = nil
	a.mu.Unlock()
	if sum != nil && ctx.Err() == nil {
		a.notify("Benchmark concluído.", false)
	}
}

func (a *App) benchOne(ctx context.Context, env gameEnv, sc scenario, note func(string)) (float64, float64, error) {
	if sc.Boost {
		warnings, err := applyBoost(tweakSet{Power: true, DVR: true, GPU: true, Prio: true, Video: sc.Video}, env)
		for _, w := range warnings {
			a.notify(w, true)
		}
		defer func() {
			if _, err := restoreBoost(); err != nil {
				a.notify("Erro ao desfazer ajustes: "+err.Error(), true)
			}
		}()
		if err != nil {
			return 0, 0, err
		}
	}

	// Log novo a cada teste, para o resultado lido ser sempre deste teste.
	_ = os.Remove(env.ConsoleLog + ".old")
	_ = os.Rename(env.ConsoleLog, env.ConsoleLog+".old")

	port, err := consolePort()
	if err != nil {
		return 0, 0, fmt.Errorf("não deu para reservar a porta do console: %w", err)
	}

	var p *proc
	var avg, p1 float64
	var ok bool
	var runErr error
	for attempt := 0; ; attempt++ {
		mode := consoleMode()
		if p, err = a.launchBenchGame(ctx, env, benchArgs(port, mode), note); err != nil {
			return 0, 0, err
		}
		if sc.Boost {
			_ = p.setHighPriority()
		}
		avg, p1, ok, runErr = a.driveBenchmark(ctx, env, p, port, mode, note)
		if !errors.Is(runErr, errNoConsolePort) || attempt > 0 {
			break
		}
		// O CS2 não abriu a porta do console. Reabre em modo offline (-insecure), que é como os
		// programas que usam essa porta abrem o jogo. Sem VAC nesta abertura, o que não faz falta
		// num mapa offline; a próxima vez que o CS2 abrir normal, está tudo como antes.
		setConsoleMode("insecure")
		note("O CS2 não abriu o console. Reabrindo em modo offline (-insecure)…")
		p.stop(0)
		p.close()
		time.Sleep(5 * time.Second)
	}

	note("Fechando o CS2…")
	p.stop(15 * time.Second)
	p.close()
	if !ok {
		if b, err := os.ReadFile(env.ConsoleLog); err == nil {
			avg, p1, ok = parseBenchResult(string(b))
		}
	}
	time.Sleep(5 * time.Second) // tempo para a Steam perceber que o jogo fechou

	if ok {
		log.Printf("%s: FPS médio %.1f, 1%% low %.1f", sc.Name, avg, p1)
		return avg, p1, nil
	}
	if ctx.Err() != nil {
		return 0, 0, errors.New("cancelado")
	}
	if runErr == nil {
		runErr = errors.New("o resultado não apareceu")
	}
	saveDiagnostics(env, sc.Name, runErr)
	return 0, 0, fmt.Errorf("%v. Detalhes no botão Diagnóstico", runErr)
}

// benchArgs monta as opções do CS2 para o benchmark. -netconport abre o console do jogo numa porta
// local, por onde o app manda o comando do mapa e lê o resultado; -condebug grava o mesmo console
// em arquivo (reserva para o modo manual).
func benchArgs(port int, mode string) []string {
	args := []string{"-condebug", "-netconport", strconv.Itoa(port), "+fps_max", "0"}
	if mode == "insecure" {
		args = append(args, "-insecure")
	}
	return args
}

// consoleMode lembra o que funcionou para abrir o console do CS2 neste PC: "" (normal),
// "insecure" (só com -insecure) ou "off" (não abriu: vai direto para o modo manual).
func consoleMode() string {
	b, _ := os.ReadFile(filepath.Join(appDataDir(), "console-mode-v3.txt"))
	return strings.TrimSpace(string(b))
}

func setConsoleMode(mode string) {
	log.Printf("modo do console do CS2: %q", mode)
	_ = os.WriteFile(filepath.Join(appDataDir(), "console-mode-v3.txt"), []byte(mode), 0o644)
}

var errNoConsolePort = errors.New("o CS2 não abriu a porta do console")

// launchBenchGame abre o CS2 pela Steam com as opções e confere se elas chegaram; se a Steam não
// repassou, fecha e reabre direto pelo executável do jogo.
func (a *App) launchBenchGame(ctx context.Context, env gameEnv, args []string, note func(string)) (*proc, error) {
	note("Abrindo o CS2…")
	if err := launchCS2(env, args...); err != nil {
		return nil, fmt.Errorf("não deu para abrir a Steam: %w", err)
	}
	p, err := waitGame(ctx, 5*time.Minute)
	if err != nil {
		return nil, err
	}
	if cl := logCommandLine(p, "CS2 aberto pela Steam"); cl != "" && !strings.Contains(cl, "-netconport") {
		note("A Steam abriu o CS2 sem as opções do app. Reabrindo o jogo…")
		p.stop(0)
		p.close()
		time.Sleep(5 * time.Second)
		if err := launchCS2Direct(env, args...); err != nil {
			return nil, fmt.Errorf("não deu para abrir o CS2: %w", err)
		}
		if p, err = waitGame(ctx, 3*time.Minute); err != nil {
			return nil, err
		}
		logCommandLine(p, "CS2 aberto direto")
	}
	return p, nil
}

// waitGame espera o cs2.exe aparecer e ficar de pé. Espera uns segundos e procura de novo, porque
// o jogo pode se reabrir pela Steam logo no começo (aí o processo que vale é o novo).
func waitGame(ctx context.Context, timeout time.Duration) (*proc, error) {
	if _, err := waitProcess(ctx, "cs2.exe", timeout); err != nil {
		return nil, err
	}
	select {
	case <-ctx.Done():
		return nil, errors.New("cancelado")
	case <-time.After(8 * time.Second):
	}
	pid, err := waitProcess(ctx, "cs2.exe", time.Minute)
	if err != nil {
		return nil, err
	}
	p, err := openProc(pid)
	if err != nil {
		return nil, fmt.Errorf("não deu para acompanhar o CS2: %w", err)
	}
	return p, nil
}

// logCommandLine registra no app.log com que opções o CS2 abriu (vazio se não deu para ler).
func logCommandLine(p *proc, what string) string {
	cl, err := p.commandLine()
	if err != nil {
		log.Printf("%s: não deu para ler a linha de comando (%v)", what, err)
		return ""
	}
	log.Printf("%s (pid %d): %s", what, p.pid, cl)
	return cl
}

// driveBenchmark conversa com o console do CS2 pela porta local: espera o menu, entra no mapa e
// lê o resultado. Se a porta não abrir, cai para o modo manual (a pessoa abre o mapa).
func (a *App) driveBenchmark(ctx context.Context, env gameEnv, p *proc, port int, mode string, note func(string)) (avg, p1 float64, ok bool, err error) {
	if mode == "off" {
		return a.waitManualBenchmark(ctx, env, p, note)
	}
	note("Esperando o CS2 abrir…")
	var lastLog time.Time
	sawPort := false // o CS2 chegou a abrir a porta? (diferencia "não abriu" de "bloqueado")
	addrs := func() []string {
		ls := tcpListeners(p.pid)
		for _, l := range ls {
			if l.Port == port {
				sawPort = true
			}
		}
		if time.Since(lastLog) > 15*time.Second {
			lastLog = time.Now()
			log.Printf("portas abertas pelo CS2 (pid %d): %v; console esperado na %d", p.pid, ls, port)
		}
		return consoleAddrs(ls, port)
	}
	con, err := dialGameConsole(ctx, addrs, 90*time.Second, func() bool { return !p.exited(0) })
	if err != nil {
		if ctx.Err() != nil {
			return 0, 0, false, errors.New("cancelado")
		}
		log.Printf("console do CS2 pela porta %d (modo %q, porta vista: %v): %v", port, mode, sawPort, err)
		switch {
		case !sawPort && mode == "":
			return 0, 0, false, errNoConsolePort // quem chamou reabre com -insecure
		case !sawPort:
			setConsoleMode("off") // nem com -insecure: próximos testes vão direto para o manual
		default:
			note("O Windows bloqueou a conexão com o CS2 (firewall?).")
		}
		return a.waitManualBenchmark(ctx, env, p, note)
	}
	log.Printf("conectado ao console do CS2 em %s", con.addr)
	defer func() {
		_ = os.WriteFile(filepath.Join(appDataDir(), "ultimo-console.log"), []byte(con.text()), 0o644)
		_ = con.send("quit") // fecha o jogo do jeito normal
		con.close()
	}()

	avg, p1, err = runBenchmarkMap(ctx, con, note, defaultBenchTimings)
	if err != nil {
		if ctx.Err() != nil {
			return 0, 0, false, errors.New("cancelado")
		}
		log.Printf("benchmark pelo console: %v\n%s", err, logDiagnostics(con.text()))
		return 0, 0, false, err
	}
	return avg, p1, true, nil
}

// waitManualBenchmark é a reserva: a pessoa abre o mapa e o app lê o resultado do console.log.
func (a *App) waitManualBenchmark(ctx context.Context, env gameEnv, p *proc, note func(string)) (float64, float64, bool, error) {
	note("O app não conseguiu falar com o console do CS2. Abra o mapa: Jogar > Mapas da Oficina > CS2 FPS BENCHMARK > Ir.")
	for start := time.Now(); time.Since(start) < 12*time.Minute; {
		if b, err := os.ReadFile(env.ConsoleLog); err == nil {
			if avg, p1, ok := parseBenchResult(string(b)); ok {
				return avg, p1, true, nil
			}
		}
		if p.exited(2*time.Second) || ctx.Err() != nil {
			return 0, 0, false, nil
		}
	}
	return 0, 0, false, errors.New("o resultado não apareceu em 12 minutos")
}

// saveDiagnostics grava no app.log o trecho útil do console.log (gravado com -condebug) e guarda
// uma cópia dele, para dar para descobrir o motivo sem precisar repetir o teste.
func saveDiagnostics(env gameEnv, scenario string, why error) {
	b, err := os.ReadFile(env.ConsoleLog)
	if err != nil {
		log.Printf("diagnóstico (%s): %v; console.log não encontrado em %s (%v)", scenario, why, env.ConsoleLog, err)
		return
	}
	log.Printf("diagnóstico (%s): %v; console.log com %d bytes em %s\n%s", scenario, why, len(b), env.ConsoleLog, logDiagnostics(string(b)))
	_ = os.WriteFile(filepath.Join(appDataDir(), "ultimo-condebug.log"), b, 0o644)
}

func (a *App) OpenResults() error {
	dir := resultsDir()
	_ = os.MkdirAll(dir, 0o755)
	return shellOpen(dir)
}

// ActivateAlways liga o modo "Sempre ativo": aplica os ajustes que não tocam no jogo (plano de
// energia, Game Bar, GPU e vídeo) e deixa assim até a pessoa desligar. Prioridade alta e FPS sem
// limite ficam de fora, porque precisariam mexer no processo ou na abertura do CS2.
func (a *App) ActivateAlways(ids []string) error {
	t := parseTweaks(ids)
	t.Prio, t.FPS = false, false
	if t.count() == 0 {
		return errors.New("Ligue pelo menos um ajuste (prioridade alta e FPS sem limite não valem neste modo).")
	}
	a.mu.Lock()
	switch {
	case a.session != "" || a.bench.Running:
		a.mu.Unlock()
		return errors.New("Já tem uma sessão ou um benchmark rodando.")
	case a.envProblem != "":
		p := a.envProblem
		a.mu.Unlock()
		return errors.New(p)
	}
	env := a.env
	a.mu.Unlock()

	prev, wasOn := persistentState()
	if _, running := findProcess("cs2.exe"); running && (t.Video || (wasOn && prev.VideoFile != "")) {
		return errors.New("Feche o CS2 antes: o jogo só lê a configuração de vídeo quando abre.")
	}
	if wasOn {
		if _, err := restoreBoost(); err != nil { // trocar os ajustes: volta ao normal e aplica de novo
			a.notify("Erro ao desfazer os ajustes anteriores: "+err.Error(), true)
		}
	}
	warnings, err := applyBoost(t, env)
	for _, w := range warnings {
		a.notify(w, true)
	}
	if err != nil {
		_, _ = restoreBoost()
		return err
	}
	st, _ := loadState()
	st.Persistent, st.Since, st.Tweaks = true, time.Now().Format("02/01/2006 15:04"), t.ids()
	if err := saveState(st); err != nil {
		_, _ = restoreBoost()
		return fmt.Errorf("não deu para salvar o modo Sempre ativo: %w", err)
	}
	a.mu.Lock()
	a.always = &AlwaysInfo{Since: st.Since, Tweaks: st.Tweaks}
	a.mu.Unlock()
	log.Printf("Sempre ativo ligado: %v", st.Tweaks)
	a.notify("Sempre ativo ligado. Abra o CS2 por onde quiser: Steam, FACEIT ou GC.", false)
	go a.refreshSystem()
	return nil
}

// DeactivateAlways desliga o modo "Sempre ativo" e devolve o PC ao normal.
func (a *App) DeactivateAlways() error {
	st, on := persistentState()
	if !on {
		a.mu.Lock()
		a.always = nil
		a.mu.Unlock()
		return nil
	}
	if _, running := findProcess("cs2.exe"); running && st.VideoFile != "" {
		return errors.New("Feche o CS2 antes de desligar: senão o jogo grava o vídeo competitivo de novo quando fechar.")
	}
	if _, err := restoreBoost(); err != nil {
		a.notify("Erro ao desfazer ajustes: "+err.Error(), true)
	}
	a.mu.Lock()
	a.always = nil
	a.mu.Unlock()
	log.Println("Sempre ativo desligado")
	a.notify("Sempre ativo desligado. Windows e vídeo de volta ao normal.", false)
	go a.refreshSystem()
	return nil
}

func (a *App) OpenLogs() error { return shellOpen(appDataDir()) }

func (a *App) OpenWorkshop() error {
	if err := shellOpen("steam://url/CommunityFilePage/" + workshopID); err == nil {
		return nil
	}
	return shellOpen("https://steamcommunity.com/sharedfiles/filedetails/?id=" + workshopID)
}

// ---------- arquivos ----------

func saveReport(sum BenchSummary, steps []BenchStep) (string, error) {
	dir := resultsDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	stamp := time.Now().Format("20060102-1504")
	txt := filepath.Join(dir, "benchmark-"+stamp+".txt")
	// BOM para o Bloco de Notas e o Excel abrirem os acentos certos.
	if err := os.WriteFile(txt, append([]byte{0xEF, 0xBB, 0xBF}, reportText(sum)...), 0o644); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "benchmark-"+stamp+".csv"), append([]byte{0xEF, 0xBB, 0xBF}, reportCSV(steps)...), 0o644); err != nil {
		return "", err
	}
	return txt, nil
}

func lastBenchFile() string { return filepath.Join(appDataDir(), "last-benchmark.json") }

func loadLastBench() *BenchSummary {
	b, err := os.ReadFile(lastBenchFile())
	if err != nil {
		return nil
	}
	var s BenchSummary
	if json.Unmarshal(b, &s) != nil || len(s.Rows) == 0 {
		return nil
	}
	return &s
}

func saveLastBench(s BenchSummary) {
	if b, err := json.Marshal(s); err == nil {
		_ = os.WriteFile(lastBenchFile(), b, 0o644)
	}
}
