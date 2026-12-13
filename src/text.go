package main

import (
	"html"
	"regexp"
	"strings"
)

var (
	tagRe          = regexp.MustCompile(`<[^>]+>`)
	spaceRe        = regexp.MustCompile(`\s+`)
	genderRe       = regexp.MustCompile(`(?i)[\(\[]?\s*\b[HFM]\s*/\s*[HFM]\b(\s*/\s*[XD])?\s*[\)\]]?`)
	accentReplacer = strings.NewReplacer(
		"à", "a", "â", "a", "ä", "a", "á", "a", "ã", "a", "å", "a", "ç", "c",
		"é", "e", "è", "e", "ê", "e", "ë", "e", "î", "i", "ï", "i", "í", "i", "ì", "i",
		"ô", "o", "ö", "o", "ó", "o", "ò", "o", "õ", "o", "ù", "u", "û", "u", "ü", "u", "ú", "u",
		"ÿ", "y", "ñ", "n", "œ", "oe", "æ", "ae", "’", "'", "‘", "'", " ", " ", " ", " ",
	)
)

// normalize : minuscules, sans accents ni balises HTML, espaces simplifiés.
func normalize(s string) string {
	if s == "" {
		return ""
	}
	s = tagRe.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	s = strings.ToLower(s)
	s = accentReplacer.Replace(s)
	s = spaceRe.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

func isWordByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '+' || b == '#'
}

// countWord compte les occurrences de kw (déjà normalisé) comme mot entier :
// « r » ne trouve pas « react », « ia » ne trouve pas « media ».
func countWord(text, kw string) int {
	if kw == "" {
		return 0
	}
	n, start := 0, 0
	for {
		i := strings.Index(text[start:], kw)
		if i < 0 {
			return n
		}
		i += start
		end := i + len(kw)
		if (i == 0 || !isWordByte(text[i-1])) && (end >= len(text) || !isWordByte(text[end])) {
			n++
		}
		start = i + 1
	}
}

func hasWord(text, kw string) bool { return countWord(text, kw) > 0 }

func hasAny(text string, kws []string) bool {
	for _, k := range kws {
		if hasWord(text, k) {
			return true
		}
	}
	return false
}

// cleanTitle : « DATA ENGINEER (H/F) » -> « Data Engineer ».
func cleanTitle(t string) string {
	c := strings.Trim(strings.TrimSpace(genderRe.ReplaceAllString(t, "")), " -–|,")
	if c == "" {
		return t
	}
	if c == strings.ToUpper(c) {
		words := strings.Fields(strings.ToLower(c))
		for i, w := range words {
			r := []rune(w)
			r[0] = []rune(strings.ToUpper(string(r[0])))[0]
			words[i] = string(r)
		}
		c = strings.Join(words, " ")
	}
	return c
}

func plainText(desc string) string {
	t := regexp.MustCompile(`(?i)<\s*(br|/p|/li|/div)[^>]*>`).ReplaceAllString(desc, "\n")
	return strings.TrimSpace(html.UnescapeString(tagRe.ReplaceAllString(t, "")))
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == '\n' }) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
