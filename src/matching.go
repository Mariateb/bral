package main

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Points apportés par une compétence demandée dans l'offre, selon votre niveau.
var levelPoints = map[string]int{"maitrise": 7, "experience": 5, "notions": 2}

// Technologies courantes : si l'offre en demande une absente de votre profil, la note baisse un peu.
var gapKeywords = []string{
	"aws", "gcp", "google cloud", "azure", "kubernetes", "k8s", "terraform", "ansible", "scala", "golang",
	"rust", "c#", ".net", "react", "angular", "vue.js", "node.js", "nodejs", "kafka", "snowflake",
	"bigquery", "redshift", "hadoop", "hive", "tableau", "looker", "elasticsearch", "redis",
	"jenkins", "gitlab ci", "ci/cd", "openshift", "sas", "matlab", "salesforce", "sap", "kotlin",
	"swift", "flutter", "langchain", "vertex ai", "sagemaker", "opencv", "yolo", "spark", "airflow",
	"dbt", "databricks", "mlflow", "docker", "pytorch", "tensorflow", "java", "php", "django", "flask",
	"fastapi", "postgresql", "mongodb", "power bi", "linux", "typescript", "javascript",
}

var nonCDI = []struct{ key, label string }{
	{"stage", "Stage"}, {"stagiaire", "Stage"}, {"alternance", "Alternance"}, {"alternant", "Alternance"},
	{"apprenti", "Alternance"}, {"apprentissage", "Alternance"}, {"freelance", "Freelance"},
	{"independant", "Freelance"}, {"cdd", "CDD"}, {"interim", "Intérim"}, {"these", "Thèse"},
	{"doctorat", "Thèse"}, {"post-doc", "Post-doc"}, {"postdoc", "Post-doc"},
}

var (
	seniorTitle = []string{"senior", "sr", "lead", "principal", "staff", "head of", "manager", "directeur",
		"director", "responsable", "architecte", "expert", "chef de projet", "cto"}
	juniorWords = []string{"junior", "debutant accepte", "debutant", "jeune diplome", "premiere experience", "0-2 ans"}
	remoteFull  = []string{"full remote", "100% teletravail", "teletravail complet", "100 % teletravail", "full-remote"}
	genericTech = []string{"python", "data", "donnees", "ia", "ml", "developpeur", "ingenieur", "logiciel", "backend"}
	stopWords   = map[string]bool{"de": true, "des": true, "du": true, "la": true, "le": true, "les": true,
		"en": true, "et": true, "d": true, "l": true, "a": true, "h": true, "f": true}
	// Équivalences pour comparer les intitulés (anglais / français, sigles).
	titleWordMap = map[string]string{"engineer": "ingenieur", "developer": "developpeur", "dev": "developpeur",
		"ai": "ia", "software": "logiciel", "scientist": "scientist", "back-end": "backend"}
)

var yearsRes = []*regexp.Regexp{
	regexp.MustCompile(`(\d{1,2})\s*(?:\+|a\s*\d{1,2}|-\s*\d{1,2})?\s*an(?:s|\(s\)|nees?)?\s*(?:minimum\s*)?(?:d'|de |d |en )?(?:experience|xp)`),
	regexp.MustCompile(`experience\s*(?:exigee|minimum|significative|requise|confirmee|professionnelle)?\s*(?:de|d'au moins|d'|:)?\s*(\d{1,2})\s*an`),
	regexp.MustCompile(`(\d{1,2})\s*years? (?:of )?experience`),
}

var salaryRes = []*regexp.Regexp{
	regexp.MustCompile(`\d{2,3}\s?[kK]\s?€?(?:\s?(?:-|–|à|a)\s?\d{2,3}\s?[kK]\s?€?)?`),
	regexp.MustCompile(`\d{2}[\s.\x{202f}\x{a0}]?\d{3}\s?€(?:\s?(?:-|–|à|a)\s?\d{2}[\s.\x{202f}\x{a0}]?\d{3}\s?€)?`),
}

func requiredYears(text string) int {
	best := 0
	for _, re := range yearsRes {
		for _, m := range re.FindAllStringSubmatch(text, -1) {
			if y, err := strconv.Atoi(m[1]); err == nil && y > 0 && y < 20 && y > best {
				best = y
			}
		}
	}
	return best
}

