package main

// Réglages communs à tous les profils (bral\reglages.json).
type Settings struct {
	JSearchKey    string `json:"jsearch_cle"`
	CollectHour   string `json:"heure_collecte"` // "09:00"
	MaxAgeDays    int    `json:"anciennete_max_jours"`
	ActiveProfile string `json:"profil_actif"`
	TaskExe       string `json:"tache_exe,omitempty"` // exe pour lequel la tâche planifiée est installée
}

// profils\<nom>\profil.json
type ProfileInfo struct {
	Name     string           `json:"nom"`
	Zone     Zone             `json:"zone"`
	Notify   NotifySettings   `json:"notification"`
	Followup FollowupSettings `json:"relances"`
	Exclude  Exclusions       `json:"exclusions"`
	// Salaire annuel brut minimum souhaité, en k€ (0 = non utilisé dans la note).
	SalaryMinK int `json:"salaire_min_k"`
	// Mail de relance : {poste} {entreprise} {date} {signature}.
	MailSubject string `json:"relance_objet"`
	MailBody    string `json:"relance_modele"`
	Signature   string `json:"signature"`
}

// Les offres qui correspondent sont ignorées automatiquement.
type Exclusions struct {
	Companies []string `json:"entreprises"`  // nom contenant l'un de ces textes
	Words     []string `json:"mots_intitule"` // mot présent dans l'intitulé
}

type Zone struct {
	HomeDepartments []string `json:"domicile_departements"`
	HomeKeywords    []string `json:"domicile_villes"`
	NearDepartments []string `json:"proche_departements"`
	NearKeywords    []string `json:"proche_villes"`
}

type NotifySettings struct {
	Enabled bool    `json:"actif"`
	MinNote float64 `json:"note_min"`
}

type FollowupSettings struct {
	Delays         []int `json:"delais_jours"`
	AfterInterview int   `json:"apres_entretien_jours"`
}

// profils\<nom>\postes.json
type Poste struct {
	Title  string `json:"intitule"`
	Search bool   `json:"rechercher"`
}

// profils\<nom>\competences.json
type Skill struct {
	Name     string   `json:"nom"`
	Level    string   `json:"niveau"` // maitrise | experience | notions
	Synonyms []string `json:"synonymes"`
}

// Tout ce qui décrit un profil.
type Profile struct {
	Dir    string
	Info   ProfileInfo
	Postes []Poste
	Skills []Skill
}

// profils\<nom>\offres.json
type Offer struct {
	ID          string   `json:"id"`
	Source      string   `json:"source"`
	Title       string   `json:"intitule"`
	Company     string   `json:"entreprise"`
	Location    string   `json:"lieu"`
	PostalCode  string   `json:"code_postal"`
	Contract    string   `json:"contrat"`
	Experience  string   `json:"experience"`
	Salary      string   `json:"salaire"`
	URL         string   `json:"url"`
	Description string   `json:"description"`
	Published   string   `json:"publiee"`
	FetchedAt   string   `json:"recuperee_le"`
	Status      string   `json:"statut"` // nouveau | favori | ignore | postule
	Notes       string   `json:"notes"`
	Analysis    Analysis `json:"analyse"`
}

type Analysis struct {
	Score        int            `json:"score"` // sur 100, affiché sur 10
	Matched      []MatchedSkill `json:"competences_communes"`
	Gaps         []string       `json:"manques"`
	Breakdown    []Line         `json:"detail"`
	ClosestPoste string         `json:"poste_proche"`
	Info         Info           `json:"infos"`
}

type MatchedSkill struct {
	Name  string `json:"nom"`
	Level string `json:"niveau"`
}

type Line struct {
	Label  string `json:"libelle"`
	Points int    `json:"points"`
}

type Info struct {
	Contract string `json:"contrat"`
	Salary   string `json:"salaire"`
	Remote   string `json:"teletravail"`
	Level    string `json:"niveau"`
	Years    int    `json:"annees"`
	Excluded string `json:"exclue_par,omitempty"` // raison de l'exclusion automatique
}

// profils\<nom>\candidatures.json
type Application struct {
	ID         string  `json:"id"`
	OfferID    string  `json:"offre_id"`
	Title      string  `json:"intitule"`
	Company    string  `json:"entreprise"`
	Location   string  `json:"lieu"`
	URL        string  `json:"url"`
	Contact    string  `json:"contact"`
	Status     string  `json:"statut"` // postule | relance | entretien | refus | offre | abandon
	AppliedOn  string  `json:"date_candidature"`
	ManualNext string  `json:"relance_manuelle"`
	Notes      string  `json:"notes"`
	Events     []Event `json:"evenements"`
}

type Event struct {
	Date string `json:"date"`
	Kind string `json:"type"` // candidature | relance | entretien | refus | offre | abandon | reouverture
	Note string `json:"note"`
}

var LevelLabels = map[string]string{"maitrise": "Maîtrise", "experience": "Expérience", "notions": "Notions"}

var OfferStatuses = []string{"nouveau", "favori", "postule", "ignore"}
var OfferStatusLabels = map[string]string{"nouveau": "Nouvelle", "favori": "À postuler", "postule": "Postulé", "ignore": "Ignorée"}

var AppStatusLabels = map[string]string{
	"postule": "Postulé", "relance": "Relancé", "entretien": "Entretien",
	"refus": "Refus", "offre": "Offre reçue", "abandon": "Abandonnée",
}

var EventLabels = map[string]string{
	"candidature": "Candidature envoyée", "relance": "Relance", "entretien": "Entretien",
	"refus": "Refus", "offre": "Offre reçue", "abandon": "Abandon", "reouverture": "Réouverture",
}
