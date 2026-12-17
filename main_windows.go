package main

import (
	_ "embed"
	"log"
	"os"
	"path/filepath"
	"runtime"

	webview2 "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
)

//go:embed ui/index.html
var indexHTML string

const (
	iconID           = 2 // o rsrc grava o manifesto como 1 e o grupo de ícones como 2
	idYes            = 6
	webview2Download = "https://go.microsoft.com/fwlink/p/?LinkId=2124703"
)

// A janela do WebView2 precisa ficar sempre na mesma thread do sistema.
func init() { runtime.LockOSThread() }

func main() {
	if f, err := os.OpenFile(filepath.Join(appDataDir(), "app.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644); err == nil {
		log.SetOutput(f)
		defer f.Close()
	}

	app := newApp()
	app.startup()
	defer app.shutdown()

	width, height := windowSize(1280, 820)
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		AutoFocus: true,
		DataPath:  filepath.Join(appDataDir(), "WebView2"),
		WindowOptions: webview2.WindowOptions{
			Title: "CS13A0 Client", Width: width, Height: height, IconId: iconID, Center: true,
		},
	})
	if w == nil {
		msg := "Falta o Microsoft Edge WebView2 Runtime, que o app usa para desenhar a janela.\n\nQuer abrir a página de download da Microsoft?"
		if messageBox("CS13A0 Client", msg, windows.MB_YESNO|windows.MB_ICONWARNING) == idYes {
			_ = shellOpen(webview2Download)
		}
		return
	}
	defer w.Destroy()
	app.hwnd = uintptr(w.Window())

	minW, minH := windowSize(1000, 640)
	w.SetSize(int(minW), int(minH), webview2.HintMin)

	bindings := map[string]any{
		"app_status":       app.Status,
		"app_play":         app.Play,
		"app_benchStart":   app.BenchStart,
		"app_benchCancel":  app.BenchCancel,
		"app_openResults":  app.OpenResults,
		"app_openWorkshop": app.OpenWorkshop,
		"app_openLogs":     app.OpenLogs,
		"app_alwaysOn":     app.ActivateAlways,
		"app_alwaysOff":    app.DeactivateAlways,
		"app_demoOpen":     app.DemoOpen,
		"app_demoTimeline": app.DemoTimeline,
		"app_demoNades":    app.DemoNades,
		"app_copy":         app.Copy,
		"app_libList":      app.LibraryList,
		"app_libSave":      app.LibrarySave,
		"app_libDelete":    app.LibraryDelete,
	}
	for name, fn := range bindings {
		if err := w.Bind(name, fn); err != nil {
			log.Fatalf("bind %s: %v", name, err)
		}
	}
	w.SetHtml(indexHTML)
	w.Run()
}