func findSalary(desc string) string {
	text := plainText(desc)
	for _, re := range salaryRes {
		if m := re.FindString(text); m != "" {
			return strings.TrimSpace(m)
		}
	}
	return ""
}

func detectContract(o *Offer, title, body string) string {
	if o.Contract != "" {
		return o.Contract
	}
	for _, c := range nonCDI {
		if hasWord(title, c.key) {
			return c.label
		}
	}
	if hasWord(title, "cdi") || hasWord(body, "cdi") || hasWord(body, "contrat a duree indeterminee") {
		return "CDI"
	}
	for _, c := range nonCDI {
		if hasWord(body, c.key) {
			return c.label + " ?"
		}
	}
	return ""
}

func titleWords(s string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(normalize(cleanTitle(s)), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '+' || r == '#' || r == '-')
	}) {
		if m, ok := titleWordMap[w]; ok {
			w = m
		}
		if !stopWords[w] {
			out = append(out, w)
		}
	}
	return out
}

func titleKey(s string) string {
	t := normalize(cleanTitle(s))
	t = strings.ReplaceAll(t, "intelligence artificielle", "ia")
	t = strings.ReplaceAll(t, "artificial intelligence", "ia")
	t = strings.ReplaceAll(t, "machine learning", "ml")
	return strings.Join(titleWords(t), " ")
}

// skillAliases : le nom de la compétence et ses synonymes, normalisés.
func skillAliases(s Skill) []string {
	out := []string{normalize(s.Name)}
	for _, syn := range s.Synonyms {
		if n := normalize(syn); n != "" {
			out = append(out, n)
		}
	}
	// « HTML / CSS / JS » : chaque morceau compte aussi.
	if strings.Contains(s.Name, "/") {
		for _, part := range strings.Split(s.Name, "/") {
			if n := normalize(part); len(n) > 1 {
				out = append(out, n)
			}
		}
	}
	return out
}

