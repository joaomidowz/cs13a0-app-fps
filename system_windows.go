package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/windows/registry"
)

// ---------- Steam e CS2 ----------

type gameEnv struct {
	SteamExe, SteamDir, CS2Exe, VideoFile, ConsoleLog string
}

func detectEnv() (gameEnv, string) {
	var e gameEnv
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Valve\Steam`, registry.QUERY_VALUE)
	if err != nil {
		return e, "Steam não encontrada neste PC."
	}
	if v, _, err := k.GetStringValue("SteamExe"); err == nil && v != "" {
		e.SteamExe = filepath.Clean(strings.ReplaceAll(v, "/", `\`))
	} else if v, _, err := k.GetStringValue("SteamPath"); err == nil && v != "" {
		e.SteamExe = filepath.Join(filepath.Clean(strings.ReplaceAll(v, "/", `\`)), "steam.exe")
	}
	k.Close()
	if e.SteamExe == "" {
		return e, "Steam não encontrada neste PC."
	}
	e.SteamDir = filepath.Dir(e.SteamExe)

	libs := []string{e.SteamDir}
	if b, err := os.ReadFile(filepath.Join(e.SteamDir, "steamapps", "libraryfolders.vdf")); err == nil {
		libs = append(libs, parseLibraryFolders(string(b))...)
	}
	for _, lib := range libs {
		if p := filepath.Join(lib, cs2RelPath); fileExists(p) {
			e.CS2Exe = p
			break
		}
	}
	if e.CS2Exe == "" {
		return e, "CS2 não encontrado nas bibliotecas da Steam."
	}
	// ...\game\bin\win64\cs2.exe -> ...\game\csgo\console.log (gravado com -condebug)
	e.ConsoleLog = filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(e.CS2Exe))), "csgo", "console.log")
	e.VideoFile = findVideoConfig(e.SteamDir)
	return e, ""
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func findVideoConfig(steamDir string) string {
	if k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Valve\Steam\ActiveProcess`, registry.QUERY_VALUE); err == nil {
		id, _, err := k.GetIntegerValue("ActiveUser")
		k.Close()
		if err == nil && id > 0 {
			p := filepath.Join(steamDir, "userdata", strconv.FormatUint(id, 10), cs2AppID, "local", "cfg", "cs2_video.txt")
			if fileExists(p) {
				return p
			}
		}
	}
	// Steam fechada: usa o cs2_video.txt alterado mais recentemente.
	matches, _ := filepath.Glob(filepath.Join(steamDir, "userdata", "*", cs2AppID, "local", "cfg", "cs2_video.txt"))
	var best string
	var bestTime time.Time
	for _, m := range matches {
		if st, err := os.Stat(m); err == nil && st.ModTime().After(bestTime) {
			best, bestTime = m, st.ModTime()
		}
	}
	return best
}

