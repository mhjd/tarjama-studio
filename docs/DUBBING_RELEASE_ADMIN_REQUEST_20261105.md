# Doublage : lot administrateur pour qualification avant release

Cette note ne demande ni activation publique ni modification des protections.
Le worker applicatif candidat reste explicitement distinct et l'API de
production refuse par défaut la création de doublages. Le drapeau de release
est absent des recettes existantes et ne doit pas être posé avant validation.

## 1. Synchronisation et ressources de rendu

Image locale de rendu corrigée `tarjama-direct-stream:release-candidate-20261105`,
ID `sha256:641e63a33c08baed5a330f53015e0207273ed9634f7a2c4a72949fd04d9d0b4e`
(ID local, pas digest de registre). Par rapport à l'image qualifiée précédente,
`-bf 0` est ajouté au même encodage x264 pour éviter le décalage initial
de deux images dans le MP4 fragmenté ; les crédits fixes des références vocales
sont aussi ajoutés aux métadonnées MP4. Quatre tests conteneur hors réseau passent,
dont la cadence rationnelle réelle, durée, images, audio autour des raccords,
sous-titres, crédits et différence de début de pistes ≤ 22 ms. Sur trois secondes de
Sirat hors graphe complet, l'ancien encodage produisait 395 Kio et la variante
455 Kio : ceci n'est ni une estimation de taille pour une conférence entière,
ni une validation perceptive. Le profil de test n'a pas été modifié ici. Installer cette image sous un **nouveau** profil `tarjama-direct-stream-sync-v2` ; conserver `tarjama-direct-stream-large-test-v1` avec son image précédente pour la reprise des travaux v1. Les nouvelles demandes utilisent une recette v2 distincte.

Le rejeu privé Sirat annoncé par l'administrateur a depuis réussi : les deux
pistes commencent à 0 s, 1 608 images et décodage intégral ; voir
`DUBBING_SIRAT_REAL_20261104.md`. Consigner le digest complet de l'image
effectivement importée (préfixe rapporté `sha256:67147e7…`) et son lien avec
l'image locale avant de qualifier la chaîne de release.

Qualifier en environnement privé la dérive et la qualité sur cette fixture et sur
une conférence longue représentative : temps, débit, espace physique, CPU/RAM,
images perdues, timestamps audio/vidéo, écoute, qualité et synchronisation aux
frontières et à la fin. Comparer aussi la taille avec l'ancienne image. Un
dépassement de quota doit échouer sans publication. Pas de médias utilisateurs
vivants ni d'appel IA payant. Conserver reçus et diagnostics avant ACK.

Image locale du binaire de tests de cette candidate :
`tarjama-dubbing-tests:release-final-20261105`, ID
`sha256:f2a7b72a79c0acb6d60d7450db9a03c163ca09eeb316643f67bc99758d5c3c53`
(ID local). Le scénario Sirat existant et ses mounts sont décrits dans
`docs/DUBBING_SIRAT_REAL_20261104.md` ; il réutilise les prises déjà validées,
sans régénération, et ne démontre pas à lui seul le nouveau démarrage du
worker complet. Le test de lecture seule et le câblage passent hors réseau.

Le silence relevé dans Sirat vers 39,32–40,81 s correspond à une pause déjà
quasiment silencieuse de la source vers 48,20–49,49 s (moyennes respectives
environ -90,3 et -75,3 dB sur une seconde centrale). L'écart de durée appelle
une écoute au raccord ; aucune suppression automatique de pause n'est proposée.

## 2. Contrat de raccordement isolé du worker

Le binaire applicatif contient maintenant la commande explicite
`tarjama dubbing-worker`, qui refuse de démarrer sans
`TARJAMA_DUBBING_WORKER_EXPLICIT=1` et une configuration complète. Elle n'est
référencée par aucune recette active. Prévoir un service privé séparé, jamais
le worker média public, avec un seul consommateur logique et des accès réseau limités au
courtier mTLS et à PostgreSQL autorisé. `TARJAMA_DUBBING_BROKER_URL` ou
`TARJAMA_DUBBING_BROKER_SOCKET` (exactement un), puis les chemins absolus
`TARJAMA_DUBBING_TOKEN_FILE`, `TARJAMA_DUBBING_CA_FILE`,
`TARJAMA_DUBBING_CERT_FILE`, `TARJAMA_DUBBING_KEY_FILE`. Les fichiers sont
relus entre unités ; ne jamais fournir de secret en argument ni journal.

