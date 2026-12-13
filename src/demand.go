package main

import (
	"net/http"
	"sort"
	"strings"
)

// Nom affiché (et ajouté au profil) pour chaque mot-clé de gapKeywords ; les alias sont regroupés.
var gapDisplay = map[string]string{
	"aws": "AWS", "gcp": "Google Cloud", "google cloud": "Google Cloud", "azure": "Azure", "kubernetes": "Kubernetes",
	"k8s": "Kubernetes", "terraform": "Terraform", "ansible": "Ansible", "scala": "Scala", "golang": "Go", "rust": "Rust",
	"c#": "C#", ".net": ".NET", "react": "React", "angular": "Angular", "vue.js": "Vue.js", "node.js": "Node.js",
	"nodejs": "Node.js", "kafka": "Kafka", "snowflake": "Snowflake", "bigquery": "BigQuery", "redshift": "Redshift",
	"hadoop": "Hadoop", "hive": "Hive", "tableau": "Tableau", "looker": "Looker", "elasticsearch": "Elasticsearch",
	"redis": "Redis", "jenkins": "Jenkins", "gitlab ci": "GitLab CI", "ci/cd": "CI/CD", "openshift": "OpenShift",
	"sas": "SAS", "matlab": "MATLAB", "salesforce": "Salesforce", "sap": "SAP", "kotlin": "Kotlin", "swift": "Swift",
	"flutter": "Flutter", "langchain": "LangChain", "vertex ai": "Vertex AI", "sagemaker": "SageMaker", "opencv": "OpenCV",
	"yolo": "YOLO", "spark": "Spark", "airflow": "Airflow", "dbt": "dbt", "databricks": "Databricks", "mlflow": "MLflow",
	"docker": "Docker", "pytorch": "PyTorch", "tensorflow": "TensorFlow", "java": "Java", "php": "PHP", "django": "Django",
	"flask": "Flask", "fastapi": "FastAPI", "postgresql": "PostgreSQL", "mongodb": "MongoDB", "power bi": "Power BI",
	"linux": "Linux", "typescript": "TypeScript", "javascript": "JavaScript",
}

type Demand struct {
	Name    string
	Count   int
	Percent int
	Width   int // largeur de la barre, en % de la plus demandée
}

// demandedSkills : technologies absentes du profil, classées par nombre d'offres (non ignorées) qui les citent.
func demandedSkills(offers []Offer) ([]Demand, int) {
	counts := map[string]int{}
	total := 0
	for _, o := range offers {
		if o.Status == "ignore" {
			continue
		}
		total++
		seen := map[string]bool{}
		for _, g := range o.Analysis.Gaps {
			name := gapDisplay[g]
			if name == "" {
				name = g
			}
			if !seen[name] {
				seen[name] = true
				counts[name]++
			}
		}
	}
	var out []Demand
	for n, c := range counts {
		out = append(out, Demand{Name: n, Count: c})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	if len(out) > 15 {
		out = out[:15]
	}
	for i := range out {
		if total > 0 {
			out[i].Percent = (out[i].Count*100 + total/2) / total
		}
		out[i].Width = out[i].Count * 100 / out[0].Count
	}
	return out, total
}

// actionAddSkill ajoute une compétence au profil depuis la page Statistiques, puis renote les offres.
func actionAddSkill(w http.ResponseWriter, r *http.Request, c ctx) {
	name := strings.TrimSpace(r.FormValue("nom"))
	lvl := r.FormValue("niveau")
	if _, ok := LevelLabels[lvl]; !ok || name == "" {
		http.Error(w, "compétence ou niveau invalide", 400)
		return
	}
	p := c.P
	key := normalize(name)
	for _, s := range p.Skills {
		if normalize(s.Name) == key {
			flash("« " + name + " » est déjà dans votre profil.")
			redirect(w, r, back(r, "/stats"))
			return
		}
	}
	syn := builtinSynonyms[key]
	if syn == nil {
		syn = []string{}
	}
	// Les alias regroupés sous ce nom (ex. k8s pour Kubernetes) deviennent des synonymes.
	for k, v := range gapDisplay {
		if v == name && normalize(k) != key && !contains(syn, k) {
			syn = append(syn, k)
		}
	}
	p.Skills = append(p.Skills, Skill{Name: name, Level: lvl, Synonyms: syn})
	dataMu.Lock()
	err := saveProfile(p)
	offers := loadOffers(p)
	nx := rescoreAll(p, offers)
	_ = saveOffers(p, offers)
	dataMu.Unlock()
	if err != nil {
		flash("Erreur d'enregistrement : " + err.Error())
	} else {
		flash("« "+name+" » ajoutée au profil ("+LevelLabels[lvl]+"). Offres renotées."+exclMsg(nx))
	}
	redirect(w, r, back(r, "/stats"))
}
