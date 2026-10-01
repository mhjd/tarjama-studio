# BotGuard : observation limitée préparée, 1 octobre 2026

## Qualification administrateur prise en compte

Rapport lu :
`/home/codex/.tarjama-youtube-admin-20261001/BGUTILS_BROKER_RESULT.md`.

Sur la candidate du commitea2bf64, l'administrateur a qualifié le véritable
courtier temporaire : succès avec deux outputs synthétiques récupérés et
empreintes vérifiées ; échec conservé avec diagnostic filtré avant ACK ; refus
anonyme401 ; ACK et suppression des outputs ; arrêt/nettoyage du courtier de
test. Production comparée avant/après : inchangée. Aucun média réel, token réel
ou contact YouTube/IA. Les23tests Tarjama n'ont pas été rejoués par cet essai.

Assertions runtime vérifiées : UID10002, loopback uniquement, NNP, Seccomp2,
CapEff0, absence de socket Docker. AppArmor exact et politique du processus
courtier temporaire restent non qualifiés. Les preuves root privées référencées
dans le rapport ne sont pas diffusées ni copiées dans le dépôt.

Prototype de filtre dédié :6tests unitaires PASS, **non installé**, aucun droit
jnn réel ajouté. Restent revue/qualification réseau et Unix, permissions,
montage réservé au sidecar candidat, confinement du service, configuration
Ansible et refus depuis les autres profils. La borne de résolution DNS système
doit être traitée avant activation, comme demandé dans le rapport.

## Nouvelle candidate préparée hors réseau

La nouvelle commande sépare la découverte d'hôte d'un téléchargement complet.
Elle est préparée pour une future opération administrateur distincte, **non
exécutée sur le réseau**. Aucun profil, filtre ou recette active modifié.

Image importée :
`preview.local/atelier/media@sha256:14859b35ca24578b4a9814cc170443aba2e878fe6a8bb598fa4026b61db56e24`.

Docker ID :
`sha256:f762458989cab0e36072860759eed556351adff478452bd66a64701f98086923`.

Tag local reconstruit : `tarjama-media:bgutil-candidate-20261001`.
Versions, base et restrictions de construction inchangées ; voir les
[versions épinglées](YOUTUBE_BGUTIL_CANDIDATE_20261001.md).
L'import n'a activé aucun service. Utiliser le digest ci-dessus pour ce nouvel
essai, pas les références des anciennes candidates ni le tag mutable.

Sources : `web/backend/internal/bgutilcandidate/observe.py`, `observe-host.mjs`,
`interpreter-host.cjs`, `patch-interpreter.cjs`, `test_observe.py` et
`web/deploy/Dockerfile.bgutil-candidate`.

Une correction de l'instrumentation précédente est incluse : BgUtils est un
module ESM ; le point d'insertion doit utiliser `createRequire(import.meta.url)`
pour charger l'observateur CommonJS. L'ancien appel direct à `require` n'était
pas validé par les tests qui vérifiaient seulement l'observateur isolé et la
présence textuelle du patch. Le nouveau test exécute le chemin réel du JavaScript
compilé avec un challenge synthétique, en mode normal et observation. Cette
correction n'a concerné aucun profil actif.

## Contrat de l'opération observation seulement

Commande fixe du **futur profil administrateur**, aucun argument accepté :

```
/usr/local/yt-dlp/bin/python3 /app/admin/bgutil-observe.py
```

Python exécute uniquement Node sur `/app/bgutil/server/observe-host.mjs`, avec
l'environnement nettoyé existant, proxy fixe `http://127.0.0.1:18080`, cache
privé/tmp/bgutil-cache0700, HOME=/tmp, umask077, capture64Kio maximum et timeout20s
arrêtant le groupe de processus. Node est lancé sous le prlimit existant
(fsize1Gio, cpu14400, nofile128). Le cache est supprimé après succès ou erreur.
Aucun URL de vidéo, content-binding, cookie, secret ou paramètre libre.

Le transport de cette commande n'accepte que :

- GET `https://www.youtube.com` ;
- POST `https://www.youtube.com/youtubei/v1/att/get?prettyPrint=false`, uniquement
  si le challenge n'est pas obtenu sur la page, selon le code upstream épinglé.

TLS reste vérifié ; proxy obligatoire, aucun proxy Axios ambiant ; timeout8s
par requête, corps réponse limité à2Mio, corps requête64Kio, aucune redirection
suivie. Les destinations interpréteur, jnn, Google anti-robot, médias et toute
autre URL sont refusées localement. Ce contrôle client s'ajoute au filtre
administrateur ; il ne remplace pas le confinement réseau.

