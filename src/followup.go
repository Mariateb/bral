package main

import (
	"fmt"
	"math"
	"sort"
	"time"
)

const dateFmt = "2006-01-02"

// NextStep : la prochaine chose à faire pour une candidature.
type NextStep struct {
	Date  string // AAAA-MM-JJ, vide s'il n'y a rien de prévu
	Label string
	State string // retard | aujourdhui | bientot | plus_tard | sans_reponse | close
	Days  int    // jours avant l'échéance (négatif = en retard)
}

func parseDate(s string) (time.Time, bool) {
	t, err := time.ParseInLocation(dateFmt, s, time.Local)
	return t, err == nil
}

func today() time.Time {
	y, m, d := time.Now().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.Local)
}

func isClosed(status string) bool {
	return status == "refus" || status == "offre" || status == "abandon"
}

// nextStep calcule la prochaine relance :
//   - après la candidature : relance au bout de delais[0] jours, puis delais[1] jours après la 1re relance…
//   - après un entretien : relance au bout de apres_entretien_jours ;
//   - une date saisie à la main l'emporte.
func nextStep(a Application, f FollowupSettings) NextStep {
	if isClosed(a.Status) {
		return NextStep{Label: AppStatusLabels[a.Status], State: "close"}
	}
	var due time.Time
	label := ""
	if t, ok := parseDate(a.ManualNext); ok {
		due, label = t, "Relance prévue"
	} else if a.Status == "entretien" {
		last := lastEvent(a, "entretien")
		if t, ok := parseDate(last); ok {
			due, label = t.AddDate(0, 0, f.AfterInterview), "Relancer après l'entretien"
		}
	} else {
		lastContact, _ := parseDate(a.AppliedOn)
		n := 0
		for _, e := range a.Events {
			if e.Kind == "relance" {
				n++
				if t, ok := parseDate(e.Date); ok && t.After(lastContact) {
					lastContact = t
				}
			}
		}
		if n >= len(f.Delays) {
			return NextStep{Label: fmt.Sprintf("Sans réponse après %d relance(s)", n), State: "sans_reponse"}
		}
		due, label = lastContact.AddDate(0, 0, f.Delays[n]), fmt.Sprintf("Relance n°%d", n+1)
	}
	if due.IsZero() {
		return NextStep{Label: "Date inconnue", State: "plus_tard"}
	}
	days := int(math.Round(due.Sub(today()).Hours() / 24)) // arrondi : les changements d'heure font 23 h ou 25 h
	state := "plus_tard"
	switch {
	case days < 0:
		state = "retard"
	case days == 0:
		state = "aujourdhui"
	case days <= 3:
		state = "bientot"
	}
	return NextStep{Date: due.Format(dateFmt), Label: label, State: state, Days: days}
}

func lastEvent(a Application, kind string) string {
	last := ""
	for _, e := range a.Events {
		if e.Kind == kind && e.Date > last {
			last = e.Date
		}
	}
	return last
}

func lastActionDate(a Application) string {
	last := a.AppliedOn
	for _, e := range a.Events {
		if e.Date > last {
			last = e.Date
		}
	}
	return last
}

type AppView struct {
	Application
	Next NextStep
	Last string
}

func appViews(apps []Application, f FollowupSettings) []AppView {
	views := make([]AppView, len(apps))
	for i, a := range apps {
		views[i] = AppView{a, nextStep(a, f), lastActionDate(a)}
	}
	rank := map[string]int{"retard": 0, "aujourdhui": 1, "bientot": 2, "plus_tard": 3, "sans_reponse": 4, "close": 5}
	sort.SliceStable(views, func(i, j int) bool {
		ri, rj := rank[views[i].Next.State], rank[views[j].Next.State]
		if ri != rj {
			return ri < rj
		}
		if views[i].Next.Date != views[j].Next.Date {
			return views[i].Next.Date < views[j].Next.Date
		}
		return views[i].AppliedOn > views[j].AppliedOn
	})
	return views
}

func dueCount(apps []Application, f FollowupSettings) int {
	n := 0
	for _, a := range apps {
		if s := nextStep(a, f).State; s == "retard" || s == "aujourdhui" {
			n++
		}
	}
	return n
}
