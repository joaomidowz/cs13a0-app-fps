package main

import (
	"reflect"
	"strings"
	"testing"
)

const sampleVideo = "\"video.cfg\"\r\n{\r\n\t\"Version\"\t\t\"15\"\r\n\t\"setting.defaultres\"\t\t\"1920\"\r\n\t\"setting.defaultresheight\"\t\t\"1080\"\r\n\t\"setting.msaa_samples\"\t\t\"4\"\r\n\t\"setting.videocfg_shadow_quality\"\t\t\"2\"\r\n\t\"setting.mat_vsync\"\t\t\"0\"\r\n}\r\n"

func TestParseLibraryFolders(t *testing.T) {
	vdf := `"libraryfolders"
{
	"0"
	{
		"path"		"C:\\Program Files (x86)\\Steam"
		"apps" { "730" "123" }
	}
	"1"
	{
		"path"		"D:\\SteamLibrary"
	}
}`
	got := parseLibraryFolders(vdf)
	want := []string{`C:\Program Files (x86)\Steam`, `D:\SteamLibrary`}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestVideoPresetRoundTrip(t *testing.T) {
	applied, originals := applyVideoPreset(sampleVideo)
	for _, s := range competitiveVideo {
		if v, ok := videoValue(applied, s.Key); !ok || v != s.Value {
			t.Fatalf("%s = %q (%v), want %q", s.Key, v, ok, s.Value)
		}
	}
	if *originals["setting.msaa_samples"] != "4" || originals["setting.videocfg_ao_detail"] != nil {
		t.Fatalf("originals wrong: msaa=%v ao=%v", originals["setting.msaa_samples"], originals["setting.videocfg_ao_detail"])
	}
	if !strings.HasSuffix(applied, "}\r\n") || strings.Count(applied, "{") != 1 {
		t.Fatalf("structure broken:\n%s", applied)
	}
	if got := restoreVideoPreset(applied, originals); got != sampleVideo {
		t.Fatalf("restore mismatch:\n%q\nwant\n%q", got, sampleVideo)
	}
}

func TestVideoRestoreKeepsPlayerChanges(t *testing.T) {
	applied, originals := applyVideoPreset(sampleVideo)
	// No jogo, o jogador subiu o MSAA para 2x e mudou a resolução.
	changed := setVideoValue(applied, "setting.msaa_samples", "2")
	changed = setVideoValue(changed, "setting.defaultres", "1280")
	got := restoreVideoPreset(changed, originals)
	if v, _ := videoValue(got, "setting.msaa_samples"); v != "2" {
		t.Fatalf("msaa = %q, want the player's 2", v)
	}
	if v, _ := videoValue(got, "setting.defaultres"); v != "1280" {
		t.Fatalf("defaultres = %q, want 1280", v)
	}
	if v, _ := videoValue(got, "setting.videocfg_shadow_quality"); v != "2" {
		t.Fatalf("shadow = %q, want original 2", v)
	}
	if _, ok := videoValue(got, "setting.videocfg_ao_detail"); ok {
		t.Fatal("ao_detail should have been removed again")
	}
}

func TestVideoResolution(t *testing.T) {
	if got := videoResolution(sampleVideo); got != "1920×1080" {
		t.Fatalf("got %q", got)
	}
}

func TestParseBenchResult(t *testing.T) {
	log := "Loading map...\n[VProf] FPS: Avg=517.3, P1=183.5\nDisconnect\n"
	avg, p1, ok := parseBenchResult(log)
	if !ok || avg != 517.3 || p1 != 183.5 {
		t.Fatalf("got %v %v %v", avg, p1, ok)
	}
	if _, _, ok := parseBenchResult("[VProf] FPS: Average=201, P1=99.0"); !ok {
		t.Fatal("Average= variant not parsed")
	}
	if _, _, ok := parseBenchResult("nothing here"); ok {
		t.Fatal("false positive")
	}
	if _, _, ok := parseBenchResult("fps_max 0\n] cl_showfps 1\nFPS: 300"); ok {
		t.Fatal("false positive on unrelated FPS lines")
	}
}

func TestParseBenchResultVariants(t *testing.T) {
	cases := map[string][2]float64{
		"[VProf] FPS: Avg=517.3, P1=183.5":           {517.3, 183.5},
		"[VProf] FPS: Avg = 517.3 , P1 = 183.5":      {517.3, 183.5},
		"VProf FPS: Average: 201.0, P1: 99.4":        {201.0, 99.4},
		"[VProf] fps: avg=517,3; p1=183,5":           {517.3, 183.5},
		"[VProf] FPS: Avg=412, 1% low=180":           {412, 180},
		"  [VProf]   FPS:  Avg=88.8,  P1=40.1  \r\n": {88.8, 40.1},
	}
	for in, want := range cases {
		avg, p1, ok := parseBenchResult(in)
		if !ok || avg != want[0] || p1 != want[1] {
			t.Errorf("%q -> %v %v %v, want %v", in, avg, p1, ok, want)
		}
	}
	// Com duas rodadas no mesmo log, vale a última.
	avg, _, _ := parseBenchResult("[VProf] FPS: Avg=100.0, P1=50.0\n...\n[VProf] FPS: Avg=200.0, P1=90.0\n")
	if avg != 200 {
		t.Fatalf("expected last result, got %v", avg)
	}
}

func TestLogDiagnostics(t *testing.T) {
	d := logDiagnostics("boot\r\n] map_workshop 3240880604\r\nLoading\r\n[VProf] FPS: Avg=1, P1=1\r\nend")
	if !strings.Contains(d, "map_workshop 3240880604") || !strings.Contains(d, "[VProf]") || !strings.Contains(d, "end") {
		t.Fatalf("diagnostics missing lines:\n%s", d)
	}
}

func TestSummarize(t *testing.T) {
	steps := benchPlan(2, true)
	vals := []struct{ avg, p1 float64 }{{170, 80}, {185, 100}, {230, 120}, {180, 95}, {195, 117}, {248, 140}}
	for i := range steps {
		steps[i].State, steps[i].Avg, steps[i].P1 = "done", vals[i].avg, vals[i].p1
	}
	rows := summarize(steps)
	if len(rows) != 3 || rows[0].Avg != 180 || rows[1].Avg != 195 || rows[2].Avg != 248 {
		t.Fatalf("rows = %+v", rows)
	}
	if rows[0].GainAvg != nil || rows[2].GainAvg == nil || int(*rows[2].GainAvg) != 37 {
		t.Fatalf("gains wrong: %+v", rows)
	}
	if !strings.Contains(reportText(BenchSummary{When: "x", Runs: 2, Rows: rows}), "+37.8%") {
		t.Fatal("report missing gain")
	}
	if !strings.Contains(reportCSV(steps), "Boost;1;185,0;100,0;done") {
		t.Fatalf("csv:\n%s", reportCSV(steps))
	}
}

func TestBenchPlanWithoutVideo(t *testing.T) {
	steps := benchPlan(1, false)
	if len(steps) != 2 || steps[1].Scenario != "Boost" {
		t.Fatalf("steps = %+v", steps)
	}
}

func TestTweakIDsRoundTrip(t *testing.T) {
	in := []string{"power", "dvr", "gpu", "video"}
	if got := parseTweaks(in).ids(); !reflect.DeepEqual(got, in) {
		t.Fatalf("got %q", got)
	}
}