La commande appelle uniquement le lecteur de challenge du SessionManager compilé,
pas `generatePoToken`. Au point de réception de l'URL interpréteur, elle enregistre
uniquement le nom DNS ASCII normalisé et **s'arrête avant le fetch**. Même une
URL interpréteur invalide entraîne l'arrêt, sans requête. Aucun interpréteur
téléchargé/évalué, aucune exécution BotGuard, aucun GenerateIT, token ou média.
Le fallback `/att/get` conserve ici le contexte WEB upstream ; l'observation
n'est pas un essai de téléchargement mweb et ne prouve pas son fonctionnement.

Succès de découverte : un seul output `/outputs/observation.json`, mode0600,
création exclusive sans suivi de symlink, limité par le schéma à moins de4096octets :

```json
{"diagnostic_version":1,"operation":"interpreter_host_observation","outcome":"observed","interpreter_host":"example.invalid"}
```

Cet exemple est synthétique : **aucun nom réel n'a été obtenu**. Si la découverte
échoue ou ne fournit pas exactement un nom valide, code non nul et uniquement
un diagnostic fixe d'échec sur stderr, sans erreur Node libre. Un succès signifie
« nom observé », jamais « domaine autorisé » ou « token généré ». Le futur profil
doit collecter l'output ou les diagnostics avant ACK ; ne pas capturer les flux
Node bruts, challenge, corps, query, cache ou argv.

L'observation limitée n'a pas besoin de contacter jnn : ne pas confondre ce
périmètre avec celui d'un futur test complet du provider. Si YouTube redirige
vers sa page anti-robot ou refuse les requêtes, la découverte peut échouer ;
ne pas contourner ce refus ni inventer un hôte.

## Qualification locale

**28 tests passent en8,425s dans l'image finale, hors réseau**. Les23tests
précédents continuent de passer. Cinq tests ajoutés vérifient :

1. proxy fixe, deux endpoints/méthodes seulement, absence de suivi de redirection
   et limites de transport, avec un adaptateur Axios synthétique ;
2. vrai chemin compilé de lecture du challenge : une requête simulée à la page,
   nom d'hôte observé et aucune requête interpréteur ;
3. compatibilité ESM de l'observation en mode provider normal, sans évaluation
   du contenu interpréteur synthétique ;
4. artefact filtré/mode/taille et refus d'un succès sans nom, nettoyage du cache ;
5. refus d'arguments libres avant tout sous-processus.

Racine read-only, network-none, capacitésALL retirées, NNP, UID10002,
2CPU/1536Mio RAM/swap identique,128PID, nofile128/core0 et tmpfs actuels conservés.
Aucun secret, socket ou volume de données ajouté. Les fixtures de transport ne
qualifient ni le relais réel ni TLS/WARP/DNS ou l'intégration API de cette nouvelle
opération. La collecte réelle précédemment qualifiée concernait l'ancienne
candidate et le profil simulé de téléchargement, pas ce nouvel output.

Preuves : `web/.cache/bgutil-observation-20261001/`, build.log, tests.log,
image-inspect.json, import.json. L'import intermédiaire à27tests est conservé
séparément sous import-27-tests.json et import-before-prlimit.json ; ne pas
les sélectionner.

Rejouer sans activation :

```
make web-bgutil-candidate-image
make web-bgutil-candidate-test
```

## Suite administrateur, sous accord distinct

La remontée du diagnostic de téléchargement est qualifiée en simulation, et
l'opération attestation/observation seulement est maintenant définie dans cette
nouvelle image. Merci de revoir la commande fixe sans arguments et l'output
observation.json, puis qualifier sa collecte API en simulation avant tout réseau.

Restent la borne DNS, l'installation/confinement/accès exclusif du filtre Unix,
et leurs tests réels. Ces actions et l'observation externe nécessitent l'accord
distinct explicitement demandé dans BGUTILS_BROKER_RESULT.md : rien n'est activé
par cette passation. Conserver les protections et le profil de production.

Après cette qualification et autorisation, une observation unique peut recueillir
le nom exact. Revoir ce nom **avant** d'autoriser son accès ; aucun ajout
automatique, wildcard Google/gstatic ou changement du filtre partagé. Le test
complet audio/vidéo avec tokens demeure une étape séparée, autorisée ensuite.