func launchCS2(e gameEnv, args ...string) error {
	cmd := exec.Command(e.SteamExe, append([]string{"-applaunch", cs2AppID}, args...)...)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// launchCS2Direct abre o cs2.exe direto, com a Steam já aberta. É a reserva para quando a Steam
// abre o jogo sem repassar as opções do app. As variáveis SteamAppId/SteamGameId dizem ao jogo
// que ele pertence à Steam em execução, sem ele precisar reabrir por ela.
func launchCS2Direct(e gameEnv, args ...string) error {
	cmd := exec.Command(e.CS2Exe, append([]string{"-steam"}, args...)...)
	cmd.Dir = filepath.Dir(e.CS2Exe)
	cmd.Env = append(os.Environ(), "SteamAppId="+cs2AppID, "SteamGameId="+cs2AppID)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// ---------- plano de energia ----------

var guidRe = regexp.MustCompile(`[0-9a-fA-F]{8}-(?:[0-9a-fA-F]{4}-){3}[0-9a-fA-F]{12}`)

const (
	ultimateTemplate = "e9a42b02-d5df-448d-aa00-03f14749eb61"
	highPerformance  = "8c5e7fda-e8bf-4a96-9a85-a6e23a8c635c"
	balancedPlan     = "381b4222-f694-41f0-9685-ff5bb260df2e"
	powerSaverPlan   = "a1841308-3541-4fab-bc81-f71556f20b4a"
)

func powercfg(args ...string) (string, error) {
	out, err := hiddenCmd("powercfg", args...).Output()
	return string(out), err
}

func activeScheme() string {
	out, _ := powercfg("/getactivescheme")
	return strings.ToLower(guidRe.FindString(out))
}

func setScheme(guid string) error {
	_, err := powercfg("/setactive", guid)
	return err
}

func ultimatePlanFile() string { return filepath.Join(appDataDir(), "ultimate-plan.txt") }

func ultimatePlan() string {
	b, _ := os.ReadFile(ultimatePlanFile())
	return strings.ToLower(strings.TrimSpace(string(b)))
}

// setPerformancePlan ativa o "Desempenho Máximo". Ele vem escondido no Windows, então o modelo é
// duplicado uma vez e reaproveitado; se não der, usa o "Alto desempenho".
func setPerformancePlan() error {
	plan := ultimatePlan()
	if plan != "" {
		if list, _ := powercfg("/list"); !strings.Contains(strings.ToLower(list), plan) {
			plan = ""
		}
	}
	if plan == "" {
		if out, err := powercfg("/duplicatescheme", ultimateTemplate); err == nil {
			if plan = strings.ToLower(guidRe.FindString(out)); plan != "" {
				_ = os.WriteFile(ultimatePlanFile(), []byte(plan), 0o644)
			}
		}
	}
	for _, g := range []string{plan, highPerformance} {
		if g != "" && setScheme(g) == nil {
			return nil
		}
	}
	return errors.New("não deu para trocar o plano de energia (comum em notebooks com Modern Standby); seguindo sem ele")
}

func schemeName(guid string) string {
	switch guid {
	case "":
		return "—"
	case balancedPlan:
		return "Equilibrado"
	case highPerformance:
		return "Alto desempenho"
	case powerSaverPlan:
		return "Economia de energia"
	case ultimatePlan():
		return "Desempenho Máximo"
	}
	return "Personalizado"
}

// ---------- informações do PC ----------

type SystemInfo struct {
	CPU        string `json:"cpu"`
	GPU        string `json:"gpu"`
	RAM        string `json:"ram"`
	OS         string `json:"os"`
	Power      string `json:"power"`
	Resolution string `json:"resolution"`
}

func (s SystemInfo) text() string {
	return fmt.Sprintf("CPU: %s\r\nGPU: %s\r\nRAM: %s\r\nSistema: %s\r\nResolução no CS2: %s",
		s.CPU, s.GPU, s.RAM, s.OS, s.Resolution)
}

func collectSystemInfo(e gameEnv) SystemInfo {
	var s SystemInfo
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\CentralProcessor\0`, registry.QUERY_VALUE); err == nil {
		v, _, _ := k.GetStringValue("ProcessorNameString")
		s.CPU = strings.Join(strings.Fields(v), " ")
		k.Close()
	}
	s.GPU = gpuNames()
	if ram := totalRAM(); ram > 0 {
		s.RAM = fmt.Sprintf("%d GB", (ram+(1<<29))>>30)
	}
	s.OS = windowsName()
	s.Power = schemeName(activeScheme())
	if e.VideoFile != "" {
		if b, err := os.ReadFile(e.VideoFile); err == nil {
			s.Resolution = videoResolution(string(b))
		}
	}
	return s
}

func gpuNames() string {
	const class = `SYSTEM\CurrentControlSet\Control\Class\{4d36e968-e325-11ce-bfc1-08002be10318}`
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, class, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return ""
	}
	defer k.Close()
	subs, _ := k.ReadSubKeyNames(-1)
	var names []string
	seen := map[string]bool{}
	for _, sub := range subs {
		if len(sub) != 4 { // 0000, 0001, ...
			continue
		}
		sk, err := registry.OpenKey(k, sub, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		desc, _, err := sk.GetStringValue("DriverDesc")
		ver, _, _ := sk.GetStringValue("DriverVersion")
		sk.Close()
		if err != nil || desc == "" || seen[desc] || strings.Contains(desc, "Basic") || strings.Contains(desc, "Remote") || strings.Contains(desc, "Virtual") {
			continue
		}
		seen[desc] = true
		if ver != "" {
			desc += " · driver " + friendlyDriver(desc, ver)
		}
		names = append(names, desc)
	}
	return strings.Join(names, " + ")
}

// friendlyDriver mostra a versão da NVIDIA como o jogador conhece (32.0.15.6636 -> 566.36).
func friendlyDriver(gpu, ver string) string {
	if !strings.Contains(strings.ToUpper(gpu), "NVIDIA") {
		return ver
	}
	parts := strings.Split(ver, ".")
	if len(parts) != 4 {
		return ver
	}
	d := parts[2] + parts[3]
	if len(d) < 5 {
		return ver
	}
	d = d[len(d)-5:]
	return d[:3] + "." + d[3:]
}

func windowsName() string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion`, registry.QUERY_VALUE)
	if err != nil {
		return "Windows"
	}
	defer k.Close()
	name, _, _ := k.GetStringValue("ProductName")
	build, _, _ := k.GetStringValue("CurrentBuild")
	display, _, _ := k.GetStringValue("DisplayVersion")
	// O registro continua dizendo "Windows 10" no Windows 11; o build é que diferencia.
	if n, _ := strconv.Atoi(build); n >= 22000 {
		name = strings.Replace(name, "Windows 10", "Windows 11", 1)
	}
	if display != "" {
		name += " " + display
	}
	return name
}
