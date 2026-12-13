package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// ----------------------------------------------------------------- salaire

var salaryNumRe = regexp.MustCompile(`(\d{1,3}(?:[\s.\x{202f}\x{a0}]\d{3})+|\d+(?:[.,]\d+)?)\s*([kK])?`)

// annualSalary lit un salaire écrit librement (« 38K€ », « 40k€ - 48k€ », « 45 000 € », « 3 200 €/mois »)
// et renvoie la fourchette annuelle brute en euros. ok = false si rien d'exploitable.
func annualSalary(s string) (lo, hi int, ok bool) {
	t := strings.ToLower(s)
	if strings.Contains(t, "/h") || strings.Contains(t, "heure") || strings.Contains(t, "hour") {
		return 0, 0, false
	}
	monthly := strings.Contains(t, "mois") || strings.Contains(t, "month") || strings.Contains(t, "mensuel")
	var vals []int
	for _, m := range salaryNumRe.FindAllStringSubmatch(t, -1) {
		num := strings.NewReplacer(" ", "", ".", "", " ", "", " ", "").Replace(m[1])
		if m[2] != "" || strings.Contains(m[1], ",") { // 42k, 42,5k
			num = strings.Replace(m[1], ",", ".", 1)
		}
		f, err := strconv.ParseFloat(num, 64)
		if err != nil {
			continue
		}
		if m[2] != "" {
			f *= 1000
		}
		v := int(f)
		if monthly && v < 15000 {
			v *= 12
		}
		if v >= 12000 && v <= 400000 {
			vals = append(vals, v)
		}
	}
	if len(vals) == 0 {
		return 0, 0, false
	}
	lo, hi = vals[0], vals[0]
	for _, v := range vals[1:] {
		lo, hi = min(lo, v), max(hi, v)
	}
	return lo, hi, true
}

// salaryPoints compare la fourchette au salaire minimum souhaité (en k€).
func salaryPoints(salary string, minK int) (string, int) {
	if minK <= 0 || salary == "" {
		return "", 0
	}
	lo, hi, ok := annualSalary(salary)
	if !ok {
		return "", 0
	}
	want := minK * 1000
	switch {
	case lo >= want:
		return fmt.Sprintf("Salaire ≥ %d k€ souhaités", minK), 5
	case hi >= want:
		return fmt.Sprintf("Salaire atteignable (%d k€ souhaités)", minK), 2
	}
	return fmt.Sprintf("Salaire < %d k€ souhaités", minK), -15
}

// ----------------------------------------------------------------- exclusions

// exclusionReason indique pourquoi l'offre doit être ignorée automatiquement ("" sinon).
func exclusionReason(o *Offer, p Profile) string {
	company := normalize(o.Company)
	for _, c := range p.Info.Exclude.Companies {
		if n := normalize(c); n != "" && company != "" && strings.Contains(company, n) {
			return "entreprise exclue : " + c
		}
	}
	title := normalize(o.Title)
	for _, w := range p.Info.Exclude.Words {
		if n := normalize(w); n != "" && hasWord(title, n) {
			return "mot exclu dans l'intitulé : " + w
		}
	}
	return ""
}

// applyExclusions passe en « ignorée » les offres nouvelles qui correspondent aux exclusions.
func applyExclusions(p Profile, offers []Offer) int {
	n := 0
	for i := range offers {
		if offers[i].Status == "nouveau" && offers[i].Analysis.Info.Excluded != "" {
			offers[i].Status = "ignore"
			n++
		}
	}
	return n
}
