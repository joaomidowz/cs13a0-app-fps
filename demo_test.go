package main

import (
	"encoding/json"
	"os"
	"testing"
)

// Usa uma demo real se ela estiver na pasta de ferramentas (fora do repositório).
func TestParseRealDemo(t *testing.T) {
	path := os.Getenv("CS13A0_DEMO")
	if path == "" {
		t.Skip("defina CS13A0_DEMO com o caminho de uma demo para este teste")
	}
	d, err := parseDemo(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("mapa %s, %.0f ticks/s, %d rounds, %d tiros, %d granadas", d.Map, d.TickRate, len(d.Rounds), len(d.Shots), len(d.Nades))
	for _, p := range d.Players {
		t.Logf("  slot %d %-14s tiros %4d precisos %5.1f%% granadas %3d teclas %v", p.Slot, p.Name, p.Shots, p.Accurate, p.Nades, p.HasKeys)
	}
	if len(d.Players) < 2 || len(d.Shots) == 0 {
		t.Fatal("demo sem jogadores ou tiros")
	}
	tl, err := d.timeline(d.Players[0].Slot, d.Rounds[len(d.Rounds)/2].Num)
	if err != nil {
		t.Fatal(err)
	}
	pressed := map[string]int{}
	for _, b := range tl.Buttons {
		for name, bit := range map[string]uint64{"W": btnForward, "A": btnLeft, "S": btnBack, "D": btnRight, "pulo": btnJump, "agachar": btnDuck, "andar": btnWalk, "M1": btnFire} {
			if b&bit != 0 {
				pressed[name]++
			}
		}
	}
	t.Logf("round do meio, %s: %d ticks, teclas (ticks apertadas): %v, %d tiros, %d granadas", d.Players[0].Name, len(tl.Ticks), pressed, len(tl.Shots), len(tl.Nades))
	for i, n := range d.Nades {
		if i >= 4 {
			break
		}
		t.Logf("  granada %s de %s r%d pulo=%v andar=%v clique=%s -> %s", n.Type, n.Player, n.Round, n.Jump, n.Walk, n.Click, n.Setpos)
	}
}

// Gera um arquivo com dados reais para testar a tela no navegador (fora do app).
func TestWriteDemoFixture(t *testing.T) {
	path, out := os.Getenv("CS13A0_DEMO"), os.Getenv("CS13A0_FIXTURE")
	if path == "" || out == "" {
		t.Skip("defina CS13A0_DEMO e CS13A0_FIXTURE")
	}
	d, err := parseDemo(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	best := d.Players[0]
	for _, p := range d.Players {
		if p.Shots > best.Shots {
			best = p
		}
	}
	d.Players = append([]DemoPlayer{best}, d.Players...)[:len(d.Players)]
	tl, err := d.timeline(best.Slot, 5)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]any{"file": "donk.dem", "map": d.Map, "players": d.Players, "rounds": d.Rounds, "timeline": tl, "nades": d.Nades})
	if err := os.WriteFile(out, b, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("%s: %d bytes, jogador %s, round 5 com %d ticks e %d tiros", out, len(b), best.Name, len(tl.Ticks), len(tl.Shots))
}
