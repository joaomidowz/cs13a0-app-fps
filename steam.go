package main

import (
	"regexp"
	"strings"
)

const (
	cs2AppID   = "730"
	workshopID = "3240880604" // CS2 FPS BENCHMARK DUST2

	// Relativo à pasta de uma biblioteca da Steam.
	cs2RelPath = `steamapps\common\Counter-Strike Global Offensive\game\bin\win64\cs2.exe`
)

var libraryPathRe = regexp.MustCompile(`"path"\s+"([^"]+)"`)

// parseLibraryFolders devolve as pastas de biblioteca listadas no libraryfolders.vdf.
func parseLibraryFolders(vdf string) []string {
	var libs []string
	for _, m := range libraryPathRe.FindAllStringSubmatch(vdf, -1) {
		libs = append(libs, strings.ReplaceAll(m[1], `\\`, `\`))
	}
	return libs
}
