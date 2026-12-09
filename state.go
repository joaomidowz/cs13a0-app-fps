package main

// savedState é o que foi mudado no PC e como era antes. Vai para o disco ANTES de qualquer
// mudança, para dar para desfazer mesmo se o app for fechado à força ou o PC desligar.
type savedState struct {
	PowerScheme    string             `json:"powerScheme,omitempty"`
	Registry       []regBackup        `json:"registry,omitempty"`
	VideoFile      string             `json:"videoFile,omitempty"`
	VideoOriginals map[string]*string `json:"videoOriginals,omitempty"`

	// Persistent é o modo "Sempre ativo": os ajustes ficam até a pessoa desligar, valem para o
	// CS2 aberto por qualquer lugar (Steam, FACEIT, GC) e não são desfeitos quando o app abre ou fecha.
	Persistent bool     `json:"persistent,omitempty"`
	Since      string   `json:"since,omitempty"`
	Tweaks     []string `json:"tweaks,omitempty"`
}

type regBackup struct {
	Key     string `json:"key"` // sempre em HKEY_CURRENT_USER
	Name    string `json:"name"`
	Kind    string `json:"kind"` // "dword" ou "string"
	Existed bool   `json:"existed"`
	DWord   uint32 `json:"dword,omitempty"`
	Str     string `json:"str,omitempty"`
}

// tweakSet são os ajustes que o usuário ligou na tela FPS+.
type tweakSet struct {
	Power, DVR, GPU, Prio, FPS, Video bool
}

func (t tweakSet) ids() []string {
	var ids []string
	for _, x := range []struct {
		id string
		on bool
	}{{"power", t.Power}, {"dvr", t.DVR}, {"gpu", t.GPU}, {"prio", t.Prio}, {"fps", t.FPS}, {"video", t.Video}} {
		if x.on {
			ids = append(ids, x.id)
		}
	}
	return ids
}

func parseTweaks(ids []string) tweakSet {
	var t tweakSet
	for _, id := range ids {
		switch id {
		case "power":
			t.Power = true
		case "dvr":
			t.DVR = true
		case "gpu":
			t.GPU = true
		case "prio":
			t.Prio = true
		case "fps":
			t.FPS = true
		case "video":
			t.Video = true
		}
	}
	return t
}
