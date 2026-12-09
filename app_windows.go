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
	if undone, err := restoreBoost(); err != nil {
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
		Bench: a.bench, Last: a.last, System: a.sys, Notices: a.notices,
	}
	s.Bench.Steps = append([]BenchStep(nil), a.bench.Steps...)
	a.notices = nil
	return s
}

func (a *App) Play(ids []string) error {
	t := parseTweaks(ids)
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
	// -netconport abre o console do jogo numa porta local: o app manda o comando do mapa e lê o
	// resultado por ela, sem simular teclado. -condebug grava o mesmo console em arquivo (reserva).
	args := []string{"-condebug", "-netconport", strconv.Itoa(port), "+fps_max", "0"}
	note("Abrindo o CS2…")
	if err := launchCS2(env, args...); err != nil {
		return 0, 0, fmt.Errorf("não deu para abrir a Steam: %w", err)
	}
	p, err := waitGame(ctx, 5*time.Minute)
	if err != nil {
		return 0, 0, err
	}
	// A Steam pode abrir o jogo sem repassar as opções do app; sem elas não tem como falar com o
	// console. Nesse caso o app fecha e reabre o CS2 direto pelo executável, com as opções.
	if cl := logCommandLine(p, "CS2 aberto pela Steam"); cl != "" && !strings.Contains(cl, "-netconport") {
		note("A Steam abriu o CS2 sem as opções do app. Reabrindo o jogo…")
		p.stop(0)
		p.close()
		time.Sleep(5 * time.Second)
		if err := launchCS2Direct(env, args...); err != nil {
			return 0, 0, fmt.Errorf("não deu para abrir o CS2: %w", err)
		}
		if p, err = waitGame(ctx, 3*time.Minute); err != nil {
			return 0, 0, err
		}
		logCommandLine(p, "CS2 aberto direto")
	}
	if sc.Boost {
		_ = p.setHighPriority()
	}

	avg, p1, ok, runErr := a.driveBenchmark(ctx, env, p, port, note)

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
func (a *App) driveBenchmark(ctx context.Context, env gameEnv, p *proc, port int, note func(string)) (avg, p1 float64, ok bool, err error) {
	note("Esperando o CS2 abrir…")
	var lastLog time.Time
	addrs := func() []string {
		ls := tcpListeners(p.pid)
		if time.Since(lastLog) > 15*time.Second {
			lastLog = time.Now()
			log.Printf("portas abertas pelo CS2 (pid %d): %v; console esperado na %d", p.pid, ls, port)
		}
		return consoleAddrs(ls, port)
	}
	con, err := dialGameConsole(ctx, addrs, 3*time.Minute, func() bool { return !p.exited(0) })
	if err != nil {
		if ctx.Err() != nil {
			return 0, 0, false, errors.New("cancelado")
		}
		log.Printf("console do CS2 pela porta %d: %v", port, err)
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
