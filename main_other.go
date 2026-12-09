//go:build !windows

package main

import (
	"fmt"
	"os"
)

// O app só faz sentido no Windows; nos outros sistemas compilam só as partes testáveis.
func main() {
	fmt.Fprintln(os.Stderr, "CS13A0 Client roda só no Windows. Compile com GOOS=windows.")
	os.Exit(1)
}
