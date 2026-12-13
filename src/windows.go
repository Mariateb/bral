package main

import (
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf16"
)

const taskName = "bral - collecte des offres"

// runPowerShell exécute un script PowerShell sans ouvrir de fenêtre.
func runPowerShell(script string) (string, error) {
	u := utf16.Encode([]rune(script))
	b := make([]byte, len(u)*2)
	for i, v := range u {
		b[2*i], b[2*i+1] = byte(v), byte(v>>8)
	}
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass",
		"-EncodedCommand", base64.StdEncoding.EncodeToString(b))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func psQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

func xmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;").Replace(s)
}

// Identifiant d'application de Windows PowerShell : toujours enregistré, donc les toasts s'affichent.
const toastAppID = `{1AC14E77-02E7-4E5D-B744-2EB1AE5198B7}\WindowsPowerShell\v1.0\powershell.exe`

// toast affiche une notification Windows. Un clic ouvre link (si c'est une URL http).
func toast(title string, lines []string, link string) error {
	var texts strings.Builder
	for i, t := range append([]string{title}, lines...) {
		if i >= 3 {
			break
		}
		if t != "" {
			texts.WriteString("<text>" + xmlEscape(t) + "</text>")
		}
	}
	launch := ""
	if strings.HasPrefix(link, "http") {
		launch = fmt.Sprintf(` activationType="protocol" launch="%s"`, xmlEscape(link))
	}
	xml := fmt.Sprintf(`<toast%s><visual><binding template="ToastGeneric">%s</binding></visual></toast>`, launch, texts.String())
	script := `[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] | Out-Null
[Windows.Data.Xml.Dom.XmlDocument, Windows.Data.Xml.Dom.XmlDocument, ContentType = WindowsRuntime] | Out-Null
$xml = New-Object Windows.Data.Xml.Dom.XmlDocument
$xml.LoadXml(` + psQuote(xml) + `)
[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier(` + psQuote(toastAppID) + `).Show((New-Object Windows.UI.Notifications.ToastNotification $xml))`
	out, err := runPowerShell(script)
	if err != nil {
		logf("notification échouée : %v %s", err, out)
	}
	return err
}

// installTask (ré)installe la tâche planifiée qui lance « bral.exe collecte » chaque jour.
// Elle tourne avec le compte de l'utilisateur, seulement quand il est connecté (pour les notifications),
// et rattrape une exécution manquée si l'ordinateur était éteint.
func installTask(hour string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	script := fmt.Sprintf(`$ErrorActionPreference = 'Stop'
$a = New-ScheduledTaskAction -Execute %s -Argument 'collecte' -WorkingDirectory %s
$t = New-ScheduledTaskTrigger -Daily -At %s
$s = New-ScheduledTaskSettingsSet -StartWhenAvailable -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -ExecutionTimeLimit (New-TimeSpan -Minutes 15)
Register-ScheduledTask -TaskName %s -Action $a -Trigger $t -Settings $s -Description %s -Force | Out-Null`,
		psQuote(exe), psQuote(filepath.Dir(exe)), psQuote(hour), psQuote(taskName),
		psQuote("Récupère et note les offres d'emploi (bral), rappelle les relances."))
	if out, err := runPowerShell(script); err != nil {
		return fmt.Errorf("%v : %s", err, strings.TrimSpace(out))
	}
	return nil
}

func removeTask() error {
	_, err := runPowerShell(`Unregister-ScheduledTask -TaskName ` + psQuote(taskName) + ` -Confirm:$false`)
	return err
}

// openAppWindow ouvre l'interface dans une fenêtre Edge sans barre d'adresse (ou le navigateur par défaut).
func openAppWindow(url string) {
	for _, p := range []string{
		filepath.Join(os.Getenv("ProgramFiles(x86)"), `Microsoft\Edge\Application\msedge.exe`),
		filepath.Join(os.Getenv("ProgramFiles"), `Microsoft\Edge\Application\msedge.exe`),
	} {
		if _, err := os.Stat(p); err == nil {
			if exec.Command(p, "--app="+url, "--window-size=1400,900").Start() == nil {
				return
			}
		}
	}
	_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}
