package main

import (
	"compress/bzip2"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"
	dem "github.com/markus-wa/demoinfocs-golang/v5/pkg/demoinfocs"
	"github.com/markus-wa/demoinfocs-golang/v5/pkg/demoinfocs/common"
	"github.com/markus-wa/demoinfocs-golang/v5/pkg/demoinfocs/events"
	"github.com/markus-wa/demoinfocs-golang/v5/pkg/demoinfocs/msg"
)

// Estado de um jogador num tick. Fica em memória para a linha do tempo da aba Estudo de demo.
type sample struct {
	Tick       int32
	X, Y, Z    float32
	Yaw, Pitch float32
	Speed      float32 // horizontal, u/s
	Buttons    uint64
	Flags      uint8
}

const (
	flagAlive = 1 << iota
	flagAir
	flagDuck
	flagWalk
)

type DemoPlayer struct {
	Slot     int     `json:"slot"`
	Name     string  `json:"name"`
	SteamID  string  `json:"steamId"`
	Shots    int     `json:"shots"`
	Accurate float64 `json:"accurate"` // % de tiros com a arma precisa (parado ou devagar o bastante)
	Nades    int     `json:"nades"`
	HasKeys  bool    `json:"hasKeys"` // a demo trouxe as teclas desse jogador
}

type DemoRound struct {
	Num   int `json:"num"`
	Start int `json:"start"`
	End   int `json:"end"`
}

type DemoShot struct {
	Tick     int     `json:"tick"`
	Slot     int     `json:"slot"`
	Round    int     `json:"round"`
	Weapon   string  `json:"weapon"`
	Speed    float32 `json:"speed"`
	Limit    float32 `json:"limit"` // acima disso a arma perde a precisão
	Air      bool    `json:"air"`
	Accurate bool    `json:"accurate"`
	Keys     uint64  `json:"keys"` // teclas seguradas no tiro
}

type DemoNade struct {
	ID     int        `json:"id"`
	Tick   int        `json:"tick"`
	Slot   int        `json:"slot"`
	Player string     `json:"player"`
	Round  int        `json:"round"`
	Map    string     `json:"map"`
	Type   string     `json:"type"` // smoke, flash, he, molotov, decoy
	From   [3]float32 `json:"from"` // pés de quem jogou
	Land   [3]float32 `json:"land"`
	Pitch  float32    `json:"pitch"`
	Yaw    float32    `json:"yaw"`
	Jump   bool       `json:"jump"`
	Run    bool       `json:"run"`
	Walk   bool       `json:"walk"`
	Duck   bool       `json:"duck"`
	Click  string     `json:"click"` // "esquerdo", "direito" ou "os dois"
	Setpos string     `json:"setpos"`
}

type demoData struct {
	Map      string
	TickRate float64
	Players  []DemoPlayer
	Rounds   []DemoRound
	Shots    []DemoShot
	Nades    []DemoNade
	samples  map[int][]sample // por slot
}

// Velocidade máxima de cada arma; a arma fica precisa abaixo de 34% dela (é a "limit 73" da AK).
var weaponMaxSpeed = map[string]float32{
	"AK-47": 215, "M4A4": 225, "M4A1": 225, "M4A1-S": 225, "Galil AR": 215, "FAMAS": 220, "AUG": 220, "SG 553": 210,
	"AWP": 200, "SSG 08": 230, "SCAR-20": 215, "G3SG1": 215, "Desert Eagle": 230, "R8 Revolver": 220,
	"MP7": 220, "MP5-SD": 235, "UMP-45": 230, "P90": 230, "Nova": 220, "XM1014": 215, "MAG-7": 225,
	"Sawed-Off": 210, "M249": 195, "Negev": 150,
}

func accuracyLimit(weapon string) float32 {
	if v, ok := weaponMaxSpeed[weapon]; ok {
		return v * 0.34
	}
	return 240 * 0.34 // pistolas e SMGs leves
}