func analyze(o *Offer, p Profile) Analysis {
	title := normalize(o.Title)
	body := normalize(o.Description)
	text := title + " " + title + " " + body // le titre compte double
	locText := normalize(o.Location + " " + o.PostalCode)
	var a Analysis
	add := func(label string, pts int) { a.Breakdown = append(a.Breakdown, Line{label, pts}) }

	// --- Compétences en commun -------------------------------------------------
	known := map[string]bool{}
	type hit struct {
		s     Skill
		score float64
	}
	var hits []hit
	skillPts := 0
	for _, s := range p.Skills {
		aliases := skillAliases(s)
		n := 0
		for _, al := range aliases {
			known[al] = true
			n += countWord(text, al)
		}
		if n > 0 {
			pts := levelPoints[s.Level]
			skillPts += pts
			hits = append(hits, hit{s, float64(pts) * (1 + float64(min(n, 4))*0.25)})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	for _, h := range hits {
		a.Matched = append(a.Matched, MatchedSkill{h.s.Name, h.s.Level})
	}
	add(fmt.Sprintf("Compétences en commun (%d)", len(hits)), min(50, skillPts))

	// --- Compétences demandées absentes du profil ---------------------------------
	for _, g := range gapKeywords {
		if !known[g] && hasWord(text, g) {
			a.Gaps = append(a.Gaps, g)
		}
	}
	if len(a.Gaps) > 0 {
		add(fmt.Sprintf("Demandé, absent de votre profil (%d)", len(a.Gaps)), -min(10, 2*len(a.Gaps)))
	}

	// --- Intitulé -------------------------------------------------------------------
	offerKey := " " + titleKey(o.Title) + " "
	offerWords := map[string]bool{}
	for _, w := range strings.Fields(offerKey) {
		offerWords[w] = true
	}
	bestRatio := 0.0
	for _, ps := range p.Postes {
		words := strings.Fields(titleKey(ps.Title))
		if len(words) == 0 {
			continue
		}
		found := 0
		for _, w := range words {
			if offerWords[w] {
				found++
			}
		}
		ratio := float64(found) / float64(len(words))
		if strings.Contains(offerKey, " "+strings.Join(words, " ")+" ") {
			ratio = 1.01 // intitulé contenu tel quel : le meilleur cas
		}
		if ratio > bestRatio {
			bestRatio, a.ClosestPoste = ratio, ps.Title
		}
	}
	switch {
	case bestRatio >= 1:
		add("Intitulé correspondant : "+a.ClosestPoste, 25)
	case bestRatio >= 0.5:
		add("Intitulé proche de : "+a.ClosestPoste, 12)
	default:
		a.ClosestPoste = ""
		if hasAny(title, genericTech) {
			add("Intitulé dans votre domaine", 5)
		}
	}

	// --- Lieu et télétravail ------------------------------------------------------
	z := p.Info.Zone
	dep := department(o.PostalCode)
	if (dep != "" && contains(z.HomeDepartments, dep)) || hasAny(locText, normalizeAll(z.HomeKeywords)) {
		add("Dans votre zone", 15)
	} else if (dep != "" && contains(z.NearDepartments, dep)) || hasAny(locText, normalizeAll(z.NearKeywords)) {
		add("Proche de votre zone", 8)
	}
	if hasAny(body, remoteFull) {
		a.Info.Remote = "Complet"
		add("Télétravail complet", 8)
	} else if hasWord(body, "teletravail") || hasWord(body, "remote") || hasWord(body, "hybride") {
		a.Info.Remote = "Partiel"
		add("Télétravail partiel", 2)
	}

	// --- Contrat et niveau --------------------------------------------------------
	a.Info.Contract = detectContract(o, title, body)
	switch {
	case a.Info.Contract == "CDI":
		add("CDI confirmé", 5)
	case strings.HasSuffix(a.Info.Contract, "?"):
		add("Contrat : "+a.Info.Contract, -10)
	case a.Info.Contract != "":
		add("Contrat : "+a.Info.Contract, -40)
	}
	if hasAny(title, seniorTitle) {
		a.Info.Level = "Senior"
		add("Poste senior / lead", -15)
	} else if hasAny(title+" "+body+" "+normalize(o.Experience), juniorWords) {
		a.Info.Level = "Junior"
		add("Junior ou débutant accepté", 6)
	}
	a.Info.Years = requiredYears(body + " " + normalize(o.Experience))
	switch y := a.Info.Years; {
	case y == 0:
	case y <= 2:
		add(fmt.Sprintf("Expérience demandée : %d an(s)", y), 4)
	case y == 3:
		add("Expérience demandée : 3 ans", -5)
	case y == 4:
		add("Expérience demandée : 4 ans", -12)
	default:
		add(fmt.Sprintf("Expérience demandée : %d ans", y), -25)
	}

	a.Info.Salary = o.Salary
	if a.Info.Salary == "" {
		a.Info.Salary = findSalary(o.Description)
	}
	if label, pts := salaryPoints(a.Info.Salary, p.Info.SalaryMinK); label != "" {
		add(label, pts)
	}
	a.Info.Excluded = exclusionReason(o, p)
	total := 0
	for _, l := range a.Breakdown {
		total += l.Points
	}
	a.Score = max(0, min(100, total))
	return a
}

func department(pc string) string {
	pc = strings.TrimSpace(pc)
	if len(pc) < 2 {
		return ""
	}
	if strings.HasPrefix(pc, "97") && len(pc) >= 3 {
		return pc[:3]
	}
	return pc[:2]
}

func normalizeAll(list []string) []string {
	out := make([]string, 0, len(list))
	for _, s := range list {
		if n := normalize(s); n != "" {
			out = append(out, n)
		}
	}
	return out
}

// rescoreAll renote les offres et ignore celles qui tombent sous les exclusions ; renvoie le nombre d'exclues.
func rescoreAll(p Profile, offers []Offer) int {
	for i := range offers {
		offers[i].Analysis = analyze(&offers[i], p)
	}
	sortOffers(offers)
	return applyExclusions(p, offers)
}

func sortOffers(offers []Offer) {
	sort.SliceStable(offers, func(i, j int) bool {
		if offers[i].Analysis.Score != offers[j].Analysis.Score {
			return offers[i].Analysis.Score > offers[j].Analysis.Score
		}
		return offers[i].Published > offers[j].Published
	})
}
