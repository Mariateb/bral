// bral — veille d'offres d'emploi notées sur 10, suivi des candidatures et des relances.
//
//	bral.exe            ouvre l'application (fenêtre Edge en mode application)
//	bral.exe collecte   collecte pour tous les profils + notifications (lancé par la tâche planifiée)
package main

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync/atomic"
	"time"
)

const addr = "127.0.0.1:8765"

func main() {
	initRoot()
	defer func() {
		if r := recover(); r != nil {
			logf("plantage : %v", r)
		}
	}()
	if len(os.Args) > 1 && os.Args[1] == "collecte" {
		runScheduledCollect()
		return
	}
	serve()
}

// ----------------------------------------------------------------- collecte planifiée

func runScheduledCollect() {
	s := loadSettings()
	problems := map[string]bool{}
	for _, name := range listProfiles() {
		p, err := loadProfile(name)
		if err != nil {
			logf("%v", err)
			continue
		}
		res := collectProfile(s, p)
		appendLog(p, res.Messages)

		if p.Info.Notify.Enabled {
			threshold := int(p.Info.Notify.MinNote * 10)
			var best []Offer
			for _, o := range res.Added {
				if o.Analysis.Score >= threshold {
					best = append(best, o)
				}
			}
			sort.SliceStable(best, func(i, j int) bool { return best[i].Analysis.Score > best[j].Analysis.Score })
			for i, o := range best {
				if i == 3 {
					_ = toast(fmt.Sprintf("%s : %d autre(s) offre(s) à %s/10 ou plus", name, len(best)-3, fmtNote(threshold)),
						[]string{"Ouvrez bral pour les voir."}, "")
					break
				}
				details := strings.Join(nonEmpty(o.Analysis.Info.Contract, o.Analysis.Info.Salary, remoteText(o.Analysis.Info.Remote)), " · ")
				_ = toast(fmt.Sprintf("%s/10 · %s", fmtNote(o.Analysis.Score), o.Title),
					[]string{nonEmptyOr(o.Company, "Entreprise non précisée") + " · " + city(o.Location), details}, o.URL)
			}
		}
		if res.Failed {
			for _, m := range res.Messages {
				problems[m] = true
			}
		}

		// Rappel des relances du jour.
		apps := loadApps(p)
		var due []AppView
		for _, v := range appViews(apps, p.Info.Followup) {
			if v.Next.State == "retard" || v.Next.State == "aujourdhui" {
				due = append(due, v)
			}
		}
		if len(due) > 0 {
			var lines []string
			for i, v := range due {
				if i == 2 {
					break
				}
				lines = append(lines, v.Company+" · "+v.Title)
			}
			_ = toast(fmt.Sprintf("%s : %d relance(s) à faire", name, len(due)), lines, "")
		}
	}
	if len(problems) > 0 {
		var lines []string
		for m := range problems {
			lines = append(lines, m)
		}
		sort.Strings(lines)
		_ = toast("bral : la collecte a un problème", lines, "")
	}
}

func remoteText(r string) string {
	if r == "" {
		return ""
	}
	return "télétravail " + strings.ToLower(r)
}

func nonEmptyOr(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

// ----------------------------------------------------------------- application

var (
	lastPing atomic.Int64
	byeAt    atomic.Int64
)

func serve() {
	// Déjà ouverte ? On montre simplement une nouvelle fenêtre.
	if r, err := (&http.Client{Timeout: time.Second}).Post("http://"+addr+"/ping", "text/plain", nil); err == nil {
		r.Body.Close()
		openAppWindow("http://" + addr + "/")
		return
	}

	if len(listProfiles()) == 0 {
		if _, err := createProfile("Mon profil", ""); err != nil {
			logf("création du profil : %v", err)
		}
	}
	s := loadSettings()
	if exe, _ := os.Executable(); s.TaskExe != exe && s.TaskExe != "disabled" {
		if err := installTask(s.CollectHour); err != nil {
			logf("tâche planifiée : %v", err)
		} else {
			s.TaskExe = exe
		}
	}
	_ = saveSettings(s)
	for _, name := range listProfiles() { // les règles de notation ont pu changer : on renote tout
		if p, err := loadProfile(name); err == nil {
			offers := loadOffers(p)
			rescoreAll(p, offers)
			_ = saveOffers(p, offers)
		}
	}

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		logf("impossible d'écouter sur %s : %v", addr, err)
		return
	}
	lastPing.Store(time.Now().UnixNano())
	go watchdog()
	if os.Getenv("BRAL_NO_WINDOW") == "" { // utilisé pour les tests
		go openAppWindow("http://" + addr + "/")
	}
	logf("bral démarré sur http://%s (dossier %s)", addr, rootDir)
	if err := http.Serve(ln, newRouter()); err != nil {
		logf("serveur arrêté : %v", err)
	}
}

// watchdog arrête l'application quand la fenêtre est fermée : la page envoie un « ping »
// régulier, et un « bye » en se fermant. Sans nouvelle page 8 s après un « bye », on quitte.
func watchdog() {
	for {
		time.Sleep(2 * time.Second)
		now, lp, b := time.Now().UnixNano(), lastPing.Load(), byeAt.Load()
		if b > 0 && lp < b && now-b > int64(8*time.Second) {
			logf("fenêtre fermée : arrêt")
			os.Exit(0)
		}
		if now-lp > int64(150*time.Second) {
			logf("plus de fenêtre ouverte : arrêt")
			os.Exit(0)
		}
	}
}