// openDemo abre .dem, .dem.zst, .dem.gz ou .dem.bz2.
func openDemo(path string) (io.ReadCloser, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	lower := strings.ToLower(path)
	switch {
	case strings.HasSuffix(lower, ".zst"):
		z, err := zstd.NewReader(f, zstd.WithDecoderConcurrency(1))
		if err != nil {
			f.Close()
			return nil, err
		}
		return readCloser{z.IOReadCloser(), f}, nil
	case strings.HasSuffix(lower, ".gz"):
		g, err := gzip.NewReader(f)
		if err != nil {
			f.Close()
			return nil, err
		}
		return readCloser{g, f}, nil
	case strings.HasSuffix(lower, ".bz2"):
		return readCloser{io.NopCloser(bzip2.NewReader(f)), f}, nil
	case strings.HasSuffix(lower, ".rar"), strings.HasSuffix(lower, ".zip"), strings.HasSuffix(lower, ".7z"):
		f.Close()
		return nil, errors.New("essa é uma pasta compactada: extraia o arquivo .dem de dentro dela antes")
	}
	return f, nil
}

type readCloser struct {
	io.ReadCloser
	file *os.File
}

func (r readCloser) Close() error {
	r.ReadCloser.Close()
	return r.file.Close()
}

func nadeType(e common.EquipmentType) string {
	switch e {
	case common.EqSmoke:
		return "smoke"
	case common.EqFlash:
		return "flash"
	case common.EqHE:
		return "he"
	case common.EqMolotov, common.EqIncendiary:
		return "molotov"
	case common.EqDecoy:
		return "decoy"
	}
	return "outra"
}

