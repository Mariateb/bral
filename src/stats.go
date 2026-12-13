package main

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type WeekBar struct {
	Label  string // « 08/12 »
	Count  int
	Height int // en % de la plus haute barre
	Title  string
}

func mondayOf(t time.Time) time.Time {
	t = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.Local)
	return t.AddDate(0, 0, -((int(t.Weekday()) + 6) % 7))
}

func pageStats(w http.ResponseWriter, r *http.Request, c ctx) {
	apps := loadApps(c.P)
	offers := loadOffers(c.P)

	// Candidatures par semaine (12 dernières semaines).
	start := mondayOf(time.Now()).AddDate(0, 0, -7*11)
	counts := make([]int, 12)
	for _, a := range apps {
		if t, ok := parseDate(a.AppliedOn); ok && !t.Before(start) {
			if k := int(t.Sub(start).Hours() / 24 / 7); k >= 0 && k < 12 {
				counts[k]++
			}
		}
	}
	maxC := 0
	for _, n := range counts {
		maxC = max(maxC, n)
	}
	weeks := make([]WeekBar, 12)
	for k, n := range counts {
		d := start.AddDate(0, 0, 7*k)
		h := 0
		if maxC > 0 {
			h = n * 100 / maxC
		}
		weeks[k] = WeekBar{d.Format("02/01"), n, h,
			fmt.Sprintf("Semaine du %s : %d candidature(s)", d.Format("02/01/2006"), n)}
	}

	// Réponses : premier entretien, refus ou offre après la candidature.
	answered, interviews, delaySum, delayN := 0, 0, 0, 0
	byStatus := map[string]int{}
	for _, a := range apps {
		byStatus[a.Status]++
		applied, okA := parseDate(a.AppliedOn)
		gotAnswer, gotInterview := false, false
		for _, e := range a.Events {
			if e.Kind == "entretien" || e.Kind == "refus" || e.Kind == "offre" {
				if !gotAnswer && okA {
					if t, ok := parseDate(e.Date); ok && !t.Before(applied) {
						delaySum += int(t.Sub(applied).Hours()/24 + 0.5)
						delayN++
					}
				}
				gotAnswer = true
			}
			if e.Kind == "entretien" || e.Kind == "offre" {
				gotInterview = true
			}
		}
		if gotAnswer {
			answered++
		}
		if gotInterview {
			interviews++
		}
	}
	rate, delay := "—", "—"
	if len(apps) > 0 {
		rate = strconv.Itoa(answered*100/len(apps)) + " %"
	}
	if delayN > 0 {
		delay = fmt.Sprintf("%d j", (delaySum+delayN/2)/delayN)
	}

	good, sum := 0, 0
	for _, o := range offers {
		sum += o.Analysis.Score
		if o.Analysis.Score >= 70 {
			good++
		}
	}
	avg := "—"
	if len(offers) > 0 {
		avg = fmtNote(sum / len(offers))
	}
	thisWeek := counts[11]
	demand, demandBase := demandedSkills(offers)

	render(w, c, "stats.html", map[string]any{
		"Weeks": weeks, "MaxWeek": maxC, "Apps": len(apps), "ThisWeek": thisWeek,
		"Answered": answered, "Rate": rate, "Interviews": interviews, "Delay": delay,
		"Offers": len(offers), "Good": good, "Avg": avg, "ByStatus": byStatus,
		"AppStatuses": []string{"postule", "relance", "entretien", "offre", "refus", "abandon"},
		"Demand": demand, "DemandBase": demandBase,
	})
}

// ----------------------------------------------------------------- export CSV

// exportCSV écrit un fichier CSV (séparateur « ; », UTF-8 avec BOM : s'ouvre tel quel dans Excel)
// dans bral\exports\ puis le montre dans l'Explorateur.
func exportCSV(w http.ResponseWriter, r *http.Request, c ctx) {
	kind := r.PathValue("type")
	var rows [][]string
	switch kind {
	case "offres":
		rows = append(rows, []string{"Note /10", "Intitulé", "Entreprise", "Lieu", "Contrat", "Salaire", "Années d'expérience",
			"Niveau", "Télétravail", "Statut", "Publiée", "Récupérée", "Source", "Compétences en commun", "Manques", "Lien", "Notes"})
		for _, o := range loadOffers(c.P) {
			i := o.Analysis.Info
			var skills []string
			for _, m := range o.Analysis.Matched {
				skills = append(skills, m.Name)
			}
			years := ""
			if i.Years > 0 {
				years = strconv.Itoa(i.Years)
			}
			rows = append(rows, []string{fmtNote(o.Analysis.Score), o.Title, o.Company, o.Location, i.Contract, i.Salary, years,
				i.Level, i.Remote, OfferStatusLabels[o.Status], o.Published, firstN(o.FetchedAt, 10), o.Source,
				strings.Join(skills, ", "), strings.Join(o.Analysis.Gaps, ", "), o.URL, o.Notes})
		}
	case "candidatures":
		rows = append(rows, []string{"Intitulé", "Entreprise", "Lieu", "Statut", "Date de candidature", "Nombre de relances",
			"Dernière action", "Prochaine étape", "Date prochaine étape", "Contact", "Lien", "Notes", "Historique"})
		for _, v := range appViews(loadApps(c.P), c.P.Info.Followup) {
			relances := 0
			var hist []string
			for _, e := range v.Events {
				if e.Kind == "relance" {
					relances++
				}
				h := e.Date + " " + EventLabels[e.Kind]
				if e.Note != "" {
					h += " (" + e.Note + ")"
				}
				hist = append(hist, h)
			}
			rows = append(rows, []string{v.Title, v.Company, v.Location, AppStatusLabels[v.Status], v.AppliedOn,
				strconv.Itoa(relances), v.Last, v.Next.Label, v.Next.Date, v.Contact, v.URL, v.Notes, strings.Join(hist, " | ")})
		}
	default:
		http.NotFound(w, r)
		return
	}
	dir := filepath.Join(rootDir, "exports")
	path := filepath.Join(dir, fmt.Sprintf("%s_%s_%s.csv", kind, safeProfileName(c.S.ActiveProfile), time.Now().Format("2006-01-02_15h04")))
	err := os.MkdirAll(dir, 0o755)
	var f *os.File
	if err == nil {
		f, err = os.Create(path)
	}
	if err == nil {
		_, _ = f.WriteString("\xef\xbb\xbf")
		cw := csv.NewWriter(f)
		cw.Comma = ';'
		cw.UseCRLF = true
		_ = cw.WriteAll(rows)
		err = f.Close()
	}
	if err != nil {
		flash("Export impossible : " + err.Error())
	} else {
		flash(fmt.Sprintf("%d ligne(s) exportée(s) dans exports\\%s", len(rows)-1, filepath.Base(path)))
		cmd := exec.Command("explorer.exe")
		cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + path + `"`}
		_ = cmd.Start()
	}
	redirect(w, r, back(r, "/"+kind))
}
