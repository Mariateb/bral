package main

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// JSearch (RapidAPI, éditeur OpenWeb Ninja) : offres de Google pour l'emploi.
// Forfait gratuit « Basic » : 200 requêtes / mois. 1 intitulé recherché = 1 requête par collecte.
// /search a été retiré en 2026 au profit de /search-v2 (offres dans data.jobs).
const (
	jsearchHost = "jsearch.p.rapidapi.com"
	jsearchURL  = "https://" + jsearchHost + "/search-v2"
)

type jsJob struct {
	JobID        string  `json:"job_id"`
	Title        string  `json:"job_title"`
	Employer     string  `json:"employer_name"`
	Publisher    string  `json:"job_publisher"`
	City         string  `json:"job_city"`
	State        string  `json:"job_state"`
	Location     string  `json:"job_location"`
	Country      string  `json:"job_country"`
	ApplyLink    string  `json:"job_apply_link"`
	GoogleLink   string  `json:"job_google_link"`
	EmployType   string  `json:"job_employment_type"`
	Description  string  `json:"job_description"`
	Posted       string  `json:"job_posted_at_datetime_utc"`
	SalaryString string  `json:"job_salary_string"`
	MinSalary    float64 `json:"job_min_salary"`
	MaxSalary    float64 `json:"job_max_salary"`
	SalaryPeriod string  `json:"job_salary_period"`
}

type CollectResult struct {
	Added     []Offer
	Messages  []string
	Remaining string
	Failed    bool
}

func datePosted(days int) string {
	switch {
	case days <= 1:
		return "today"
	case days <= 3:
		return "3days"
	case days <= 7:
		return "week"
	}
	return "month"
}

func jobToOffer(j jsJob) Offer {
	h := sha1.Sum([]byte(j.JobID))
	loc := strings.Join(nonEmpty(j.City, j.State), ", ")
	if loc == "" {
		loc = j.Location
	}
	salary := j.SalaryString
	if salary == "" && j.MinSalary > 0 {
		hi := j.MaxSalary
		if hi == 0 {
			hi = j.MinSalary
		}
		salary = fmt.Sprintf("%.0f – %.0f €", j.MinSalary, hi)
		switch strings.ToUpper(j.SalaryPeriod) {
		case "MONTH":
			salary += " /mois"
		case "HOUR":
			salary += " /h"
		}
	}
	contract := map[string]string{"CONTRACTOR": "Freelance", "INTERN": "Stage", "PARTTIME": "Temps partiel"}[strings.ToUpper(j.EmployType)]
	src := "JSearch"
	if j.Publisher != "" {
		src += " · " + j.Publisher
	}
	link := j.ApplyLink
	if link == "" {
		link = j.GoogleLink
	}
	return Offer{
		ID: "js-" + hex.EncodeToString(h[:])[:16], Source: src, Title: strings.TrimSpace(j.Title),
		Company: strings.TrimSpace(j.Employer), Location: loc, Contract: contract, Salary: salary,
		URL: link, Description: j.Description, Published: firstN(j.Posted, 10),
		FetchedAt: time.Now().Format("2006-01-02T15:04:05"), Status: "nouveau",
	}
}

func searchJSearch(client *http.Client, key, query string, maxAge int) ([]jsJob, string, error) {
	q := url.Values{
		"query": {query + " CDI"}, "country": {"fr"}, "language": {"fr"}, "num_pages": {"1"},
		"date_posted": {datePosted(maxAge)}, "employment_types": {"FULLTIME"},
	}
	var resp *http.Response
	var err error
	for attempt := 0; attempt < 2; attempt++ { // l'API est parfois lente : un nouvel essai si délai dépassé
		req, _ := http.NewRequest("GET", jsearchURL+"?"+q.Encode(), nil)
		req.Header.Set("X-RapidAPI-Key", key)
		req.Header.Set("X-RapidAPI-Host", jsearchHost)
		resp, err = client.Do(req)
		var ne net.Error
		if err == nil || !(errors.As(err, &ne) && ne.Timeout()) {
			break
		}
	}
	if err != nil {
		return nil, "", fmt.Errorf("« %s » : pas de réponse (%v)", query, err)
	}
	defer resp.Body.Close()
	remaining := resp.Header.Get("x-ratelimit-requests-remaining")
	switch {
	case resp.StatusCode == 429:
		return nil, remaining, errQuota
	case resp.StatusCode == 401 || resp.StatusCode == 403:
		return nil, remaining, errKey
	case resp.StatusCode != 200:
		return nil, remaining, fmt.Errorf("« %s » : HTTP %d", query, resp.StatusCode)
	}
	var body struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, remaining, fmt.Errorf("« %s » : réponse illisible", query)
	}
	var wrapped struct {
		Jobs []jsJob `json:"jobs"`
	}
	if json.Unmarshal(body.Data, &wrapped) == nil && wrapped.Jobs != nil {
		return wrapped.Jobs, remaining, nil
	}
	var direct []jsJob // ancien format : liste directe
	_ = json.Unmarshal(body.Data, &direct)
	return direct, remaining, nil
}