// parseDemo lê a demo inteira. "progress" recebe de 0 a 1 enquanto lê.
func parseDemo(path string, progress func(float64)) (*demoData, error) {
	r, err := openDemo(path)
	if err != nil {
		return nil, err
	}
	defer r.Close()

	p := dem.NewParser(r)
	defer p.Close()

	d := &demoData{samples: map[int][]sample{}}
	cmds := map[int]*userCmd{}    // último comando de cada slot
	pawnSlot := map[int]int{}     // entidade do pawn -> slot (vem do próprio comando)
	slotHasKeys := map[int]bool{} // slot -> a demo trouxe teclas
	players := map[int]*DemoPlayer{}
	round, roundStart := 0, 0
	nadeByProjectile := map[int64]int{}

	p.RegisterNetMessageHandler(func(m *msg.CSVCMsg_ServerInfo) {
		if d.Map == "" {
			d.Map = m.GetMapName()
		}
	})
	p.RegisterNetMessageHandler(func(m *msg.CSVCMsg_UserCommands) {
		for _, c := range m.GetCommands() {
			slot := int(c.GetPlayerSlot())
			if slot < 0 {
				continue
			}
			u := cmds[slot]
			if u == nil {
				x := defaultUserCmd()
				u = &x
				cmds[slot] = u
			}
			ok := false
			if data := c.GetData(); len(data) > 0 {
				ok = u.applyFull(data)
			} else if delta := c.GetDeltaData(); len(delta) > 0 {
				ok = u.applyDelta(delta)
			}
			if ok {
				slotHasKeys[slot] = true
				if u.PawnHandle != 0x00ffffff {
					pawnSlot[int(u.PawnHandle&0x3fff)] = slot
				}
			}
		}
	})

	slotOf := func(pl *common.Player) int {
		if pl == nil {
			return -1
		}
		if pawn := pl.PlayerPawnEntity(); pawn != nil {
			if s, ok := pawnSlot[pawn.ID()]; ok {
				return s
			}
		}
		return pl.EntityID - 1 // reserva: o slot costuma ser a entidade do controller - 1
	}

	p.RegisterEventHandler(func(events.RoundStart) {
		if p.GameState().IsWarmupPeriod() {
			return
		}
		round = p.GameState().TotalRoundsPlayed() + 1
		roundStart = p.GameState().IngameTick()
	})
	p.RegisterEventHandler(func(events.RoundEnd) {
		if round == 0 || p.GameState().IsWarmupPeriod() {
			return
		}
		if n := len(d.Rounds); n > 0 && d.Rounds[n-1].Num == round {
			d.Rounds[n-1].End = p.GameState().IngameTick()
			return
		}
		d.Rounds = append(d.Rounds, DemoRound{Num: round, Start: roundStart, End: p.GameState().IngameTick()})
	})

	// A posição de um jogador nem sempre é atualizada em todo tick; a velocidade é calculada entre
	// as duas últimas vezes em que ela mudou, e repetida enquanto não muda (por até 8 ticks).
	type moved struct {
		s     sample
		speed float32
	}
	lastMove := map[int]moved{}
	p.RegisterEventHandler(func(events.FrameDone) {
		tick := p.GameState().IngameTick()
		for _, pl := range p.GameState().Participants().Playing() {
			slot := slotOf(pl)
			if slot < 0 {
				continue
			}
			if players[slot] == nil {
				players[slot] = &DemoPlayer{Slot: slot}
			}
			players[slot].Name, players[slot].SteamID = pl.Name, fmt.Sprint(pl.SteamID64)
			pos := pl.Position()
			s := sample{Tick: int32(tick), X: float32(pos.X), Y: float32(pos.Y), Z: float32(pos.Z),
				Yaw: pl.ViewDirectionX(), Pitch: pl.ViewDirectionY()}
			if pl.IsAlive() {
				s.Flags |= flagAlive
			}
			if pl.IsAirborne() {
				s.Flags |= flagAir
			}
			if pl.IsDucking() {
				s.Flags |= flagDuck
			}
			if pl.IsWalking() {
				s.Flags |= flagWalk
			}
			if u := cmds[slot]; u != nil {
				s.Buttons = u.Buttons[0]
			}
			if m, ok := lastMove[slot]; ok && d.TickRate > 0 {
				if s.X != m.s.X || s.Y != m.s.Y {
					dt := float64(s.Tick-m.s.Tick) / d.TickRate
					if sp := math.Hypot(float64(s.X-m.s.X), float64(s.Y-m.s.Y)) / dt; dt > 0 && sp < 400 { // teleporte não é velocidade
						s.Speed = float32(sp)
					}
					lastMove[slot] = moved{s, s.Speed}
				} else if s.Tick-m.s.Tick <= 8 {
					s.Speed = m.speed
				}
			} else {
				lastMove[slot] = moved{s, 0}
			}
			d.samples[slot] = append(d.samples[slot], s)
		}
		if d.TickRate == 0 {
			d.TickRate = p.TickRate()
		}
	})

	last := func(slot int) sample {
		ss := d.samples[slot]
		if len(ss) == 0 {
			return sample{}
		}
		return ss[len(ss)-1]
	}

	p.RegisterEventHandler(func(e events.WeaponFire) {
		if e.Shooter == nil || e.Weapon == nil || round == 0 {
			return
		}
		switch e.Weapon.Class() {
		case common.EqClassPistols, common.EqClassSMG, common.EqClassHeavy, common.EqClassRifle:
		default:
			return // faca e granada não contam
		}
		slot := slotOf(e.Shooter)
		s := last(slot)
		name := e.Weapon.String()
		limit := accuracyLimit(name)
		air := s.Flags&flagAir != 0
		d.Shots = append(d.Shots, DemoShot{
			Tick: p.GameState().IngameTick(), Slot: slot, Round: round, Weapon: name,
			Speed: s.Speed, Limit: limit, Air: air, Accurate: !air && s.Speed <= limit, Keys: s.Buttons,
		})
	})

	p.RegisterEventHandler(func(e events.GrenadeProjectileThrow) {
		g := e.Projectile
		if g == nil || g.Thrower == nil || round == 0 || g.WeaponInstance == nil {
			return
		}
		slot := slotOf(g.Thrower)
		s := last(slot)
		pos := g.Thrower.Position()
		n := DemoNade{
			ID: len(d.Nades) + 1, Tick: p.GameState().IngameTick(), Slot: slot, Player: g.Thrower.Name,
			Round: round, Type: nadeType(g.WeaponInstance.Type),
			From:  [3]float32{float32(pos.X), float32(pos.Y), float32(pos.Z)},
			Pitch: g.Thrower.ViewDirectionY(), Yaw: g.Thrower.ViewDirectionX(),
			Jump: s.Buttons&btnJump != 0 || s.Flags&flagAir != 0,
			Walk: s.Buttons&btnWalk != 0,
			Duck: s.Buttons&btnDuck != 0 || s.Flags&flagDuck != 0,
			Run:  s.Speed > 130 && s.Buttons&btnWalk == 0,
		}
		switch b := s.Buttons; {
		case b&btnFire != 0 && b&btnAttack2 != 0:
			n.Click = "os dois"
		case b&btnAttack2 != 0:
			n.Click = "direito"
		default:
			n.Click = "esquerdo"
		}
		pitch := n.Pitch
		if pitch > 180 {
			pitch -= 360 // a demo manda o ângulo de 0 a 360; o setang usa -89 a 89
		}
		n.Pitch = pitch
		n.Setpos = fmt.Sprintf("setpos %.2f %.2f %.2f;setang %.2f %.2f 0", n.From[0], n.From[1], n.From[2], pitch, n.Yaw)
		nadeByProjectile[g.UniqueID()] = len(d.Nades)
		d.Nades = append(d.Nades, n)
	})
	p.RegisterEventHandler(func(e events.GrenadeProjectileDestroy) {
		if e.Projectile == nil {
			return
		}
		if i, ok := nadeByProjectile[e.Projectile.UniqueID()]; ok {
			pos := e.Projectile.Position()
			d.Nades[i].Land = [3]float32{float32(pos.X), float32(pos.Y), float32(pos.Z)}
			delete(nadeByProjectile, e.Projectile.UniqueID())
		}
	})

	done := make(chan struct{})
	if progress != nil {
		go func() {
			for {
				select {
				case <-done:
					return
				default:
				}
				progress(float64(p.Progress()))
				select {
				case <-done:
					return
				case <-time.After(300 * time.Millisecond):
				}
			}
		}()
	}
	err = p.ParseToEnd()
	close(done)
	if err != nil && !errors.Is(err, dem.ErrUnexpectedEndOfDemo) {
		return nil, fmt.Errorf("não deu para ler a demo: %w", err)
	}
	for i := range d.Nades {
		d.Nades[i].Map = d.Map
	}

	for slot, pl := range players {
		pl.HasKeys = slotHasKeys[slot]
		ok := 0
		for _, s := range d.Shots {
			if s.Slot == slot {
				pl.Shots++
				if s.Accurate {
					ok++
				}
			}
		}
		if pl.Shots > 0 {
			pl.Accurate = math.Round(float64(ok)/float64(pl.Shots)*1000) / 10
		}
		for _, n := range d.Nades {
			if n.Slot == slot {
				pl.Nades++
			}
		}
		d.Players = append(d.Players, *pl)
	}
	sort.Slice(d.Players, func(i, j int) bool { return strings.ToLower(d.Players[i].Name) < strings.ToLower(d.Players[j].Name) })
	if len(d.Rounds) == 0 {
		return nil, errors.New("a demo não tem rounds jogados")
	}
	return d, nil
}

