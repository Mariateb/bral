package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Toutes les données vivent à côté de bral.exe :
//
//	bral\reglages.json
//	bral\profils\<nom>\{profil,postes,competences,offres,candidatures}.json + collecte.log
var (
	rootDir string
	dataMu  sync.Mutex // une seule écriture à la fois
)

func initRoot() {
	if env := os.Getenv("BRAL_ROOT"); env != "" {
		rootDir = env
		return
	}
	exe, err := os.Executable()
	if err != nil {
		rootDir = "."
		return
	}
	rootDir = filepath.Dir(exe)
}

func profilesDir() string        { return filepath.Join(rootDir, "profils") }
func settingsPath() string       { return filepath.Join(rootDir, "reglages.json") }
func profileDir(name string) string { return filepath.Join(profilesDir(), name) }

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// writeJSON écrit dans un fichier temporaire puis le renomme : jamais de fichier à moitié écrit.
func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ----------------------------------------------------------------- réglages

func loadSettings() Settings {
	s := Settings{CollectHour: "09:00", MaxAgeDays: 31}
	_ = readJSON(settingsPath(), &s)
	if s.CollectHour == "" {
		s.CollectHour = "09:00"
	}
	if s.MaxAgeDays <= 0 {
		s.MaxAgeDays = 31
	}
	names := listProfiles()
	if s.ActiveProfile == "" || !contains(names, s.ActiveProfile) {
		if len(names) > 0 {
			s.ActiveProfile = names[0]
		}
	}
	return s
}

func saveSettings(s Settings) error { return writeJSON(settingsPath(), s) }

// ----------------------------------------------------------------- profils

func listProfiles() []string {
	entries, err := os.ReadDir(profilesDir())
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			if _, err := os.Stat(filepath.Join(profilesDir(), e.Name(), "profil.json")); err == nil {
				names = append(names, e.Name())
			}
		}
	}
	sort.Strings(names)
	return names
}

var unsafeNameRe = regexp.MustCompile(`[^\p{L}\p{N} _\-]+`)

func safeProfileName(name string) string {
	return strings.TrimSpace(unsafeNameRe.ReplaceAllString(name, ""))
}

func defaultProfile(name string) Profile {
	return Profile{
		Dir: profileDir(name),
		Info: ProfileInfo{
			Name:     name,
			Notify:   NotifySettings{Enabled: true, MinNote: 8},
			Followup: FollowupSettings{Delays: []int{7, 14}, AfterInterview: 5},
		},
	}
}

func loadProfile(name string) (Profile, error) {
	p := defaultProfile(name)
	if err := readJSON(filepath.Join(p.Dir, "profil.json"), &p.Info); err != nil {
		return p, fmt.Errorf("profil %q illisible : %w", name, err)
	}
	_ = readJSON(filepath.Join(p.Dir, "postes.json"), &p.Postes)
	_ = readJSON(filepath.Join(p.Dir, "competences.json"), &p.Skills)
	if len(p.Info.Followup.Delays) == 0 {
		p.Info.Followup.Delays = []int{7, 14}
	}
	if p.Info.Followup.AfterInterview <= 0 {
		p.Info.Followup.AfterInterview = 5
	}
	if strings.TrimSpace(p.Info.MailSubject) == "" {
		p.Info.MailSubject = defaultMailSubject
	}
	if strings.TrimSpace(p.Info.MailBody) == "" {
		p.Info.MailBody = defaultMailBody
	}
	return p, nil
}

func saveProfile(p Profile) error {
	if p.Postes == nil {
		p.Postes = []Poste{}
	}
	if p.Skills == nil {
		p.Skills = []Skill{}
	}
	for _, f := range []struct {
		name string
		v    any
	}{{"profil.json", p.Info}, {"postes.json", p.Postes}, {"competences.json", p.Skills}} {
		if err := writeJSON(filepath.Join(p.Dir, f.name), f.v); err != nil {
			return err
		}
	}
	return nil
}

// createProfile crée profils\<nom>\, vide ou copié d'un profil existant (postes, compétences, zone).
func createProfile(name, copyFrom string) (string, error) {
	name = safeProfileName(name)
	if name == "" {
		return "", errors.New("nom de profil vide")
	}
	if _, err := os.Stat(profileDir(name)); err == nil {
		return "", fmt.Errorf("le profil %q existe déjà", name)
	}
	p := defaultProfile(name)
	if copyFrom != "" {
		if src, err := loadProfile(copyFrom); err == nil {
			p.Info.Zone, p.Info.Notify, p.Info.Followup = src.Info.Zone, src.Info.Notify, src.Info.Followup
			p.Info.Exclude, p.Info.SalaryMinK = src.Info.Exclude, src.Info.SalaryMinK
			p.Info.MailSubject, p.Info.MailBody = src.Info.MailSubject, src.Info.MailBody
			p.Postes, p.Skills = src.Postes, src.Skills
		}
	}
	if err := saveProfile(p); err != nil {
		return "", err
	}
	_ = writeJSON(filepath.Join(p.Dir, "offres.json"), []Offer{})
	_ = writeJSON(filepath.Join(p.Dir, "candidatures.json"), []Application{})
	return name, nil
}

// ----------------------------------------------------------------- offres et candidatures

func loadOffers(p Profile) []Offer {
	var o []Offer
	_ = readJSON(filepath.Join(p.Dir, "offres.json"), &o)
	return o
}

func saveOffers(p Profile, o []Offer) error {
	if o == nil {
		o = []Offer{}
	}
	return writeJSON(filepath.Join(p.Dir, "offres.json"), o)
}

func loadApps(p Profile) []Application {
	var a []Application
	_ = readJSON(filepath.Join(p.Dir, "candidatures.json"), &a)
	return a
}

func saveApps(p Profile, a []Application) error {
	if a == nil {
		a = []Application{}
	}
	return writeJSON(filepath.Join(p.Dir, "candidatures.json"), a)
}

func appendLog(p Profile, lines []string) {
	f, err := os.OpenFile(filepath.Join(p.Dir, "collecte.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	stamp := time.Now().Format("2006-01-02 15:04")
	for _, l := range lines {
		fmt.Fprintf(f, "[%s] %s\n", stamp, l)
	}
}

// Journal technique de l'application (bral\bral.log) : utile sans console.
func logf(format string, args ...any) {
	f, err := os.OpenFile(filepath.Join(rootDir, "bral.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "[%s] %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, args...))
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

const defaultMailSubject = "Candidature « {poste} » – relance"

const defaultMailBody = `Bonjour,

Le {date}, je vous ai adressé ma candidature pour le poste « {poste} » au sein de {entreprise}. Je me permets de revenir vers vous afin de savoir si elle a pu retenir votre attention.

Ce poste m'intéresse toujours vivement et je reste disponible pour un échange à votre convenance.

Je vous remercie par avance pour votre retour.

Cordialement,
{signature}`
