# Candidate BgUtils — préparation hors réseau du 1 octobre 2026

**Cette page décrit la première candidate du commit3f3f99d.** La préparation
avec collecteur et observateur Node est décrite dans
[la passation suivante](YOUTUBE_BGUTIL_COLLECTOR_20261001.md). Le tag Docker local
a été reconstruit ; utiliser les digests, pas le tag, pour distinguer les images.

## État et périmètre

Candidate construite, importée dans le cache d'images Kubernetes et testée **hors
réseau**. Aucun profil, relais, recette active ou protection modifié. Aucun token
réel, téléchargement YouTube ni appel IA effectué. Cette candidate n'est pas une
résolution démontrée des erreurs anti-robot ou des HTTP403.

Contrat administrateur appliqué :
`/home/codex/.tarjama-youtube-admin-20261001/BGUTILS_CANDIDATE_CONTRACT.md`.
Sources et justification de la stratégie :
[enquête navigateur et tokens](YOUTUBE_BROWSER_AND_TOKENS_20261001.md).

## Image livrée

Tag local : `tarjama-media:bgutil-candidate-20261001`.

Docker ID :
`sha256:c8e4cdc8d9a6f6686ba71b70aaae3d89523a7b4bc13f671fe940696113db852d`.

Référence importée, utilisable uniquement lors d'une future qualification autorisée :
`preview.local/atelier/media@sha256:79b66c170e3c135731901167c948f51eefc51b54c01c8daa670b3cecc2044cd3`.
L'import ne démarre aucun service. Ne pas reporter cette image dans le profil
de production ni dans la recette publique à ce stade.

Dockerfile : `web/deploy/Dockerfile.bgutil-candidate`.
Sources de l'adaptation : `web/backend/internal/bgutilcandidate/`.
Image amd64, environ 1,35Go non compressés, UID/GID10002, aucun VOLUME implicite.
Entrypoint et binaire Go inchangés par rapport à la base nightly.

| Élément | Version ou empreinte |
|---|---|
| Base nightly, Docker ID | b4351ef96ffcdfd3a20f5efda2506c76e313aa6ced72d3a020e0a360fc834d31 |
| yt-dlp | 2026.09.27.232945 |
| Node exécuté et image de construction | 22.23.2 |
| Image Node de construction | sha256:48e4b67d85f87bd551df43704e24d252f56cc5f8e9718841aace50f19948f0f9 |
| BgUtils provider/base et script | 2.0.0, commit37169ee2656e08c5c2e5dc9df4c598c0cb4c88a8 |
| Archive source, SHA256 | aa92bac728aebe2d3dbf2081b27523da95ef0fbc6a97540b44b398ba5383ccc6 |
| Lockfile source, SHA256 | 240e3d9786a808919545f0877ffdcc2c1dc0391c2f80e9f03c376fbc6e7c7342 |
| Lockfile après suppression des dépendances de développement, SHA256 | a8b2a43e95934e983c9fc6ca61ef37ef3c7087faf5881da35f3ecb70766dcce5 |
| bgutils-js | 4.0.3 |
| canvas | 3.2.3 |
| canvas.node, SHA256 | c7c6d947ab98b1e33e9618b1d00951da720bd9d69b981b34b46b9e7ca3c0aa8b |
| generate_once.js compilé, SHA256 | dd114d9a3b0ae3ff1c42025ab11aed90d0fbec5665cbe62cc861e36ff1ea1ae6 |

`npm ci` utilise le lockfile source ; tous les scripts de lifecycle sont ignorés.
Seul l'installateur N-API précompilé de canvas est invoqué explicitement.
Le script SWC n'est pas exécuté. `npm prune --omit=dev --ignore-scripts` modifie
le lockfile embarqué, d'où les deux empreintes distinctes. Aucune installation
au runtime. L'empreinte du binaire canvas livré est contrôlée ; sa récupération
au build utilise l'installateur de la version verrouillée, sans checksum ajouté
à cette étape de téléchargement upstream.

## Invocation et écarts explicités

Le chemin fixe appelé par Go, `/app/download-diagnostic/main.py`, contient dans
cette image le wrapper candidat. Il valide **la totalité** des arguments du
profil existant, puis préfixe seulement :

```
--extractor-args youtube:player_client=mweb;fetch_pot=always
```

Formats vidéo/audio HTTPS, proxy `http://127.0.0.1:18080`, limites de fichier et
durée, retries2, socket timeout20s et FFmpeg désactivé en ligne restent inchangés.
Les flags libres, verbose, changement de proxy ou désactivation TLS sont refusés.

