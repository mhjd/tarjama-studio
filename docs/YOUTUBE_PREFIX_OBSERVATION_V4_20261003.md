# Candidate d’observation BotGuard v4 — 3 octobre 2026

## Contrat appliqué

Revue administrateur lue : `/home/codex/.tarjama-youtube-admin-20261001/PREFIX_CLASSIFICATION_REVIEW_20261003.md`. Provenance upstream et limites : [revue des préfixes](YOUTUBE_PREFIX_CLASSIFICATION_REVIEW_20261003.md).

Le schéma v4 ajoute `prefix_family` aux événements Node et au diagnostic final. Enum fermé : `google_js_bg`, `google_js_th`, `anti_bot`, `noncanonical`, `other`. La classification utilise la chaîne brute et les frontières exactes `/js/bg/`, `/js/th/` et `/sorry` ou ses descendants. Un échec de canonicalité donne toujours `noncanonical` avant reconnaissance de famille.

`path_class`, `grammar_id=google_bg_js_v1`, `path_shape.prefix_expected` et `path_shape.rejection_reason` conservent leur sens bg. **Une famille th reste `other/prefix_mismatch`, avec prefix_expected=false.** Reconnaître cette famille n’autorise pas sa récupération.

Les seules modifications de `path_shape` sont l’application des classes de longueur et d’alphabet aux deux préfixes connus. Elles ne s’appliquent qu’à un unique segment final, sans slash ; le suffixe `.js` est retiré seulement quand présent. Sous-segment supplémentaire : deux valeurs `unavailable`. Segment vide : deux valeurs `empty`. Aucune URL, chemin, partie variable, longueur exacte ou empreinte du challenge n’est publiée.

Le validateur accepte uniquement la version4, les champs exacts, types réels et enums fermés. Il rejette les clés dupliquées, y compris imbriquées. Les cohérences vérifiées incluent famille/canonicalité/origine/query/fragment, famille bg/prefix_expected, famille th/other/prefix_mismatch, anti_bot/classe anti_bot, les couples longueur/alphabet, la disponibilité selon le nombre de segments et la priorité du motif de rejet. Les limites des événements et streams restent inchangées. Cette télémétrie est produite par le code candidat, pas une attestation indépendante.

Exemple **synthétique**, qui ne prétend pas décrire le chemin réel :

```json
{"diagnostic_version":4,"operation":"interpreter_host_observation","outcome":"observed","interpreter_host":"www.google.com","path_class":"other","grammar_id":"google_bg_js_v1","query_present":false,"fragment_present":false,"prefix_family":"google_js_th","path_shape":{"canonicality":"canonical","authority_exact":true,"prefix_expected":false,"suffix_js":true,"segment_count":"three","variable_length":"1_64","variable_charset":"allowed","rejection_reason":"prefix_mismatch"}}
```

Le stderr d’échec reste un objet fixe avec diagnostic_version4, operation et outcome=failed. Le diagnostic réussi reste écrit exclusivement dans `/outputs/observation.json`, permissions0600. Aucun argument libre accepté.

## Image immuable

Import réalisé dans le cache uniquement ; aucun service démarré :

```text
preview.local/atelier/media@sha256:f1e877927a2b44b056a6d65950b4450b3ba999b756d4f3e30f001e4c4424eaf9
```

Docker image ID :

```text
sha256:89ebda8b4d708f97890cac017babe1477a1bbb3835d572fa0e481de612539e5d
```

Plateforme linux/amd64, utilisateur10002:10002, entrypoint fixe sans arguments :

```text
/usr/local/yt-dlp/bin/python3 /app/admin/bgutil-observe.py
```

Le tag local `tarjama-media:bgutil-observation-20261003` est mutable ; utiliser les références immuables ci-dessus. Versions épinglées et base inchangées. Les outils présents dans l’image ne doivent pas être invoqués via une commande libre ; le profil d’observation utilise uniquement l’entrypoint dédié.

## Tests et preuves

**36 tests hors réseau réussis en9,348s**, dans l’image finale avec `--network none`, lecture seule, capabilities supprimées, no-new-privileges, limitesCPU/mémoire/PID/fichiers et tmpfs bornés.

Les nouveaux tests couvrent :

- chemin compilé upstream avec challenge th synthétique : une seule requête simulée à la page, arrêt avant fetch de l’interpréteur ; famille th présente et aucun marqueur sensible publié ;
- matrice v4 de19cas : familles exactes/proches, sous-segments, segments vides, bornes1/256/257, alphabet incorrect, query/fragment vides, encodage, Unicode et canonicalité ;
- huit cas bruts d’autorité/canonicalité : port, casse, domaine trompeur, userinfo, HTTP, backslash, espace et contrôle ;
- schémas incohérents : famille, origine, booléens, ancien schéma3, raison/classe, nombre de segments, longueur/alphabet, champ imbriqué supplémentaire et clés dupliquées aux deux niveaux.

Les tests précédents restent exécutés, notamment transport borné/proxy fixe/TLS, arrêt sur challenge bg, nettoyage, arguments refusés et absence de secrets synthétiques dans les sorties. Aucun token réel, média, appelIA ou export utilisateur.

Commandes reproductibles :

```sh
make web-bgutil-observation-image
make web-bgutil-observation-test
```

Sur ce VPS sans make système, utiliser `web/.cache/make` pour les mêmes cibles. Preuves : `web/.cache/bgutil-prefix-v4-20261003/` : build.log, tests.log, image-inspect.json, import.json et source-sha256.json. Les empreintes portent uniquement sur le code.

## Suite administrateur

Adapter la collecte et sa fixture au schéma4 : nouveau champ fermé `prefix_family`, diagnostic_version4, événement schema_version4, cohérences décrites ci-dessus. Qualifier la collecte synthétique avant une observation limitée via le courtier séparé, selon l’autorisation administrateur applicable ; conserver le diagnostic filtré avant ACK et vérifier le nettoyage.

Aucune observation réelle n’a été relancée côté Tarjama. Le test réel pourra confirmer ou infirmer th ; ne pas présenter les preuves v3 comme une confirmation. Aucune troisième famille à deviner si `other` persiste.

La liste positive reste vide, CONNECT Google interdit, `/sorry` interdit. L’observateur s’arrête avant fetch même lorsqu’une famille est reconnue. Le récupérateur reste non installé/non activé. La production, les profils actifs et les recettes restent inchangés.
