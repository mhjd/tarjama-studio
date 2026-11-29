# Relecture Tarjama en mode power user

La branche `codex/power-user-review-20261129` part de `cd871893a3311750dfbc56675de6058bbbc76060`, la source de la révision servie `c1164678a8e195a9` fournie dans le mandat. Le dépôt historique pointe toujours à `b6edcc2` sur `web-vps`, à 63 commits de cette base. Le checkout de travail est `/srv/vps-storage/tts-release-build-20261105/worktree-power-user-20261129`.

## Comportement

**Compte → Personnalisation → Relecture → Mode power user** enregistre le choix pour le compte. La préférence est commune à tous ses projets et disponible sur un autre appareil dès le chargement de la session. Le choix conservé dans un ancien navigateur est importé au chargement seulement si le compte n’a encore aucune valeur. Le mode standard reste le défaut. Les deux champs texte restent éditables directement et le timecode reste une commande de déplacement.

L’éditeur de minutage sépare les heures, minutes, secondes et millisecondes et prend la position du lecteur sur demande. Il affiche les heures quand la plage permet de les modifier, notamment au passage d’une heure à l’autre. Pour un passage entièrement dans une heure non nulle, celle-ci sert d’indication fixe. Le bord édité prend autorité lorsqu’il entre dans le sous-titre immédiatement adjacent. Le bord extérieur de ce voisin reste fixe. Les modifications qui ouvrent un blanc préservent les voisins. Une borne peut prendre une partie d’un blanc existant. À une fin de source connue, l’éditeur borne le minutage à la durée de la vidéo. Sans durée connue, il applique les limites des voisins et la durée strictement positive.

Un seul formulaire de minutage est ouvert à la fois. Cliquer sur une autre commande ferme ce formulaire. La fusion reste accessible sur la ligne courante et les autres lignes, et s’applique au clic. Elle couvre l’éventuel blanc entre les deux sous-titres et conserve les limites extérieures et l’ordre des deux textes. La suppression confirme la perte des deux textes et conserve le blanc. Si le dernier sous-titre restant est supprimé, la relecture affiche un document vide et le bloc d’export disparaît. En mode Power user, Annuler est placé sur la ligne de progression du lecteur ou dans la barre de relecture si la vidéo est indisponible. Le bouton indique le nombre d’opérations disponibles. Ctrl+Z et ⌘Z remontent la pile hors des champs de saisie, qui gardent leur annulation native.

## Persistance

Le serveur recalcule les groupes S1 pour la version affichée et effectue l’opération sous le verrou du projet. La transaction inscrit ensemble le document bilingue et son inverse. L’interface attend les sauvegardes de texte en cours avant de fixer la version de l’opération. Le serveur contrôle de nouveau la version, la génération et la géométrie du document. Une capture du DOM qui contient exactement la valeur déjà acquittée ne crée pas une nouvelle sauvegarde pendant le rafraîchissement de React. Un changement concurrent impose de repartir de l’état courant.

Seuls les groupes modifiés sont matérialisés dans le document. Leur premier identifiant est conservé, et `ReviewBoundary` isole chaque sous-titre explicite. Une suppression entre deux blocs marque la séparation avant le segment suivant. S1 et l’export arabe respectent cette séparation, y compris pour un blanc de moins de 500 ms. Les projets existants gardent leur représentation jusqu’à une édition.

La ligne d’annulation par projet existe depuis la migration `031_review_structure_undo.sql`. Son contenu peut garder les 20 dernières modifications de structure du projet. Une opération ou une annulation prolonge la validité du reçu de 30 minutes. Après rechargement, le même onglet peut continuer à annuler tant que la version et la génération correspondent. Une modification du document hors de cette pile la rend indisponible. L’annulation consomme son reçu, restaure les bornes, textes et identifiants de la dernière opération et renvoie un nouveau reçu pour l’opération précédente. Les versions de projet restent monotones. Les anciens reçus d’une opération restent lisibles sans migration supplémentaire.

Toute modification rend nécessaire une nouvelle validation avant rendu vidéo et utilise les clôtures existantes des versions de rendu, des caches et des jobs. L’édition conserve l’audio de la source, sa génération et la traduction existante. L’API structurelle ne lance aucun job IA.

Le rendu portrait ordinaire garde une seule réplique logique pour une fusion explicite. Le SRT garde les millisecondes. Comme auparavant, le format ASS du rendu vidéo travaille au centième de seconde, puis le rendu suit la cadence des images. Le rendu doublé tire ses bornes de l’alignement à la voix générée et garde la fusion explicite comme une réplique.

## Reproduction privée

Les preuves de cette qualification sont dans `/srv/vps-storage/tts-release-build-20261105/power-user-qualification-20261129/logs/`. Les fichiers média sont des fixtures synthétiques. La base PostgreSQL est jetable et les tests du navigateur et de l’API tournent dans le même espace réseau sans accès extérieur. Le fixture Go utilise les fournisseurs simulés préexistants. Les rendus vidéo courts utilisent FFmpeg réel.

Depuis `web/backend`, avec `TEST_DATABASE_URL` pointant sur une base isolée nommée `qualification`, et `SUBTITLE_LAYOUT_SCRIPT` sur `internal/subtitlelayout/main.py` en chemin absolu.