Le fournisseur est une **adaptation locale** de la base upstream2.0.0, et non
le plugin script upstream inchangé. Seuls `getpot_bgutil.py` (base) et
`getpot_tarjama.py` sont installés : pas de fournisseur HTTP, Deno ou Chromium.
Le script Node2.0.0 reste celui compilé depuis le commit épinglé. Le wrapper
refuse tout résultat sans token GVS fourni par ce fournisseur, même si yt-dlp
intercepte une erreur du provider ou annonce un succès sans token.

L'environnement Go reste inchangé. **Le wrapper Python construit explicitement
l'environnement nettoyé de Node**, avec XDG_CACHE_HOME=/tmp/bgutil-cache et
HOME=/tmp. Il ne repose pas sur une ENV Docker. Cache0700/umask077, aucun cache
persistant ni partagé ; suppression à la sortie normale ou en erreur. Une mort
brutale de tout le conteneur élimine son tmpfs. Aucun traitement concurrent dans
ce conteneur n'est prévu.

Les flux Node sont capturés dans une limite commune de64Kio, jamais recopiés
dans les logs. Timeout20s, arrêt du groupe de processus en cas de timeout,
annulation et même après une sortie nominale. yt-dlp ne reçoit pas de logger
verbose ; ses flux sont jetés. La sortie du wrapper est limitée à un objet
`TARJAMA_BGUTIL_TRACE` : catégorie fixe et quatre booléens
provider_available/provider_invoked/token_nonempty/token_supplied.

**Limite à régler avant un essai via le courtier :** le binaire Go conservé de
la base filtre les diagnostics et ne conserve pas ce nouveau traceur BgUtils.
Il ne restitue pas non plus de diagnostic de téléchargement réussi. Le test
hors réseau valide le traceur du wrapper ; il ne valide donc pas la livraison
de ces booléens par le courtier. Une capture administrateur strictement filtrée
de cette ligne, ou une adaptation/requalification de la sérialisation Go, est
nécessaire avant de revendiquer une observation complète du futur essai.
Ne pas activer de logs bruts pour contourner cette limite.

## Qualification hors réseau

**13 tests passent en2,377s dans l'image finale**, avec network-none, racine
read-only, toutes capacités retirées, NNP, 2CPU/1536Mio RAM et swap identique,
128PID, nofile128/core0, tmpfs /tmp16Mio, /job16Mio, /outputs1152Mio,
nosuid/nodev/noexec. Aucun montage de données, secret ou socket.

Tests : sélection du seul fournisseur, version Node-script réelle sans réseau,
transmission du proxy fixe, refus proxy absent/différent et TLS désactivé,
token simulé via le directeur réel yt-dlp, token simulé fourni au wrapper,
refus d'un succès sans token, réponses mal structurées, sorties/URL/exceptions
simulées contenant des marqueurs secrets, capture bornée, environnement nettoyé,
permissions et suppression du cache, arrêt des descendants sur timeout et
SIGTERM. Les processus zombies ne sont pas considérés comme actifs ; la
récolte finale par l'init du conteneur administré reste une propriété du runtime.

Commandes reproductibles, aucune activation :

```
make web-bgutil-candidate-image
make web-bgutil-candidate-test
```

Preuves locales : `web/.cache/bgutil-candidate-20261001/` : build.log,
tests.log, versions.json, image-inspect.json, import.json. Le journal exploratoire
director-offline.log antérieur n'utilise que des données synthétiques.

## Passation administrateur — prérequis restants

1. Conserver le profil de production, ses limites et protections. Préparer un
   filtre/relais **dédié** à la candidate, inaccessible aux autres profils.
2. Conserver les destinations YouTube existantes ; étudier l'exception exacte
   jnn-pa.googleapis.com:443. Ne pas élargir le filtre Tarjama partagé.
3. L'hôte du script BotGuard reste inconnu : refus par défaut. Lors d'une
   observation séparément autorisée, recueillir uniquement le nom nécessaire,
   sans URL complète, query, binding, token, corps ou cache, puis faire revoir
   ce nom avant autorisation. Aucune liste générale Google/gstatic.
4. Qualifier restrictions de destination/redirection/IP privée, panne de relais
   et WARP sans repli direct, rejet des erreurs TLS, seccomp/AppArmor effectifs,
   contraintes du courtier et livraison des booléens de diagnostic ci-dessus.
   Les tests Docker locaux ne qualifient pas ces propriétés du filtre futur.
5. Après accord distinct, essai unique b1MKJ5gHig0 via les profils administrés,
   médias audio+vidéo, diagnostics filtrés conservés avant ACK, puis restauration
   du profil précédent. Ne pas annoncer que les tokens corrigent le blocage
   avant cet essai ni que sa réussite isolée garantit une fiabilité durable.

Aucune activation ou modification réseau n'est demandée implicitement par cette
passation. Le token ne garantit pas de résoudre une redirection anti-robot
YouTube déjà observée avant le téléchargement média.