Répertoires existants, privés et distincts du code :
`TARJAMA_DUBBING_CHECKPOINT_ROOT`, `TARJAMA_DUBBING_SOURCE_ROOT`,
`TARJAMA_DUBBING_COMPOSE_ROOT`, `TARJAMA_DUBBING_VAD_ROOT`,
`TARJAMA_DUBBING_RENDER_ROOT` (durables et inscriptibles pour le worker),
`TARJAMA_DUBBING_VIDEO_DELIVERY_ROOT` et
`TARJAMA_DUBBING_AUDIO_DELIVERY_ROOT` (montages distincts en lecture seule des
seules remises scellées). Fournir PostgreSQL et les variables communes du
worker via secrets existants ; ne pas changer les règles d'accès.

À qualifier avant une recette de release : source pin sur bibliothèque réelle
avec reçus, réservation et reprise ; profils pérennes de synthèse, alignement,
fenêtre source, VAD continu, composition TAR et rendu direct, ou mapping
versionné équivalent aux noms actuellement qualifiés `*-test-v1` ; profils
et références épinglés ; quotas de temporaires et de sorties ; conservation et
réconciliation des intentions et tombes ; arrêt brutal du worker, du courtier
et du nœud ; annulation aux frontières et nettoyage sans perte de preuves.
La copie privée et le handoff doivent rester liés à identité, version et bail.

Le worker candidat relit l'identité entre unités et conserve les travaux lors
d'une erreur temporaire ou d'un 401/403 en cours d'unité, avec message d'attente
et reprise après expiration du bail. Un refus permanent de politique suit aussi
ce chemin : les opérateurs doivent le diagnostiquer au lieu d'attendre une
résolution automatique. Ce comportement reste à qualifier avec une vraie
rotation mTLS. Les sources épinglées sont automatiquement retirées après
publication acquittée ; la libération après annulation nécessite encore des
preuves terminales de tous les consommateurs. Les anciens jobs et résultats ne
doivent pas être effacés pour contourner ces limites.

## 3. API et contrôles de bout en bout

Un test de qualification en processus peut maintenant demander la recette
longue depuis l'API en mode `test` avec les deux commutateurs internes. Pour
une future release séparément autorisée, l'API peut être configurée avec
`TARJAMA_DUBBING_RELEASE_ENABLED=1` et
`TARJAMA_DUBBING_VIDEO_DELIVERY_ROOT` : elle refuse de démarrer si le montage
est absent, symbolique ou inscriptible. La lecture seule ne prouve pas à elle
seule que l'inode est scellé par le courtier ; cette propriété et l'isolation
du PV restent à qualifier administrativement. Ne pas propager le drapeau au
worker média ordinaire ; ne pas l'activer pendant cette qualification.

Vérifier dans un pod isolé le flux complet depuis la
demande : vidéo originale publiée immédiatement, synthèse et alignement par le
worker réel, publication du second MP4 sous contrôle version/bail, reprise
après arrêt et annulation. Le rendu Sirat antérieur utilisait des prises déjà
générées ; il ne valide pas ce démarrage. Capturer durées de file et de travail,
ressources, perte de réponse/ACK et isolement. La release publique reste bloquée
tant que ces essais, l'attribution des voix et l'activation explicite ne sont
pas achevés. Toute publication fera l'objet d'une instruction distincte.

## Résultat long reçu

Un rendu direct privé sur source réelle d'environ 1 h, voix synthétique, a été transmis et sa copie revérifiée hors courtier ; mesures et limites sont consignées dans `DUBBING_LONG_REAL_QUALIFICATION_20261105.md`. Ce résultat réduit l'incertitude sur le rendu 1080p, sans qualifier les modèles, la synchronisation perceptive ou une conférence de 2 h.
