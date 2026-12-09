package main

import (
	"regexp"
	"strings"
)

type videoSetting struct{ Key, Value string }

// Preset competitivo: tudo no mínimo, menos as sombras dinâmicas, que ficam em "Todas"
// (é o que deixa ver a sombra do inimigo). Chaves iguais às dos presets oficiais do jogo.
var competitiveVideo = []videoSetting{
	{"setting.shaderquality", "0"},
	{"setting.r_texturefilteringquality", "0"}, // bilinear
	{"setting.msaa_samples", "0"},
	{"setting.r_csgo_cmaa_enable", "0"},
	{"setting.videocfg_shadow_quality", "0"},
	{"setting.videocfg_dynamic_shadows", "1"}, // todas
	{"setting.videocfg_texture_detail", "0"},
	{"setting.videocfg_particle_detail", "0"},
	{"setting.videocfg_ao_detail", "0"},
	{"setting.videocfg_parallax_detail", "0"},
	{"setting.videocfg_hdr_detail", "3"}, // desempenho
	{"setting.videocfg_fsr_detail", "0"}, // FSR desligado
	{"setting.mat_vsync", "0"},
	{"setting.r_low_latency", "1"}, // NVIDIA Reflex ligado
}

func videoKeyRe(key string) *regexp.Regexp {
	return regexp.MustCompile(`("` + regexp.QuoteMeta(key) + `"\s+")([^"]*)(")`)
}

func videoValue(text, key string) (string, bool) {
	m := videoKeyRe(key).FindStringSubmatch(text)
	if m == nil {
		return "", false
	}
	return m[2], true
}

func setVideoValue(text, key, value string) string {
	re := videoKeyRe(key)
	if re.MatchString(text) {
		return re.ReplaceAllString(text, "${1}"+value+"${3}")
	}
	nl := "\n"
	if strings.Contains(text, "\r\n") {
		nl = "\r\n"
	}
	line := "\t\"" + key + "\"\t\t\"" + value + "\"" + nl
	if i := strings.LastIndex(text, "}"); i >= 0 {
		return text[:i] + line + text[i:]
	}
	return text + line
}

func removeVideoKey(text, key string) string {
	re := regexp.MustCompile(`(?m)^[ \t]*"` + regexp.QuoteMeta(key) + `"[ \t]+"[^"]*"[ \t]*\r?\n?`)
	return re.ReplaceAllString(text, "")
}

// applyVideoPreset aplica o preset e devolve os valores originais (nil = a chave não existia).
func applyVideoPreset(text string) (string, map[string]*string) {
	originals := map[string]*string{}
	for _, s := range competitiveVideo {
		if v, ok := videoValue(text, s.Key); ok {
			originals[s.Key] = &v
		} else {
			originals[s.Key] = nil
		}
		text = setVideoValue(text, s.Key, s.Value)
	}
	return text, originals
}

// restoreVideoPreset devolve os valores originais só das chaves que ainda estão com o valor do
// preset: se o jogador mudou alguma opção no jogo durante a sessão, a escolha dele fica.
func restoreVideoPreset(text string, originals map[string]*string) string {
	for _, s := range competitiveVideo {
		orig, tracked := originals[s.Key]
		if !tracked {
			continue
		}
		if cur, ok := videoValue(text, s.Key); !ok || cur != s.Value {
			continue
		}
		if orig == nil {
			text = removeVideoKey(text, s.Key)
		} else {
			text = setVideoValue(text, s.Key, *orig)
		}
	}
	return text
}

func videoResolution(text string) string {
	w, ok1 := videoValue(text, "setting.defaultres")
	h, ok2 := videoValue(text, "setting.defaultresheight")
	if !ok1 || !ok2 {
		return ""
	}
	return w + "×" + h
}
