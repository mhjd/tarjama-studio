# Préparation web — 1er novembre 2026

Candidate sur `web-vps`, base `60749a3`, prototypes lus à `3a57a42`.
État et limites : `docs/WEB_REVIEW_DUBBING_20261101.md` et `web/dubbing/README.md`.

## Protocole et preuves

`PLAN.md` conserve le protocole initial. Aucun projet réel consulté/modifié,
aucune clé fournisseur utilisée, aucun modèle téléchargé, aucun déploiement.

- `licenses/references.json` : métadonnées de licence/révision des références,
  aucun WAV ni clone qualifié.
- `translation-cases/cases.json` : cas d'acceptation linguistique ; pas de
  réponses payantes de modèle dans cette campagne.
- `evidence/backend-05/` : tests natifs et PostgreSQL jetable, vet, migrations,
  worker et reprise Groq depuis réponses conservées ; **272 PASS**, dont sous-cas,
  aucune nouvelle requête Groq. Version native Go 1.27.3, CGO désactivé pour le
  binaire exécuté en conteneur ; ne pas revendiquer un passage du détecteur de races.
- `evidence/synthetic-tests-03.log` : **9 tests réussis**, dont encodage et
  décodage FFmpeg, arrêt d'un processus et nettoyage d'une prise incomplète.
- `evidence/media-03/` : média artificiel de quelques secondes (images de test et
  tonalités, pas une voix), timing et métadonnées de crédits. Les essais 01/02
  antérieurs sont conservés, sans écrasement.
- `evidence/prompt-checks-02.log` : copie embarquée du prompt et ses tests structurels.

Les conteneurs utilisent uniquement les images déjà en cache, sans pull :

- PostgreSQL : `sha256:18cfe3ef5e6815560c98237d6216d1e5119702fb0f3894c8785dd58b8bbe5d73` ;
- média : `sha256:616daff6857e4d9dc52f83dcc2deb7bd97cc6fbf96968ff4d719b9b6d8a53c3e`.

Qualification synthétique média : réseau coupé, racine readonly, 2 CPU/512 Mio,
128 processus, /tmp 512 Mio. PostgreSQL et worker : réseau Docker interne jetable,
aucun port hôte ni volume de production. Les traces de navigateur restent dans
le cache de qualification et ne sont pas livrées comme des données de production.

## Résultat final interface

**105 tests navigateur réussis**, campagne intégrale `ui-final-11.log` (6 min),
frontend construit une fois avant la campagne. Les contrôles couvrent notamment
la reprise des anciens projets arabes (traduction simulée), les ID/timecodes S1,
les brouillons hors ligne, conflits entre onglets, IME, archives, sessions expirées,
parcours mobile/desktop, rechargement, export MP4 et SRT réels synthétiques,
récupération/réimportation des médias et personnalisation préexistante.

Deux défauts corrigés pendant cette campagne : le suivi doit viser la carte de
regroupement entière pour la laisser au-dessus du lecteur agrandi, et le
redimensionnement de 1 200 segments doit conserver la position du champ visible.
La validation avant export reste sur la même page sans retour en haut.

Aperçus issus de données artificielles :
[ordinateur](previews/workspace-macbook15.png),
[iPhone 15](previews/workspace-iphone15.png),
[Pixel 6](previews/workspace-pixel6.png).
Ces deux derniers sont des viewports Chromium, pas des appareils réels ni des
validations Safari/Firefox. Les vidéos du parcours sont conservées localement
sous `web/frontend/test-results/journey-*` ; les fournisseurs y sont simulés.

## Reproduction

Dans l'environnement de développement préparé pour le dépôt :

```sh
make web-prompts-check
make web-dubbing-test
make web-test
make web-build
```

La commande `make` n’est pas installée dans le shell de cette qualification ;
les sous-commandes Python, Go, TypeScript et Vite ont été exécutées directement.
`prompt-checks.log` conserve cet échec d’outillage initial, remplacé pour les
résultats du prompt par `prompt-checks-02.log`.

`web-test` emploie l'environnement Compose isolé existant et son image outils ;
son script intègre désormais les tests préparatoires du doublage. Ces commandes
ne doivent pas être confondues avec une recette de déploiement.

Construire le frontend **avant** la campagne navigateur, puis conserver ce dist
immuable pendant toute la campagne : un rebuild simultané vide temporairement
les actifs et crée des 404 artificiels dans le banc de test. Attendre la connexion
avant de faire les requêtes API de test et l'URL cible avant Précédent/Suivant.
