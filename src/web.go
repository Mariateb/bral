package main

import (
	"crypto/sha1"
	"embed"
	"encoding/hex"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed templates/*.html
var tplFS embed.FS

var (
	pages   = map[string]*template.Template{}
	flashMu sync.Mutex
	flashes []string
)

func flash(msgs ...string) {
	flashMu.Lock()
	flashes = append(flashes, msgs...)
	flashMu.Unlock()
}

func takeFlash() []string {
	flashMu.Lock()
	defer flashMu.Unlock()
	f := flashes
	flashes = nil
	return f
}

func fmtNote(score int) string {
	return strings.Replace(fmt.Sprintf("%.1f", float64(score)/10), ".", ",", 1)
}

func city(loc string) string { return strings.TrimSpace(strings.Split(loc, ",")[0]) }

var funcs = template.FuncMap{
	"note": fmtNote,
	"noteClass": func(score int) string {
		switch {
		case score >= 70:
			return "s-hi"
		case score >= 45:
			return "s-mid"
		}
		return "s-lo"
	},
	"pts": func(p int) string {
		return strings.Replace(fmt.Sprintf("%+.1f", float64(p)/10), ".", ",", 1)
	},
	"lvl":         func(c string) string { return LevelLabels[c] },
	"offerStatus": func(c string) string { return OfferStatusLabels[c] },
	"appStatus":   func(c string) string { return AppStatusLabels[c] },
	"eventLabel":  func(c string) string { return EventLabels[c] },
	"date": func(s string) string {
		if t, ok := parseDate(firstN(s, 10)); ok {
			return t.Format("02/01/2006")
		}
		return s
	},
	"city": city,
	"arrow": func(cur, key string, desc bool) string {
		if cur != key {
			return ""
		}
		if desc {
			return " ↓"
		}
		return " ↑"
	},
	"join": strings.Join,
	"add":  func(a, b int) int { return a + b },
	"days": func(n int) string {
		switch {
		case n == 0:
			return "aujourd'hui"
		case n == 1:
			return "demain"
		case n > 1:
			return fmt.Sprintf("dans %d j", n)
		case n == -1:
			return "en retard d'1 j"
		}
		return fmt.Sprintf("en retard de %d j", -n)
	},
	"ints": func(xs []int) string {
		parts := make([]string, len(xs))
		for i, x := range xs {
			parts[i] = strconv.Itoa(x)
		}
		return strings.Join(parts, ", ")
	},
	"floatFR": func(f float64) string {
		return strings.TrimSuffix(strings.TrimSuffix(strings.Replace(fmt.Sprintf("%.1f", f), ".", ",", 1), "0"), ",")
	},
}

func loadTemplates() {
	files, _ := fs.Glob(tplFS, "templates/*.html")
	for _, f := range files {
		name := strings.TrimPrefix(f, "templates/")
		if name == "base.html" {
			continue
		}
		pages[name] = template.Must(template.New("base.html").Funcs(funcs).ParseFS(tplFS, "templates/base.html", f))
	}
}

// ctx : profil actif et données communes à toutes les pages.
type ctx struct {
	S Settings
	P Profile
}

func current() (ctx, error) {
	s := loadSettings()
	p, err := loadProfile(s.ActiveProfile)
	return ctx{s, p}, err
}

func render(w http.ResponseWriter, c ctx, page string, data map[string]any) {
	if data == nil {
		data = map[string]any{}
	}
	data["Profiles"] = listProfiles()
	data["Active"] = c.S.ActiveProfile
	data["Due"] = dueCount(loadApps(c.P), c.P.Info.Followup)
	data["Flash"] = takeFlash()
	data["Page"] = strings.TrimSuffix(page, ".html")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := pages[page].Execute(w, data); err != nil {
		logf("rendu %s : %v", page, err)
	}
}

func redirect(w http.ResponseWriter, r *http.Request, url string) {
	http.Redirect(w, r, url, http.StatusSeeOther)
}

func back(r *http.Request, def string) string {
	if b := r.FormValue("back"); strings.HasPrefix(b, "/") {
		return b
	}
	return def
}

func todayStr() string { return time.Now().Format(dateFmt) }

func shortHash(s string) string {
	h := sha1.Sum([]byte(s))
	return hex.EncodeToString(h[:])[:12]
}

// withProfile charge le profil actif ; en cas d'erreur, renvoie vers la page Profil.
func withProfile(h func(http.ResponseWriter, *http.Request, ctx)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := current()
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		h(w, r, c)
	}
}

func newRouter() http.Handler {
	loadTemplates()
	m := http.NewServeMux()
	m.HandleFunc("POST /ping", func(w http.ResponseWriter, r *http.Request) { lastPing.Store(time.Now().UnixNano()) })
	m.HandleFunc("POST /bye", func(w http.ResponseWriter, r *http.Request) { byeAt.Store(time.Now().UnixNano()) })
	m.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) { redirect(w, r, "/offres") })

	m.HandleFunc("GET /offres", withProfile(pageOffers))
	m.HandleFunc("POST /offres/lot", withProfile(actionBulkStatus))
	m.HandleFunc("POST /collecter", withProfile(actionCollect))
	m.HandleFunc("POST /renoter", withProfile(actionRescore))
	m.HandleFunc("GET /offre/{id}", withProfile(pageOffer))
	m.HandleFunc("POST /offre/{id}/statut", withProfile(actionOfferStatus))
	m.HandleFunc("POST /offre/{id}/postuler", withProfile(actionApply))
	m.HandleFunc("GET /importer", withProfile(func(w http.ResponseWriter, r *http.Request, c ctx) { render(w, c, "importer.html", map[string]any{"Pre": PageOffer{}}) }))
	m.HandleFunc("POST /importer", withProfile(actionImport))
	m.HandleFunc("POST /importer/lien", withProfile(actionImportURL))

	m.HandleFunc("GET /candidatures", withProfile(pageApps))
	m.HandleFunc("POST /candidatures/ajouter", withProfile(actionAddApp))
	m.HandleFunc("GET /candidature/{id}", withProfile(pageApp))
	m.HandleFunc("POST /candidature/{id}/action", withProfile(actionAppEvent))
	m.HandleFunc("POST /candidature/{id}/modifier", withProfile(actionAppEdit))
	m.HandleFunc("POST /candidature/{id}/supprimer", withProfile(actionAppDelete))

	m.HandleFunc("GET /icone.png", serveIcon)
	m.HandleFunc("POST /reglages/raccourcis", func(w http.ResponseWriter, r *http.Request) {
		if err := createShortcuts(); err != nil {
			flash("Impossible de créer les raccourcis : " + err.Error())
		} else {
			flash("Raccourcis « bral » créés sur le Bureau et dans le menu Démarrer.")
		}
		redirect(w, r, "/reglages")
	})
	m.HandleFunc("GET /stats", withProfile(pageStats))
	m.HandleFunc("POST /profil/competence", withProfile(actionAddSkill))
	m.HandleFunc("POST /export/{type}", withProfile(exportCSV))

	m.HandleFunc("GET /profil", withProfile(pageProfile))
	m.HandleFunc("POST /profil", withProfile(actionProfileSave))
	m.HandleFunc("POST /profils/nouveau", withProfile(actionProfileNew))
	m.HandleFunc("POST /profils/choisir", actionProfileSwitch)

	m.HandleFunc("GET /reglages", withProfile(pageSettings))
	m.HandleFunc("POST /reglages", withProfile(actionSettingsSave))
	m.HandleFunc("POST /reglages/test-notif", func(w http.ResponseWriter, r *http.Request) {
		if err := toast("7,8/10 · Ingénieur Machine Learning (essai)", []string{"Entreprise exemple · Avignon", "CDI · 40k€ - 48k€"}, ""); err != nil {
			flash("La notification a échoué : " + err.Error())
		} else {
			flash("Notification d'essai envoyée.")
		}
		redirect(w, r, "/reglages")
	})
	return m
}

// ----------------------------------------------------------------- offres

func pageOffers(w http.ResponseWriter, r *http.Request, c ctx) {
	status := r.URL.Query().Get("statut")
	if status == "" {
		status = "actives"
	}
	noteMin, _ := strconv.ParseFloat(strings.Replace(r.URL.Query().Get("note_min"), ",", ".", 1), 64)
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	all := loadOffers(c.P)
	counts := map[string]int{}
	var list []Offer
	for _, o := range all {
		counts[o.Status]++
		switch {
		case status == "actives" && o.Status != "nouveau" && o.Status != "favori":
			continue
		case status != "actives" && status != "toutes" && o.Status != status:
			continue
		case float64(o.Analysis.Score) < noteMin*10:
			continue
		case q != "" && !strings.Contains(strings.ToLower(o.Title+" "+o.Company+" "+o.Location), q):
			continue
		}
		list = append(list, o)
	}
	sortKey, desc := r.URL.Query().Get("tri"), r.URL.Query().Get("ordre") != "asc"
	if _, ok := offerSorts[sortKey]; !ok {
		sortKey, desc = "note", true
	}
	sortOfferList(list, sortKey, desc)
	base := url.Values{"statut": {status}, "q": {r.URL.Query().Get("q")}}
	if noteMin > 0 {
		base.Set("note_min", strconv.FormatFloat(noteMin, 'f', -1, 64))
	}
	sortLinks := map[string]string{}
	for k, def := range offerSorts {
		v := url.Values{}
		for kk, vv := range base {
			v[kk] = vv
		}
		v.Set("tri", k)
		ord := def
		if k == sortKey {
			ord = map[bool]string{true: "asc", false: "desc"}[desc]
		}
		v.Set("ordre", ord)
		sortLinks[k] = "/offres?" + v.Encode()
	}
	here := url.Values{}
	for kk, vv := range base {
		here[kk] = vv
	}
	here.Set("tri", sortKey)
	here.Set("ordre", map[bool]string{true: "desc", false: "asc"}[desc])
	render(w, c, "offres.html", map[string]any{
		"Offers": list, "Counts": counts, "Status": status, "NoteMin": noteMin, "Q": r.URL.Query().Get("q"),
		"Sort": sortKey, "Desc": desc, "SortLinks": sortLinks, "Here": "/offres?" + here.Encode(),
		"Statuses": OfferStatuses, "ActiveCount": counts["nouveau"] + counts["favori"], "Total": len(all),
	})
}

func actionCollect(w http.ResponseWriter, r *http.Request, c ctx) {
	res := collectProfile(c.S, c.P)
	appendLog(c.P, res.Messages)
	flash(res.Messages...)
	redirect(w, r, "/offres")
}

func actionRescore(w http.ResponseWriter, r *http.Request, c ctx) {
	dataMu.Lock()
	offers := loadOffers(c.P)
	nx := rescoreAll(c.P, offers)
	_ = saveOffers(c.P, offers)
	dataMu.Unlock()
	flash(fmt.Sprintf("%d offre(s) renotée(s).", len(offers)) + exclMsg(nx))
	redirect(w, r, "/offres")
}

func findOffer(offers []Offer, id string) int {
	for i := range offers {
		if offers[i].ID == id {
			return i
		}
	}
	return -1
}

func pageOffer(w http.ResponseWriter, r *http.Request, c ctx) {
	offers := loadOffers(c.P)
	i := findOffer(offers, r.PathValue("id"))
	if i < 0 {
		http.NotFound(w, r)
		return
	}
	appID := ""
	for _, a := range loadApps(c.P) {
		if a.OfferID == offers[i].ID {
			appID = a.ID
		}
	}
	render(w, c, "offre.html", map[string]any{
		"O": offers[i], "Description": plainText(offers[i].Description), "AppID": appID,
		"CleanTitle": cleanTitle(offers[i].Title),
	})
}

func actionOfferStatus(w http.ResponseWriter, r *http.Request, c ctx) {
	st := r.FormValue("statut")
	if st != "nouveau" && st != "favori" && st != "ignore" && st != "garder" {
		http.Error(w, "statut inconnu", 400)
		return
	}
	dataMu.Lock()
	offers := loadOffers(c.P)
	if i := findOffer(offers, r.PathValue("id")); i >= 0 {
		if st != "garder" && offers[i].Status != "postule" {
			offers[i].Status = st
		}
		if n := r.FormValue("notes"); r.Form.Has("notes") {
			offers[i].Notes = n
		}
		_ = saveOffers(c.P, offers)
	}
	dataMu.Unlock()
	redirect(w, r, back(r, "/offre/"+r.PathValue("id")))
}

func actionApply(w http.ResponseWriter, r *http.Request, c ctx) {
	dataMu.Lock()
	defer dataMu.Unlock()
	offers := loadOffers(c.P)
	i := findOffer(offers, r.PathValue("id"))
	if i < 0 {
		http.NotFound(w, r)
		return
	}
	o := &offers[i]
	o.Status = "postule"
	_ = saveOffers(c.P, offers)
	apps := loadApps(c.P)
	for _, a := range apps {
		if a.OfferID == o.ID {
			redirect(w, r, "/candidature/"+a.ID)
			return
		}
	}
	d := todayStr()
	a := Application{
		ID: "c-" + shortHash(o.ID), OfferID: o.ID, Title: cleanTitle(o.Title), Company: o.Company,
		Location: o.Location, URL: o.URL, Status: "postule", AppliedOn: d,
		Events: []Event{{Date: d, Kind: "candidature"}},
	}
	apps = append(apps, a)
	_ = saveApps(c.P, apps)
	flash("Candidature enregistrée. Première relance prévue dans " + strconv.Itoa(c.P.Info.Followup.Delays[0]) + " jours.")
	redirect(w, r, "/candidature/"+a.ID)
}

func actionImport(w http.ResponseWriter, r *http.Request, c ctx) {
	title := strings.TrimSpace(r.FormValue("intitule"))
	desc := strings.TrimSpace(r.FormValue("description"))
	if title == "" || desc == "" {
		flash("L'intitulé et la description sont obligatoires.")
		redirect(w, r, "/importer")
		return
	}
	o := Offer{
		ID: "man-" + shortHash(title+"|"+r.FormValue("entreprise")+"|"+r.FormValue("url")+"|"+firstN(desc, 200)),
		Source: "Ajout manuel", Title: title, Company: strings.TrimSpace(r.FormValue("entreprise")),
		Location: strings.TrimSpace(r.FormValue("lieu")), Contract: strings.TrimSpace(r.FormValue("contrat")),
		Salary: strings.TrimSpace(r.FormValue("salaire")), PostalCode: postalRe.FindString(r.FormValue("lieu")),
		URL: strings.TrimSpace(r.FormValue("url")), Description: desc, Published: todayStr(),
		FetchedAt: time.Now().Format("2006-01-02T15:04:05"), Status: "nouveau",
	}
	o.Analysis = analyze(&o, c.P)
	if o.Analysis.Info.Excluded != "" {
		flash("Offre ajoutée mais ignorée automatiquement (" + o.Analysis.Info.Excluded + ").")
		o.Status = "ignore"
	}
	dataMu.Lock()
	offers := loadOffers(c.P)
	if findOffer(offers, o.ID) < 0 {
		offers = append(offers, o)
		sortOffers(offers)
		_ = saveOffers(c.P, offers)
	}
	dataMu.Unlock()
	redirect(w, r, "/offre/"+o.ID)
}

// ----------------------------------------------------------------- candidatures

func findApp(apps []Application, id string) int {
	for i := range apps {
		if apps[i].ID == id {
			return i
		}
	}
	return -1
}

func pageApps(w http.ResponseWriter, r *http.Request, c ctx) {
	views := appViews(loadApps(c.P), c.P.Info.Followup)
	counts := map[string]int{}
	for _, v := range views {
		counts[v.Next.State]++
		if v.Status == "entretien" {
			counts["entretien"]++
		}
	}
	showClosed := r.URL.Query().Get("closes") == "1"
	var list []AppView
	for _, v := range views {
		if showClosed || v.Next.State != "close" {
			list = append(list, v)
		}
	}
	render(w, c, "candidatures.html", map[string]any{
		"Apps": list, "Counts": counts, "ShowClosed": showClosed, "Today": todayStr(), "Total": len(views),
	})
}

func pageApp(w http.ResponseWriter, r *http.Request, c ctx) {
	apps := loadApps(c.P)
	i := findApp(apps, r.PathValue("id"))
	if i < 0 {
		http.NotFound(w, r)
		return
	}
	a := apps[i]
	events := make([]Event, len(a.Events))
	for k := range a.Events { // plus récent en premier
		events[k] = a.Events[len(a.Events)-1-k]
	}
	to, subj, body, mailto := relanceMail(a, c.P.Info)
	render(w, c, "candidature.html", map[string]any{
		"MailTo": to, "MailSubject": subj, "MailBody": body, "MailLink": template.URL(mailto),
		"A": AppView{a, nextStep(a, c.P.Info.Followup), lastActionDate(a)}, "Events": events,
		"Today": todayStr(), "Followup": c.P.Info.Followup,
	})
}

func actionAddApp(w http.ResponseWriter, r *http.Request, c ctx) {
	title := strings.TrimSpace(r.FormValue("intitule"))
	if title == "" {
		flash("L'intitulé du poste est obligatoire.")
		redirect(w, r, "/candidatures")
		return
	}
	d := r.FormValue("date")
	if _, ok := parseDate(d); !ok {
		d = todayStr()
	}
	a := Application{
		ID: "c-man-" + shortHash(title+time.Now().String()), Title: title,
		Company: strings.TrimSpace(r.FormValue("entreprise")), Location: strings.TrimSpace(r.FormValue("lieu")),
		URL: strings.TrimSpace(r.FormValue("url")), Contact: strings.TrimSpace(r.FormValue("contact")),
		Status: "postule", AppliedOn: d, Events: []Event{{Date: d, Kind: "candidature"}},
	}
	dataMu.Lock()
	apps := append(loadApps(c.P), a)
	_ = saveApps(c.P, apps)
	dataMu.Unlock()
	redirect(w, r, "/candidature/"+a.ID)
}

func actionAppEvent(w http.ResponseWriter, r *http.Request, c ctx) {
	kind := r.FormValue("type")
	d := r.FormValue("date")
	if _, ok := parseDate(d); !ok {
		d = todayStr()
	}
	dataMu.Lock()
	defer dataMu.Unlock()
	apps := loadApps(c.P)
	i := findApp(apps, r.PathValue("id"))
	if i < 0 {
		http.NotFound(w, r)
		return
	}
	a := &apps[i]
	note := strings.TrimSpace(r.FormValue("note"))
	switch kind {
	case "relance":
		a.Status = "relance"
	case "entretien", "refus", "offre", "abandon":
		a.Status = kind
	case "reouverture":
		a.Status = "postule"
		if lastEvent(*a, "relance") != "" {
			a.Status = "relance"
		}
	default:
		http.Error(w, "action inconnue", 400)
		return
	}
	a.ManualNext = "" // une nouvelle action remplace la date de relance saisie à la main
	a.Events = append(a.Events, Event{Date: d, Kind: kind, Note: note})
	_ = saveApps(c.P, apps)
	redirect(w, r, back(r, "/candidature/"+a.ID))
}

func actionAppEdit(w http.ResponseWriter, r *http.Request, c ctx) {
	dataMu.Lock()
	defer dataMu.Unlock()
	apps := loadApps(c.P)
	i := findApp(apps, r.PathValue("id"))
	if i < 0 {
		http.NotFound(w, r)
		return
	}
	a := &apps[i]
	a.Title = nonEmptyOr(strings.TrimSpace(r.FormValue("intitule")), a.Title)
	a.Company = strings.TrimSpace(r.FormValue("entreprise"))
	a.Location = strings.TrimSpace(r.FormValue("lieu"))
	a.URL = strings.TrimSpace(r.FormValue("url"))
	a.Contact = strings.TrimSpace(r.FormValue("contact"))
	a.Notes = strings.TrimSpace(r.FormValue("notes"))
	if d := r.FormValue("date_candidature"); d != "" {
		if _, ok := parseDate(d); ok {
			a.AppliedOn = d
			for k := range a.Events {
				if a.Events[k].Kind == "candidature" {
					a.Events[k].Date = d
				}
			}
		}
	}
	a.ManualNext = ""
	if _, ok := parseDate(r.FormValue("relance_manuelle")); ok {
		a.ManualNext = r.FormValue("relance_manuelle")
	}
	_ = saveApps(c.P, apps)
	flash("Candidature enregistrée.")
	redirect(w, r, "/candidature/"+a.ID)
}

func actionAppDelete(w http.ResponseWriter, r *http.Request, c ctx) {
	dataMu.Lock()
	defer dataMu.Unlock()
	apps := loadApps(c.P)
	i := findApp(apps, r.PathValue("id"))
	if i < 0 {
		http.NotFound(w, r)
		return
	}
	offerID := apps[i].OfferID
	apps = append(apps[:i], apps[i+1:]...)
	_ = saveApps(c.P, apps)
	if offerID != "" {
		offers := loadOffers(c.P)
		if k := findOffer(offers, offerID); k >= 0 && offers[k].Status == "postule" {
			offers[k].Status = "favori"
			_ = saveOffers(c.P, offers)
		}
	}
	flash("Candidature supprimée.")
	redirect(w, r, "/candidatures")
}

// ----------------------------------------------------------------- profil

func pageProfile(w http.ResponseWriter, r *http.Request, c ctx) {
	searched := 0
	for _, ps := range c.P.Postes {
		if ps.Search {
			searched++
		}
	}
	render(w, c, "profil.html", map[string]any{
		"P": c.P, "Searched": searched, "Monthly": searched * 30,
		"Levels": []string{"maitrise", "experience", "notions"}, "LevelPoints": levelPoints,
	})
}

var intRe = regexp.MustCompile(`\d+`)

func actionProfileSave(w http.ResponseWriter, r *http.Request, c ctx) {
	_ = r.ParseForm()
	p := c.P
	n, _ := strconv.Atoi(r.FormValue("p_count"))
	p.Postes = []Poste{}
	for i := 0; i < n; i++ {
		k := strconv.Itoa(i)
		t := strings.TrimSpace(r.FormValue("p_titre_" + k))
		if t == "" || r.FormValue("p_suppr_"+k) == "on" {
			continue
		}
		p.Postes = append(p.Postes, Poste{Title: t, Search: r.FormValue("p_rech_"+k) == "on"})
	}
	n, _ = strconv.Atoi(r.FormValue("c_count"))
	p.Skills = []Skill{}
	seen := map[string]bool{}
	for i := 0; i < n; i++ {
		k := strconv.Itoa(i)
		name := strings.TrimSpace(r.FormValue("c_nom_" + k))
		key := normalize(name)
		if name == "" || r.FormValue("c_suppr_"+k) == "on" || seen[key] {
			continue
		}
		seen[key] = true
		lvl := r.FormValue("c_niveau_" + k)
		if _, ok := LevelLabels[lvl]; !ok {
			lvl = "experience"
		}
		syn := splitList(r.FormValue("c_syn_" + k))
		if r.FormValue("c_new_"+k) == "1" && len(syn) == 0 {
			syn = builtinSynonyms[key]
		}
		if syn == nil {
			syn = []string{}
		}
		p.Skills = append(p.Skills, Skill{Name: name, Level: lvl, Synonyms: syn})
	}
	p.Info.Zone = Zone{
		HomeDepartments: splitList(r.FormValue("zone_dom_dep")), HomeKeywords: splitList(r.FormValue("zone_dom_villes")),
		NearDepartments: splitList(r.FormValue("zone_pro_dep")), NearKeywords: splitList(r.FormValue("zone_pro_villes")),
	}
	p.Info.Notify.Enabled = r.FormValue("notif_actif") == "on"
	if f, err := strconv.ParseFloat(strings.Replace(r.FormValue("notif_min"), ",", ".", 1), 64); err == nil && f >= 0 && f <= 10 {
		p.Info.Notify.MinNote = f
	}
	var delays []int
	for _, d := range intRe.FindAllString(r.FormValue("relance_delais"), -1) {
		if v, _ := strconv.Atoi(d); v > 0 {
			delays = append(delays, v)
		}
	}
	if len(delays) > 0 {
		p.Info.Followup.Delays = delays
	}
	if v, err := strconv.Atoi(r.FormValue("relance_entretien")); err == nil && v > 0 {
		p.Info.Followup.AfterInterview = v
	}
	p.Info.Exclude = Exclusions{Companies: splitList(r.FormValue("excl_entreprises")), Words: splitList(r.FormValue("excl_mots"))}
	if v, err := strconv.Atoi(strings.TrimSpace(r.FormValue("salaire_min"))); err == nil && v >= 0 && v < 500 {
		p.Info.SalaryMinK = v
	} else if strings.TrimSpace(r.FormValue("salaire_min")) == "" {
		p.Info.SalaryMinK = 0
	}
	p.Info.Signature = strings.TrimSpace(r.FormValue("signature"))
	p.Info.MailSubject = strings.TrimSpace(r.FormValue("relance_objet"))
	p.Info.MailBody = strings.ReplaceAll(strings.TrimSpace(r.FormValue("relance_modele")), "\r\n", "\n")

	dataMu.Lock()
	err := saveProfile(p)
	offers := loadOffers(p)
	nx := rescoreAll(p, offers)
	_ = saveOffers(p, offers)
	dataMu.Unlock()
	if err != nil {
		flash("Erreur d'enregistrement : " + err.Error())
	} else {
		flash(fmt.Sprintf("Profil enregistré. %d offre(s) renotée(s).", len(offers)) + exclMsg(nx))
	}
	redirect(w, r, "/profil")
}

func actionProfileNew(w http.ResponseWriter, r *http.Request, c ctx) {
	from := ""
	if r.FormValue("copier") == "on" {
		from = c.S.ActiveProfile
	}
	name, err := createProfile(r.FormValue("nom"), from)
	if err != nil {
		flash("Impossible de créer le profil : " + err.Error())
		redirect(w, r, "/profil")
		return
	}
	c.S.ActiveProfile = name
	_ = saveSettings(c.S)
	flash("Profil « " + name + " » créé dans le dossier profils\\" + name + ".")
	redirect(w, r, "/profil")
}

func actionProfileSwitch(w http.ResponseWriter, r *http.Request) {
	s := loadSettings()
	if name := r.FormValue("nom"); contains(listProfiles(), name) {
		s.ActiveProfile = name
		_ = saveSettings(s)
	}
	redirect(w, r, back(r, "/offres"))
}

// ----------------------------------------------------------------- réglages

func pageSettings(w http.ResponseWriter, r *http.Request, c ctx) {
	masked := ""
	if k := c.S.JSearchKey; len(k) > 4 {
		masked = "••••••••" + k[len(k)-4:]
	}
	render(w, c, "reglages.html", map[string]any{"S": c.S, "MaskedKey": masked, "Root": rootDir})
}

var hourRe = regexp.MustCompile(`^([01]?\d|2[0-3]):[0-5]\d$`)

func actionSettingsSave(w http.ResponseWriter, r *http.Request, c ctx) {
	s := c.S
	if k := strings.TrimSpace(r.FormValue("cle")); k != "" {
		s.JSearchKey = k
	}
	if v, err := strconv.Atoi(r.FormValue("anciennete")); err == nil && v > 0 && v <= 31 {
		s.MaxAgeDays = v
	}
	h := strings.TrimSpace(r.FormValue("heure"))
	if !hourRe.MatchString(h) {
		flash("Heure invalide : utilisez le format HH:MM.")
		redirect(w, r, "/reglages")
		return
	}
	if r.FormValue("auto") != "on" {
		if err := removeTask(); err == nil {
			flash("Collecte automatique désactivée.")
		}
		s.TaskExe = "disabled"
	} else if h != s.CollectHour || s.TaskExe == "" || s.TaskExe == "disabled" {
		if err := installTask(h); err != nil {
			flash("Impossible de programmer la collecte : " + err.Error())
		} else {
			flash("Collecte automatique programmée tous les jours à " + h + ".")
			s.TaskExe = ""
			if exe, e := os.Executable(); e == nil {
				s.TaskExe = exe
			}
		}
	}
	s.CollectHour = h
	_ = saveSettings(s)
	flash("Réglages enregistrés.")
	redirect(w, r, "/reglages")
}

func exclMsg(n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf(" %d offre(s) ignorée(s) par les exclusions.", n)
}

// actionImportURL lit la page d'une offre et préremplit le formulaire d'ajout pour vérification.
func actionImportURL(w http.ResponseWriter, r *http.Request, c ctx) {
	link := strings.TrimSpace(r.FormValue("lien"))
	po, err := fetchOfferPage(link)
	if err != nil {
		render(w, c, "importer.html", map[string]any{"Error": "Lecture impossible : " + err.Error() + ". Copiez-collez le texte de l'offre ci-dessous.", "Pre": PageOffer{URL: link}, "Link": link})
		return
	}
	msg := "Page lue. Vérifiez les champs puis cliquez sur « Ajouter et noter »."
	if !po.Structured {
		msg = "Page lue sans données structurées : le texte peut contenir des menus ou du superflu. Vérifiez les champs, surtout la description."
	}
	render(w, c, "importer.html", map[string]any{"Info": msg, "Pre": po, "Link": link})
}

var postalRe = regexp.MustCompile(`\b\d{5}\b`)

var emailRe = regexp.MustCompile(`[\w.+\-]+@[\w\-]+(\.[\w\-]+)+`)

// relanceMail remplit le modèle de mail de relance du profil pour une candidature.
func relanceMail(a Application, info ProfileInfo) (to, subject, body, mailto string) {
	d := a.AppliedOn
	if t, ok := parseDate(d); ok {
		d = t.Format("02/01/2006")
	}
	company := nonEmptyOr(a.Company, "votre entreprise")
	rep := strings.NewReplacer("{poste}", a.Title, "{entreprise}", company, "{date}", d, "{signature}", info.Signature)
	subject = strings.TrimSpace(rep.Replace(info.MailSubject))
	body = strings.TrimSpace(rep.Replace(info.MailBody))
	to = emailRe.FindString(a.Contact)

	// mailto attend %20 pour les espaces, pas « + ».
	enc := func(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }

	mailto = "mailto:" + to + "?subject=" + enc(subject) + "&body=" + enc(strings.ReplaceAll(body, "\n", "\r\n"))
	return
}
