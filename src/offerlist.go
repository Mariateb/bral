package main

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
)

// Colonnes triables du tableau des offres, avec leur ordre par défaut.
var offerSorts = map[string]string{"note": "desc", "date": "desc", "salaire": "desc", "entreprise": "asc", "lieu": "asc"}

func salaryKey(o Offer) int {
	if _, hi, ok := annualSalary(o.Analysis.Info.Salary); ok {
		return hi
	}
	return -1
}

// sortOfferList trie la liste affichée. Les offres sans valeur (salaire, date…) restent toujours en bas.
func sortOfferList(list []Offer, key string, desc bool) {
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		var cmp int
		switch key {
		case "date":
			cmp = strings.Compare(a.Published, b.Published)
			if a.Published == "" || b.Published == "" {
				return a.Published != ""
			}
		case "salaire":
			sa, sb := salaryKey(a), salaryKey(b)
			if sa < 0 || sb < 0 {
				return sa >= 0 && sb < 0
			}
			cmp = sa - sb
		case "entreprise":
			cmp = strings.Compare(normalize(a.Company), normalize(b.Company))
			if a.Company == "" || b.Company == "" {
				return a.Company != ""
			}
		case "lieu":
			cmp = strings.Compare(normalize(city(a.Location)), normalize(city(b.Location)))
			if a.Location == "" || b.Location == "" {
				return a.Location != ""
			}
		default:
			cmp = a.Analysis.Score - b.Analysis.Score
		}
		if cmp == 0 {
			return a.Analysis.Score > b.Analysis.Score
		}
		if desc {
			return cmp > 0
		}
		return cmp < 0
	})
}

// actionBulkStatus change le statut de plusieurs offres cochées d'un coup.
func actionBulkStatus(w http.ResponseWriter, r *http.Request, c ctx) {
	_ = r.ParseForm()
	st := r.FormValue("statut")
	if st != "nouveau" && st != "favori" && st != "ignore" {
		http.Error(w, "statut inconnu", 400)
		return
	}
	ids := map[string]bool{}
	for _, id := range r.Form["ids"] {
		ids[id] = true
	}
	n, skipped := 0, 0
	dataMu.Lock()
	offers := loadOffers(c.P)
	for i := range offers {
		if !ids[offers[i].ID] {
			continue
		}
		if offers[i].Status == "postule" { // une candidature en cours ne se change pas d'ici
			skipped++
			continue
		}
		if offers[i].Status != st {
			offers[i].Status = st
			n++
		}
	}
	_ = saveOffers(c.P, offers)
	dataMu.Unlock()
	switch {
	case len(ids) == 0:
		flash("Aucune offre cochée.")
	default:
		msg := fmt.Sprintf("%d offre(s) passée(s) en « %s ».", n, OfferStatusLabels[st])
		if skipped > 0 {
			msg += fmt.Sprintf(" %d offre(s) déjà postulée(s) laissée(s) telle(s) quelle(s).", skipped)
		}
		flash(msg)
	}
	redirect(w, r, back(r, "/offres"))
}
