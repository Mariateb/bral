package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// PageOffer : ce qu'on a pu lire sur la page d'une offre, pour préremplir le formulaire d'ajout.
type PageOffer struct {
	Title, Company, Location, Contract, Salary, URL, Description string
	Structured                                                  bool // données JobPosting trouvées
}

var (
	ldJSONRe   = regexp.MustCompile(`(?is)<script[^>]+application/ld(?:\+|&#x2b;|&#43;)json[^>]*>(.*?)</script>`)
	titleTagRe = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	metaRe     = regexp.MustCompile(`(?is)<meta\s[^>]*>`)
	attrRe     = regexp.MustCompile(`(?is)(property|name|content)\s*=\s*("([^"]*)"|'([^']*)')`)
	dropRe     = regexp.MustCompile(`(?is)<(script|style|noscript|svg|nav|header|footer|form|button|select)\b.*?</(script|style|noscript|svg|nav|header|footer|form|button|select)>`)
	blockRe    = regexp.MustCompile(`(?i)<(br|/p|/div|/li|/h[1-6]|/tr|li)\b[^>]*>`)
	pageTagRe  = regexp.MustCompile(`(?s)<(?:[^>"']|"[^"]*"|'[^']*')*>`)
	blankRe    = regexp.MustCompile(`\n[ \t]*(\n[ \t]*)+`)
	spacesRe   = regexp.MustCompile(`[ \t\x{a0}]+`)
)

func fetchOfferPage(raw string) (PageOffer, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return PageOffer{}, errors.New("adresse invalide (elle doit commencer par http:// ou https://)")
	}
	req, _ := http.NewRequest("GET", u.String(), nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36")
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	req.Header.Set("Accept-Language", "fr-FR,fr;q=0.9,en;q=0.5")
	resp, err := (&http.Client{Timeout: 25 * time.Second}).Do(req)
	if err != nil {
		return PageOffer{}, fmt.Errorf("page inaccessible (%v)", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return PageOffer{}, fmt.Errorf("le site a répondu HTTP %d (il bloque peut-être les accès automatiques)", resp.StatusCode)
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	page := string(b)
	po := PageOffer{URL: u.String()}

	// 1. Données structurées schema.org JobPosting (présentes sur la plupart des sites d'emploi).
	for _, m := range ldJSONRe.FindAllStringSubmatch(page, -1) {
		var v any
		if json.Unmarshal([]byte(strings.TrimSpace(m[1])), &v) != nil {
			continue
		}
		if jp := findJobPosting(v); jp != nil {
			fillFromJobPosting(&po, jp)
			break
		}
	}

	// 2. Sinon : titre de la page, balises meta et texte visible.
	if po.Title == "" {
		po.Title = metaContent(page, "og:title")
		if po.Title == "" {
			if m := titleTagRe.FindStringSubmatch(page); m != nil {
				po.Title = strings.TrimSpace(html.UnescapeString(m[1]))
			}
		}
	}
	if po.Company == "" {
		po.Company = metaContent(page, "og:site_name")
	}
	if len(po.Description) < 200 {
		if body := visibleText(page); len(body) > len(po.Description) {
			po.Description = body
		}
	}
	po.Description = firstRunes(po.Description, 30000)
	if po.Title == "" && po.Description == "" {
		return po, errors.New("aucun texte lisible sur cette page (elle est peut-être générée en JavaScript)")
	}
	return po, nil
}

func findJobPosting(v any) map[string]any {
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			if r := findJobPosting(e); r != nil {
				return r
			}
		}
	case map[string]any:
		if t, _ := x["@type"].(string); strings.EqualFold(t, "JobPosting") {
			return x
		}
		if ts, ok := x["@type"].([]any); ok {
			for _, t := range ts {
				if s, _ := t.(string); strings.EqualFold(s, "JobPosting") {
					return x
				}
			}
		}
		if g, ok := x["@graph"]; ok {
			return findJobPosting(g)
		}
	}
	return nil
}

func str(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(html.UnescapeString(x))
	case float64:
		return strings.TrimSuffix(fmt.Sprintf("%.0f", x), ".0")
	case []any:
		var parts []string
		for _, e := range x {
			if s := str(e); s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, ", ")
	case map[string]any:
		if n, ok := x["name"]; ok {
			return str(n)
		}
	}
	return ""
}

func fillFromJobPosting(po *PageOffer, jp map[string]any) {
	po.Structured = true
	po.Title = str(jp["title"])
	po.Company = str(jp["hiringOrganization"])
	po.Description = htmlToText(str(jp["description"]))
	// Lieu : jobLocation peut être un objet ou une liste.
	var places []string
	locs, ok := jp["jobLocation"].([]any)
	if !ok {
		locs = []any{jp["jobLocation"]}
	}
	for _, l := range locs {
		if lm, ok := l.(map[string]any); ok {
			if addr, ok := lm["address"].(map[string]any); ok {
				p := strings.Join(nonEmpty(str(addr["addressLocality"]), str(addr["postalCode"])), " ")
				if p == "" {
					p = str(addr["addressRegion"])
				}
				if p != "" && !contains(places, p) {
					places = append(places, p)
				}
			}
		}
	}
	po.Location = strings.Join(places, ", ")
	if strings.EqualFold(str(jp["jobLocationType"]), "TELECOMMUTE") {
		po.Location = strings.Join(nonEmpty(po.Location, "télétravail"), " · ")
	}
	switch strings.ToUpper(str(jp["employmentType"])) {
	case "FULL_TIME", "FULLTIME", "CDI":
	case "INTERN", "INTERNSHIP":
		po.Contract = "Stage"
	case "CONTRACTOR":
		po.Contract = "Freelance"
	case "TEMPORARY":
		po.Contract = "CDD"
	case "PART_TIME":
		po.Contract = "Temps partiel"
	}
	if bs, ok := jp["baseSalary"].(map[string]any); ok {
		if val, ok := bs["value"].(map[string]any); ok {
			lo, hi := str(val["minValue"]), str(val["maxValue"])
			if lo == "" {
				lo = str(val["value"])
			}
			if lo != "" {
				po.Salary = strings.Join(nonEmpty(lo, hi), " – ") + " €"
				switch strings.ToUpper(str(val["unitText"])) {
				case "MONTH":
					po.Salary += " /mois"
				case "HOUR":
					po.Salary += " /h"
				}
			}
		}
	}
}

func metaContent(page, key string) string {
	for _, m := range metaRe.FindAllString(page, -1) {
		var k, content string
		for _, a := range attrRe.FindAllStringSubmatch(m, -1) {
			val := a[3] + a[4]
			if strings.EqualFold(a[1], "content") {
				content = val
			} else {
				k = val
			}
		}
		if strings.EqualFold(k, key) {
			return strings.TrimSpace(html.UnescapeString(content))
		}
	}
	return ""
}

func htmlToText(s string) string {
	s = dropRe.ReplaceAllString(s, " ")
	s = blockRe.ReplaceAllString(s, "\n")
	s = pageTagRe.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	s = spacesRe.ReplaceAllString(s, " ")
	s = blankRe.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}

// visibleText : le texte du <main> (ou du <body>) de la page.
func visibleText(page string) string {
	lower := strings.ToLower(page)
	for _, tag := range []string{"main", "article", "body"} {
		if i := strings.Index(lower, "<"+tag); i >= 0 {
			if j := strings.LastIndex(lower, "</"+tag+">"); j > i {
				if t := htmlToText(page[i:j]); len(t) > 200 || tag == "body" {
					return t
				}
			}
		}
	}
	return htmlToText(page)
}

func firstRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}
