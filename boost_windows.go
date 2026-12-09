package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type regTweak struct {
	Key, Name, Kind string
	DWord           uint32
	Str             string
}

func boostRegTweaks(t tweakSet, e gameEnv) []regTweak {
	var list []regTweak
	if t.DVR {
		list = append(list,
			// Gravação em segundo plano do Xbox Game Bar: custa FPS mesmo quando você não grava nada.
			regTweak{`System\GameConfigStore`, "GameDVR_Enabled", "dword", 0, ""},
			regTweak{`Software\Microsoft\Windows\CurrentVersion\GameDVR`, "AppCaptureEnabled", "dword", 0, ""},
			// Modo de Jogo do Windows ligado.
			regTweak{`Software\Microsoft\GameBar`, "AutoGameModeEnabled", "dword", 1, ""},
		)
	}
	if t.GPU && e.CS2Exe != "" {
		// "Alto desempenho" em Configurações > Sistema > Vídeo > Elementos gráficos.
		list = append(list, regTweak{`Software\Microsoft\DirectX\UserGpuPreferences`, e.CS2Exe, "string", 0, "GpuPreference=2;"})
	}
	return list
}

func stateFile() string { return filepath.Join(appDataDir(), "state.json") }

func saveState(s savedState) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(stateFile(), b, 0o644)
}

func loadState() (savedState, bool) {
	b, err := os.ReadFile(stateFile())
	if err != nil {
		return savedState{}, false
	}
	var st savedState
	if json.Unmarshal(b, &st) != nil {
		return savedState{}, false
	}
	return st, true
}

// persistentState devolve o estado do modo "Sempre ativo", se ele estiver ligado.
func persistentState() (savedState, bool) {
	st, ok := loadState()
	return st, ok && st.Persistent
}

// applyBoost guarda como o PC está e só então aplica os ajustes. O que já tiver sido aplicado
// fica registrado no state.json e restoreBoost desfaz, mesmo depois de um travamento.
func applyBoost(t tweakSet, e gameEnv) (warnings []string, err error) {
	regs := boostRegTweaks(t, e)
	var st savedState
	for _, r := range regs {
		st.Registry = append(st.Registry, readRegBackup(r.Key, r.Name, r.Kind))
	}
	if t.Power {
		st.PowerScheme = activeScheme()
	}
	if err := saveState(st); err != nil {
		return nil, fmt.Errorf("não deu para salvar o backup dos ajustes: %w", err)
	}

	for _, r := range regs {
		if err := writeReg(r.Key, r.Name, r.Kind, r.DWord, r.Str); err != nil {
			warnings = append(warnings, fmt.Sprintf("Não deu para ajustar %s: %v", r.Name, err))
		}
	}
	if t.Power {
		if err := setPerformancePlan(); err != nil {
			warnings = append(warnings, err.Error())
		}
	}
	if t.Video {
		switch b, err := os.ReadFile(e.VideoFile); {
		case e.VideoFile == "":
			warnings = append(warnings, "Configuração de vídeo do CS2 não encontrada: abra o jogo uma vez e mude qualquer opção de vídeo.")
		case err != nil:
			warnings = append(warnings, "Não deu para ler o cs2_video.txt: "+err.Error())
		default:
			text, originals := applyVideoPreset(string(b))
			st.VideoFile, st.VideoOriginals = e.VideoFile, originals
			if err := saveState(st); err != nil {
				return warnings, fmt.Errorf("não deu para salvar o backup do vídeo: %w", err)
			}
			if err := os.WriteFile(e.VideoFile, []byte(text), 0o644); err != nil {
				warnings = append(warnings, "Não deu para gravar o preset de vídeo: "+err.Error())
			}
		}
	}
	return warnings, nil
}

// restoreBoost desfaz o que estiver no state.json. Devolve false se não havia nada a desfazer.
func restoreBoost() (bool, error) {
	b, err := os.ReadFile(stateFile())
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var st savedState
	if err := json.Unmarshal(b, &st); err != nil {
		_ = os.Remove(stateFile())
		return false, fmt.Errorf("backup dos ajustes corrompido: %w", err)
	}

	var errs []error
	for _, r := range st.Registry {
		if err := restoreReg(r); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", r.Name, err))
		}
	}
	if st.PowerScheme != "" {
		if err := setScheme(st.PowerScheme); err != nil {
			errs = append(errs, fmt.Errorf("plano de energia: %w", err))
		}
	}
	if st.VideoFile != "" {
		if cur, err := os.ReadFile(st.VideoFile); err == nil {
			if err := os.WriteFile(st.VideoFile, []byte(restoreVideoPreset(string(cur), st.VideoOriginals)), 0o644); err != nil {
				errs = append(errs, fmt.Errorf("cs2_video.txt: %w", err))
			}
		}
	}
	// Remove mesmo com erro: tentar de novo a cada abertura não resolveria e ficaria em loop.
	_ = os.Remove(stateFile())
	return true, errors.Join(errs...)
}

func (t tweakSet) count() int {
	n := 0
	for _, on := range []bool{t.Power, t.DVR, t.GPU, t.Prio, t.FPS, t.Video} {
		if on {
			n++
		}
	}
	return n
}
