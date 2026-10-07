# Intégration et qualification applicative Groq — 7 octobre 2026

## Revue et intégration

Passation lue :
`/home/codex/qualifications/groq-whisper-20261007/HANDOFF-ADMIN.md`, ainsi que
REPORT.md, les résultats structurés et `evidence/ADMIN_REPLAY_SUMMARY.json`.
La décision administrateur finale prévaut sur les anciennes propositions du rapport.

Sur `web-vps`, sans écraser les changements existants :

- `2725543` intégré par cherry-pick en `7ad889c` : récupération bornée des mots
  hors audio, déjà active dans le worker de production.
- `9ea7524` intégré par cherry-pick en `b6d8cf7` : régressions de formes réelles
  et documentation. Aucun autre changement runtime de cette branche.
- Les différences préexistantes du worker, notamment le maintien du mode source
  YouTube après réimportation, restent conservées.

Le bornage n'est autorisé que pour un segment dépassant l'audio dont le texte
est entièrement expliqué par des mots valides et ordonnés. Les mots commençant
avant la fin sont conservés et leur fin peut être bornée ; ceux commençant après
sont retirés. Sans alignement complet, la réponse est refusée. Une sortie vide
reste refusée. Les réponses brutes ne sont pas modifiées. La vérification est
appliquée avant persistance d'un morceau et pendant la fusion des morceaux
persistés, ce qui permet la reprise sans nouvel appel fournisseur.

Les candidates `evidence/candidate.patch` et `candidate/admin-review.patch`
ne sont PAS appliquées. Elles refusent des réponses utilisables ou perdent des
phrases arabes présentes dans les mots lorsque les segments sont numériques.
Le comportement de subdivision habituel reste inchangé. Aucun nouveau filtre
linguistique, seuil de qualité ou gate d'égalité segments/mots ajouté.

## Vérifications réalisées

Commande reproductible : `make web-test-asr-isolated` (sur ce VPS,
`web/.cache/make web-test-asr-isolated`). Le script n'utilise aucune clé,
aucun broker ou profil média actif. Les fixtures publiques sont montées en
lecture seule depuis la qualification conservée ; aucune copie brute dans Git.

- Go 1.27.1, modules en cache ; GOPROXY désactivé et toolchain local.
- Tests des commandes backend, références et recherche : PASS.
- `go vet ./...` : PASS ; compilation du binaire backend : PASS.
- Suite complète `internal/studio` : **252 résultats PASS**, dont 126 fonctions
  de premier niveau, **0 FAIL et 0 SKIP**.
- PostgreSQL 17.11 éphémère en tmpfs, réseau Docker interne sans port publié.
- FFmpeg, Python et bibliothèques de sous-titres provenant de l'image média
  immuable déjà qualifiée. Fixtures et dépôt montés en lecture seule.
- Le test administrateur `TestASRWorkerResumesSavedBoundaryResponseWithoutProvider`
  passe réellement sur la base : transcription terminée à 100 %, nettoyage en
  file, sans Media/Providers instanciés.
- Nouveau `TestASRQualificationSavedResponsesOnWorker` : les **20 réponses
  conservées** passent fusion/validation et reprise du worker depuis PostgreSQL.
  Texte et horodatages persistés restent identiques à la fusion attendue ; les
  réponses fournisseur originales restent intactes. Les fournisseurs et le
  traitement média sont nil : aucun téléchargement/appel IA ne peut être utilisé
  pour compléter la reprise.
- Régressions de chiffres seuls/répétés, dépassement réel court, chevauchement
  multi-morceaux et frontières horaires : PASS.
- Régressions métier, isolation, sauvegardes, leases, reprises média et rendus
  FFmpeg de la suite studio : PASS.

Les premiers essais du banc ont révélé des dépendances de rendu absentes du
runtime natif, puis une réserve tmpfs insuffisante. La suite studio finale est
exécutée dans l'image média avec /tmp de 4 Gio, comme la suite habituelle ; aucun
correctif produit n'a été ajouté pour masquer ces erreurs d'environnement.
La racine reste en lecture seule et les ressources sont bornées (2 CPU/3 Gio).
La base et le réseau temporaires sont supprimés à la fin, nettoyage vérifié.

Cette exécution utilise CGO_ENABLED=0 et ne lance pas le détecteur de courses.
Les tests frontend/navigateur ne sont pas rejoués : aucune modification frontend.
Le rapport administrateur du correctif initial conserve sa qualification race
séparée. Le rejeu technique ne certifie pas la qualité acoustique : pas de WER,
CER, écoute indépendante ou garantie d'absence d'hallucinations. Le corpus réel
est constitué de clips courts ; les frontières longues sont synthétiques.

## Preuves et état de livraison

Logs/binaire locaux : `web/.cache/asr-validation-20261007/`.
Les fixtures originales et preuves administrateur restent inchangées.

| Artefact | SHA256 |
| --- | --- |
| studio-isolated.log | b304563803b6aeab121992158dccbf5ecdba12028d4d633956848339171bfe5b |
| backend-native-nonstudio.log | 0556f7ff9551192e255f0c96b82ae5f96ed5c1f4debe96b0f6b450553e06416c |
| binaire tarjama | aa877fb4fd8ce43ba26b436f348db1ae820a003d89f0f9b298f571de7c5502a3 |

**Pas de déploiement, migration réelle, rebuild/import d'image, push ou nouvel
appel Groq.** Le correctif déjà en production n'est pas remplacé. Les prochains
builds depuis `web-vps` embarqueront désormais ce correctif au lieu de le perdre.
Pour une future livraison, repartir de la recette effective administrée et
préserver l'intégration du canal YouTube permanent ; ne pas réactiver une vieille
recette ni les branches expérimentales rejetées.