var (
	errQuota = errors.New("quota mensuel JSearch atteint (forfait gratuit : 200 requêtes / mois)")
	errKey   = errors.New("clé JSearch refusée : vérifiez-la dans les Réglages et l'abonnement au forfait Basic")
)

// collectProfile interroge JSearch pour chaque intitulé « à rechercher » du profil,
// note les nouvelles offres et les enregistre.
func collectProfile(s Settings, p Profile) CollectResult {
	var res CollectResult
	if s.JSearchKey == "" {
		res.Messages = append(res.Messages, "Aucune clé JSearch : ajoutez-la dans les Réglages.")
		res.Failed = true
		return res
	}
	var queries []string
	for _, ps := range p.Postes {
		if ps.Search && strings.TrimSpace(ps.Title) != "" {
			queries = append(queries, ps.Title)
		}
	}
	if len(queries) == 0 {
		res.Messages = append(res.Messages, "Aucun intitulé coché « Rechercher » dans le profil.")
		res.Failed = true
		return res
	}
	client := &http.Client{Timeout: 90 * time.Second}
	found := map[string]Offer{}
	var errs []string
	for _, q := range queries {
		jobs, remaining, err := searchJSearch(client, s.JSearchKey, q, s.MaxAgeDays)
		if remaining != "" {
			res.Remaining = remaining
		}
		if err == errQuota || err == errKey {
			errs = append(errs, err.Error())
			break
		}
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		for _, j := range jobs {
			o := jobToOffer(j)
			found[o.ID] = o
		}
	}
	res.Messages = append(res.Messages, fmt.Sprintf("JSearch : %d offre(s) reçue(s) pour %d recherche(s).", len(found), len(queries)))
	for _, e := range errs {
		res.Messages = append(res.Messages, "Erreur : "+e)
	}
	if len(found) == 0 && len(errs) > 0 {
		res.Failed = true
	}

	dataMu.Lock()
	defer dataMu.Unlock()
	offers := loadOffers(p)
	seenID := map[string]bool{}
	seenKey := map[string]bool{}
	for _, o := range offers {
		seenID[o.ID] = true
		seenKey[strings.ToLower(o.Title+"|"+o.Company)] = true
	}
	excluded := 0
	for _, o := range found {
		k := strings.ToLower(o.Title + "|" + o.Company)
		if seenID[o.ID] || (o.Company != "" && seenKey[k]) {
			continue
		}
		seenID[o.ID], seenKey[k] = true, true
		o.Analysis = analyze(&o, p)
		if o.Analysis.Info.Excluded != "" {
			o.Status = "ignore"
			excluded++
		} else {
			res.Added = append(res.Added, o)
		}
		offers = append(offers, o)
	}
	offers = pruneOffers(offers)
	sortOffers(offers)
	if err := saveOffers(p, offers); err != nil {
		res.Messages = append(res.Messages, "Erreur d'enregistrement : "+err.Error())
	}
	res.Messages = append(res.Messages, fmt.Sprintf("%d nouvelle(s) offre(s) ajoutée(s).", len(res.Added)))
	if excluded > 0 {
		res.Messages = append(res.Messages, fmt.Sprintf("%d offre(s) ignorée(s) automatiquement (exclusions du profil).", excluded))
	}
	if res.Remaining != "" {
		res.Messages = append(res.Messages, fmt.Sprintf("Requêtes JSearch restantes ce mois-ci : %s.", res.Remaining))
	}
	return res
}

// pruneOffers retire les offres jamais traitées (nouvelles ou ignorées) récupérées il y a plus de 90 jours.
func pruneOffers(offers []Offer) []Offer {
	limit := time.Now().AddDate(0, 0, -90).Format("2006-01-02")
	out := offers[:0]
	for _, o := range offers {
		if (o.Status == "nouveau" || o.Status == "ignore") && firstN(o.FetchedAt, 10) < limit {
			continue
		}
		out = append(out, o)
	}
	return out
}

func nonEmpty(xs ...string) []string {
	var out []string
	for _, x := range xs {
		if strings.TrimSpace(x) != "" {
			out = append(out, x)
		}
	}
	return out
}

func firstN(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
