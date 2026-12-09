package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// O mapa de benchmark escreve no console algo como "[VProf] FPS: Avg=517.3, P1=183.5". A leitura
// aceita variações (Average, ":" no lugar de "=", vírgula decimal, "1% low") para não depender
// do formato exato de uma versão do mapa.
var benchResultRe = regexp.MustCompile(`(?i)FPS\W{0,6}Av(?:g|erage)\.?\s*[=:]\s*(\d+(?:[.,]\d+)?)[^\d\r\n]{0,24}?(?:P1|1\s*%(?:\s*low)?)\s*[=:]\s*(\d+(?:[.,]\d+)?)`)

func parseNum(s string) (float64, error) {
	return strconv.ParseFloat(strings.Replace(s, ",", ".", 1), 64)
}

// parseBenchResult usa o último resultado do log, que é o da rodada mais recente.
func parseBenchResult(log string) (avg, p1 float64, ok bool) {
	all := benchResultRe.FindAllStringSubmatch(log, -1)
	if len(all) == 0 {
		return 0, 0, false
	}
	m := all[len(all)-1]
	avg, err1 := parseNum(m[1])
	p1, err2 := parseNum(m[2])
	return avg, p1, err1 == nil && err2 == nil && avg > 0
}

// logDiagnostics separa do console.log o que ajuda a entender por que o resultado não veio:
// linhas que falam de FPS, VProf ou do mapa, e o final do arquivo.
func logDiagnostics(text string) string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var hits []string
	for _, l := range lines {
		ll := strings.ToLower(l)
		if strings.Contains(ll, "fps") || strings.Contains(ll, "vprof") || strings.Contains(ll, "benchmark") || strings.Contains(ll, workshopID) {
			hits = append(hits, l)
		}
	}
	tail := func(s []string, n int) []string {
		if len(s) > n {
			return s[len(s)-n:]
		}
		return s
	}
	return "--- linhas com FPS/VProf/benchmark ---\n" + strings.Join(tail(hits, 40), "\n") +
		"\n--- final do console.log ---\n" + strings.Join(tail(lines, 40), "\n")
}

type scenario struct {
	Name, Desc   string
	Boost, Video bool
}

var scenarios = []scenario{
	{"Atual", "Do jeito que está hoje", false, false},
	{"Boost", "Ajustes do Windows", true, false},
	{"Boost+Vídeo", "Ajustes + vídeo competitivo", true, true},
}

type BenchStep struct {
	Scenario string  `json:"scenario"`
	Desc     string  `json:"desc"`
	Round    int     `json:"round"`
	State    string  `json:"state"` // pending, running, done, failed, cancelled
	Avg      float64 `json:"avg"`
	P1       float64 `json:"p1"`
	Note     string  `json:"note"`
}

type BenchRow struct {
	Name    string   `json:"name"`
	Avg     float64  `json:"avg"`
	P1      float64  `json:"p1"`
	GainAvg *float64 `json:"gainAvg"` // % sobre o cenário Atual; nil na própria linha Atual
	GainP1  *float64 `json:"gainP1"`
	Runs    []string `json:"runs"`
}

type BenchSummary struct {
	When   string     `json:"when"`
	Runs   int        `json:"runs"`
	System string     `json:"system"`
	Rows   []BenchRow `json:"rows"`
}

// benchPlan intercala os cenários (Atual, Boost, Boost+Vídeo, Atual, ...) para que o
// aquecimento do PC ao longo do teste não favoreça nenhum deles.
func benchPlan(runs int, withVideo bool) []BenchStep {
	var steps []BenchStep
	for r := 1; r <= runs; r++ {
		for _, s := range scenarios {
			if s.Video && !withVideo {
				continue
			}
			steps = append(steps, BenchStep{Scenario: s.Name, Desc: s.Desc, Round: r, State: "pending"})
		}
	}
	return steps
}

// summarize pega a melhor rodada de cada cenário: na primeira vez que um preset de vídeo carrega,
// o jogo compila shaders e isso derruba o 1% low daquela rodada.
func summarize(steps []BenchStep) []BenchRow {
	var rows []BenchRow
	for _, s := range scenarios {
		var best *BenchStep
		var runs []string
		for i := range steps {
			st := &steps[i]
			if st.Scenario != s.Name || st.State != "done" {
				continue
			}
			runs = append(runs, fmt.Sprintf("%.0f/%.0f", st.Avg, st.P1))
			if best == nil || st.Avg > best.Avg {
				best = st
			}
		}
		if best != nil {
			rows = append(rows, BenchRow{Name: s.Name, Avg: best.Avg, P1: best.P1, Runs: runs})
		}
	}
	if len(rows) > 0 && rows[0].Name == scenarios[0].Name && rows[0].Avg > 0 && rows[0].P1 > 0 {
		base := rows[0]
		for i := 1; i < len(rows); i++ {
			ga := (rows[i].Avg/base.Avg - 1) * 100
			gp := (rows[i].P1/base.P1 - 1) * 100
			rows[i].GainAvg, rows[i].GainP1 = &ga, &gp
		}
	}
	return rows
}

func fmtGain(g *float64) string {
	if g == nil {
		return "base"
	}
	return fmt.Sprintf("%+.1f%%", *g)
}

func reportText(s BenchSummary) string {
	var b strings.Builder
	fmt.Fprintf(&b, "CS13A0 Client - Benchmark %s\r\n\r\n%s\r\n", s.When, s.System)
	fmt.Fprintf(&b, "Mapa: CS2 FPS BENCHMARK DUST2 (%s), %d rodada(s) por cenário, vale a melhor.\r\n\r\n", workshopID, s.Runs)
	fmt.Fprintf(&b, "%-13s %10s %9s %9s %9s   %s\r\n", "Cenário", "FPS médio", "vs Atual", "1% low", "vs Atual", "Rodadas (médio/1% low)")
	for _, r := range s.Rows {
		fmt.Fprintf(&b, "%-13s %10.0f %9s %9.0f %9s   %s\r\n", r.Name, r.Avg, fmtGain(r.GainAvg), r.P1, fmtGain(r.GainP1), strings.Join(r.Runs, "  "))
	}
	return b.String()
}

// reportCSV usa ";" e vírgula decimal, que é o que o Excel em português espera.
func reportCSV(steps []BenchStep) string {
	var b strings.Builder
	b.WriteString("Cenario;Rodada;FPS medio;1% low;Status\r\n")
	for _, s := range steps {
		avg := strings.Replace(strconv.FormatFloat(s.Avg, 'f', 1, 64), ".", ",", 1)
		p1 := strings.Replace(strconv.FormatFloat(s.P1, 'f', 1, 64), ".", ",", 1)
		fmt.Fprintf(&b, "%s;%d;%s;%s;%s\r\n", s.Scenario, s.Round, avg, p1, s.State)
	}
	return b.String()
}