// DemoTimeline é a linha do tempo de um jogador num round, em colunas (fica leve para a tela).
type DemoTimeline struct {
	TickRate float64      `json:"tickRate"`
	Ticks    []int32      `json:"ticks"`
	Speed    []float32    `json:"speed"`
	Buttons  []uint64     `json:"buttons"`
	Flags    []int        `json:"flags"` // []uint8 viraria texto base64 no JSON
	Pos      [][3]float32 `json:"pos"`
	Angles   [][2]float32 `json:"angles"` // pitch, yaw
	Shots    []DemoShot   `json:"shots"`
	Nades    []DemoNade   `json:"nades"`
}

func (d *demoData) timeline(slot, round int) (*DemoTimeline, error) {
	var r *DemoRound
	for i := range d.Rounds {
		if d.Rounds[i].Num == round {
			r = &d.Rounds[i]
		}
	}
	if r == nil {
		return nil, fmt.Errorf("round %d não existe", round)
	}
	ss := d.samples[slot]
	from := sort.Search(len(ss), func(i int) bool { return int(ss[i].Tick) >= r.Start })
	to := sort.Search(len(ss), func(i int) bool { return int(ss[i].Tick) > r.End })
	t := &DemoTimeline{TickRate: d.TickRate}
	for _, s := range ss[from:to] {
		pitch := s.Pitch
		if pitch > 180 {
			pitch -= 360
		}
		t.Ticks = append(t.Ticks, s.Tick)
		t.Speed = append(t.Speed, float32(math.Round(float64(s.Speed))))
		t.Buttons = append(t.Buttons, s.Buttons)
		t.Flags = append(t.Flags, int(s.Flags))
		t.Pos = append(t.Pos, [3]float32{s.X, s.Y, s.Z})
		t.Angles = append(t.Angles, [2]float32{pitch, s.Yaw})
	}
	for _, s := range d.Shots {
		if s.Slot == slot && s.Round == round {
			t.Shots = append(t.Shots, s)
		}
	}
	for _, n := range d.Nades {
		if n.Slot == slot && n.Round == round {
			t.Nades = append(t.Nades, n)
		}
	}
	return t, nil
}
