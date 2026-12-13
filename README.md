# bral

Veille d'offres d'emploi notées sur 10, avec suivi des candidatures et des relances.

## Lancer

Double-cliquez sur **`bral.exe`**. L'interface s'ouvre dans une fenêtre Edge. L'application s'arrête seule environ 2 minutes après la fermeture de la fenêtre.

Chaque jour à l'heure choisie dans les Réglages, la tâche planifiée Windows « bral - collecte des offres » lance `bral.exe collecte`. Elle :
- cherche les offres pour tous les profils ;
- notifie les offres au-dessus du seuil ;
- rappelle les relances du jour.

## Installer depuis le dépôt

Le dépôt ne contient que le code. `bral.exe`, la clé d'API et les données de profil ne sont pas versionnés.

1. Installez Go 1.27 ou plus récent :
   ```
   winget install GoLang.Go
   ```
2. Compilez (voir « Recompiler » plus bas). `bral.exe` est créé à la racine du dossier.
3. Lancez `bral.exe`. Il crée lui-même `reglages.json` et un premier profil.
4. Créez un compte RapidAPI et abonnez-vous au forfait gratuit « Basic » de JSearch. Collez votre clé dans Réglages, puis remplissez Profil.

## Organisation du dossier

```
bral\
  bral.exe                l'application (aucune installation nécessaire)
  reglages.json           réglages communs : clé JSearch, heure de collecte, ancienneté max., profil actif
  bral.log                journal technique
  bral.ico                icône (raccourcis)
  exports\               exports CSV (Offres, Candidatures)
  profils\<nom>\
    profil.json           zone préférée, notifications, délais de relance
    postes.json           intitulés visés (rechercher : oui/non)
    competences.json      compétences : maitrise / experience / notions + synonymes
    offres.json           offres collectées et leur analyse
    candidatures.json     candidatures, historique, relances
    collecte.log          journal des collectes de ce profil
  src\                    code source Go
  ancienne_version_python\
```

## Note sur 10

| Critère | Effet |
|---|---|
| Compétences citées dans l'offre | Maîtrise +0,7 · Expérience +0,5 · Notions +0,2 (5 points au maximum) |
| Technologies demandées absentes du profil | −0,2 chacune (−1 au maximum) |
| Intitulé proche d'un poste visé | jusqu'à +2,5 |
| Zone | chez moi +1,5 · proche +0,8 |
| Télétravail | complet +0,8 · partiel +0,2 |
| Contrat | CDI +0,5 · autre contrat −4 |
| Niveau senior ou expérience exigée | jusqu'à −2,5 |
| Salaire vs minimum souhaité (si indiqué) | au-dessus +0,5 · fourchette qui l'atteint +0,2 · en dessous −1,5 |

Les offres dont l'intitulé contient un mot exclu, ou dont l'entreprise est exclue (Profil → Filtres), passent automatiquement en « Ignorée ».

## Relances (réglables par profil)

- 1re relance : 7 jours après la candidature.
- 2e relance : 14 jours après la 1re.
- Après un entretien : relance 5 jours plus tard.
- Une date saisie à la main remplace toujours le calcul.

## Recompiler

```
cd src
go run ./outils/mkicon      (seulement si l'icône change)
go build -ldflags "-H windowsgui -s -w" -o ..\bral.exe .
```

## Autres fonctions

- **Ajouter une offre depuis un lien** (Offres → Ajouter une offre) : la page est lue et le formulaire prérempli. Les données structurées des sites d'emploi (Hellowork, Welcome to the Jungle…) sont utilisées quand elles existent.
- **Mail de relance** sur chaque candidature : texte modifiable, bouton « Ouvrir dans ma messagerie » et bouton « Copier ». Le modèle et la signature se règlent dans le Profil.
- **Statistiques** : candidatures par semaine, taux de réponse, délai moyen de réponse, compétences les plus demandées absentes du profil (ajout en un clic), et exports CSV.
- **Tableau des offres** : tri en cliquant sur les en-têtes (note, entreprise, lieu, salaire, date). Cocher plusieurs offres (Maj + clic pour une plage) permet de les ignorer ou de les mettre « À postuler » d'un coup.
- **Raccourcis** Bureau et menu Démarrer : Réglages → Raccourcis.
