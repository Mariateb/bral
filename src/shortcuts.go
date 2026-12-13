package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"bral/icone"
)

var iconPNG = icone.PNG(64)

func serveIcon(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "max-age=86400")
	_, _ = w.Write(iconPNG)
}

// createShortcuts crée « bral » sur le Bureau et dans le menu Démarrer.
func createShortcuts() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	ico := filepath.Join(filepath.Dir(exe), "bral.ico")
	if err := os.WriteFile(ico, icone.ICO(), 0o644); err != nil {
		return err
	}
	script := fmt.Sprintf(`$ErrorActionPreference = 'Stop'
$sh = New-Object -ComObject WScript.Shell
foreach ($dir in @([Environment]::GetFolderPath('Desktop'), [Environment]::GetFolderPath('Programs'))) {
  $l = $sh.CreateShortcut((Join-Path $dir 'bral.lnk'))
  $l.TargetPath = %s
  $l.WorkingDirectory = %s
  $l.IconLocation = %s
  $l.Description = 'Offres d''emploi notées et suivi des candidatures'
  $l.Save()
}`, psQuote(exe), psQuote(filepath.Dir(exe)), psQuote(ico+",0"))
	if out, err := runPowerShell(script); err != nil {
		return fmt.Errorf("%v : %s", err, strings.TrimSpace(out))
	}
	return nil
}