```sh
go test -count=1 -p 2 -v -timeout 8m ./...
go build -trimpath ./cmd/tarjama
go build -trimpath ./cmd/fixture
```

Dans un conteneur où la compilation utilise un tmpfs exécutable, placer les données temporaires des tests sur l’annexe. Go 1.27 utilise `GOTMPDIR` aussi pour `t.TempDir()`. Le banc emploie `go test -exec 'sh /go-test-exec.sh'` pour conserver le binaire de test dans le tmpfs tout en réglant `GOTMPDIR=/scratch` dans le processus du test. Cela maintient le contrôle d’espace libre réel des uploads et exports.

Depuis `web/frontend`, avec les dépendances épinglées.

```sh
npm exec -- prettier --check playwright.config.ts src/Editor.tsx src/GroupedReview.tsx src/ReviewStructure.tsx src/styles.css tests/power-review.spec.ts
npm run build
FIXTURE_POWER_REVIEW=1 npm test -- tests/power-review.spec.ts
npm test -- --grep-invert 'Relecture power user sur PostgreSQL et API réels'
```

Le scénario ciblé exige une base de fixture fraîche et `APP_MODE=test`. Pour une fixture déjà démarrée sur le port local 8090, utiliser `PLAYWRIGHT_EXTERNAL_FIXTURE=1`. Le chemin Chromium local se règle avec `PLAYWRIGHT_CHROMIUM`. La suite historique utilise une base distincte sans `FIXTURE_POWER_REVIEW`.

## Résultats

- Les 5 tests ciblés Go passent, dont les quatre scénarios API sur PostgreSQL. Ils couvrent les deux déplacements de voisin, la création et la reprise d’un blanc, le cas de contiguïté et les limites. La fusion de 9 secondes reste un bloc dans les SRT français et arabe, dans l’ASS portrait et dans un ASS doublé construit sur des mots alignés. L’aller-retour protège aussi les versions concurrentes et les textes en cours d’enregistrement.
- Le CLI de migration et le test de passage depuis l’ancien schéma passent avec les migrations 029, 030 et 031. Les assertions qui figeaient d’anciens nombres de migrations vérifient désormais les fichiers embarqués. Le document de projet et l’export existant de la fixture d’upgrade sont identiques après deux migrations.
- Le build Go de l’application et de la fixture, `go vet ./...`, TypeScript, Prettier et Vite passent. Les tests du premier export, de la relance séparée du doublage, de l’attente mémoire et de l’échéance de synthèse passent dans la suite Go.
- La suite Go complète a reproduit deux échecs sur la candidate et sur `cd87189` dans les mêmes conditions, `TestExit1PrivateRecovery142` et `TestFailedVADIsNotAcknowledgedBeforeDiagnostics`. La suite repasse avec ces deux cas exclus explicitement. La suite filtrée compte 379 tests principaux réussis et 45 tests sautés par leur propre prévol. Preuves dans `go-final.log`, `go-baseline.log`, `go-focused-final.log` et `go-suite-exclusions.log`. Les tests réservés aux brokers et modèles réels sont restés hors de cette qualification privée.
- Chromium 152 a passé le scénario power user à 390 et 1440 px. Ce scénario utilise l’API réelle et PostgreSQL. Il vérifie le mode standard, la préférence au rechargement, le déplacement dans la vidéo, la reprise de sa position dans le formulaire, la sauvegarde du texte avant le minutage, la fusion, la suppression avec confirmation, les annulations et les exports. Le rendu H.264/AAC portrait 240 × 320 de 12,005 s et 163 424 octets a été décodé intégralement avec FFmpeg. SHA-256 `2f6cc8d38f38c211beb8b962a2ef5bd2bf8890cdb26c8ea1d16516789a15cb7b`. Voir `browser-targeted-final.log` et `portrait-media-final.txt` pour le dernier build.
- Aucun Firefox local n’était disponible. Les tailles d’écran Chromium sont simulées. L’ASS doublé est testé avec un alignement de fixture. Ce contrôle ne mesure pas la qualité d’une synthèse ni le rendu d’une nouvelle conférence longue.
- Les 107 scénarios historiques Chromium ont chacun passé dans les différents lots de qualification. Les anciennes fixtures qui simulent des segments alimentent désormais aussi `/review-groups`. Le test de navigation a révélé un renvoi d’autosauvegarde avec une ancienne version lorsque le DOM n’avait pas encore intégré l’acquittement. Le dernier build passe les 28 tests de l’éditeur, de la relecture et de la navigation rejoués après le correctif. Les autres cas ont été terminés dans les lots précédents, dont la personnalisation sur base fraîche. Voir `browser-regressions-final.log`, `browser-remaining.log`, `browser-workflow.log` et `browser-drafts-final.log`. Les échecs intermédiaires sont conservés dans ces journaux.
- Les conteneurs de fixture et PostgreSQL ont été retirés. Les fichiers preuves et les builds restent sur l’annexe. Aucun montage loop n’a été créé. Réserve finale vérifiée à plus de 10 Gio sur chacun des deux disques. Les preuves d’empreintes sont dans `final-build-sha256.txt`.

La migration additive 032 crée une table de préférences de relecture par compte. Avant une mise en service du réglage de compte, les migrations 031 et 032 doivent être présentes et les services web et worker doivent partager le même code de regroupement S1. Cette qualification a utilisé uniquement des données synthétiques et des services de test isolés.
