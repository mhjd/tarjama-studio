# Candidate BgUtils avec collecteur — passation du 1 octobre 2026

Suite : la collecte via le véritable courtier a été qualifiée en simulation
par l'administrateur sur cette image. Une candidate suivante ajoute une commande
d'observation sans téléchargement :
[passation observation BotGuard](YOUTUBE_BGUTIL_OBSERVATION_20261001.md).
Les statuts « non qualifiés » ci-dessous décrivent l'état initial de cette page.

## État

Suite de la revue administrateur :
`/home/codex/.tarjama-youtube-admin-20261001/bgutil-preparation/README.md`.

Le collecteur proposé est intégré et renforcé ; un observateur Node ciblé est
ajouté. **23 tests passent hors réseau dans l'image finale.** Image importée,
aucun profil ni service activé. Aucun token réel, téléchargement, appel IA,
modification de recette publique ou règle réseau. Aucune fiabilité YouTube
démontrée par ces simulations.

## Image et sources

Référence importée :
`preview.local/atelier/media@sha256:398bb5585ac0ae5f1ee79cdf159c8199f1b35309b54e93c937aad56434262185`.

Docker ID :
`sha256:57e60b91825d6b61f6eb9f4fe133144bea30dad5853e58abf0acf463acb39d5a`.

Tag local reconstruit : `tarjama-media:bgutil-candidate-20261001`.
Image amd64, UID10002:10002, environ1,35Go, aucun VOLUME implicite.
Ne pas sélectionner l'ancienne image c8e4cd… : elle ne contient pas le collecteur.

Dockerfile : `web/deploy/Dockerfile.bgutil-candidate`.
Sources : `web/backend/internal/bgutilcandidate/`.
La base, les versions et le lockfile restent ceux de la
[première candidate](YOUTUBE_BGUTIL_CANDIDATE_20261001.md) : yt-dlp nightly
2026.09.27.232945, Node22.23.2, base/provider et script BgUtils2.0.0,
bgutils-js4.0.3, canvas3.2.3. Les images de base et l'archive sont épinglées
par digest/checksum ; la limite déjà déclarée sur l'installateur canvas subsiste.

Le script BgUtils est maintenant **modifié par une instrumentation explicite**,
et non une compilation entièrement inchangée d'upstream. Le patch de construction
échoue si son point d'insertion n'existe pas exactement une fois dans la source
épinglée. Il insère uniquement l'observation avant la requête existante au
script interpréteur, sans ajouter une requête ni changer son URL.

SHA256 installés :

| Fichier | SHA256 |
|---|---|
| /app/admin/bgutil-collector.py | b5544f58fd1045cd7e9f30320caf62c2852568f905b717a2f09c1113fc78841f |
| /app/download-diagnostic/main.py | d57020c47c0a86c72be708df4cd1907c57e0f81378242edde71c6a309ea50dab |
| /app/bgutil/server/build/session_manager.js | 4f5482f14dce7c0497a1d8afb035cecb37591fc86a3c15df1a137ed443b3dfb7 |
| /app/bgutil/server/interpreter-host.cjs | 60272a95ceb75954f6761ae1cd37e5dbfd63e04bd5c40d356cd62476da5ecd07 |

## Contrat du collecteur administrateur

La commande du **futur profil séparé**, à qualifier puis autoriser, est :

```
/usr/local/yt-dlp/bin/python3 /app/admin/bgutil-collector.py
```

Elle reçoit ensuite uniquement la liste exacte d'arguments du téléchargement
acceptée par le wrapper : proxy fixe127.0.0.1:18080, formatsHTTPS vidéo ou audio,
sortie/outputs/media, URL YouTube canonique, délais/retries/limites inchangés.
Le collecteur valide cette liste avant tout sous-processus. Il appelle le wrapper
Python fixe sous `prlimit --fsize=1073741824 --cpu=14400 --nofile=128` ; aucun
Go intermédiaire ne supprime la trace. Ne pas invoquer le binaire Go historique
pour ce profil de qualification.

Le collecteur provient des fichiers de la passation administrateur, copiés au
build dans l'image, sans montage writable du dépôt. Modifications locales :

- validation des arguments avant lancement et vérification d'un média régulier,
  non vide, limité à1Gio avant d'accepter un succès ;
- schéma diagnostic_version2, rejet des clés JSON dupliquées et validation
  stricte de l'éventuelle liste d'hôtes interpréteurs ;
- lors du timeout ou de l'annulation, SIGTERM au wrapper puis jusqu'à2s pour
  qu'il arrête le groupe Node séparé, avant SIGKILL du groupe wrapper ;
- conservation des limites de flux64Kio et délai1790s, à inclure dans une limite
  de conteneur1800s, et environnement nettoyé ; aucune sortie brute restituée.

Le wrapper conserve son environnement Node nettoyé, cache/tmp/bgutil-cache0700,
umask077, timeout fournisseur20s et suppression du cache. Le collecteur ne copie
aucun cache. Il ne dépend pas d'une ENV Docker effacée par un parent.

**Succès :** `/outputs/media` et `/outputs/diagnostic.json`. Ce dernier est
créé exclusivement, sans suivre de symlink, mode0600. Le schéma borne sa taille
à moins de4096octets. Le profil futur doit déclarer les deux résultats et leur
budget total :1Gio média +4096octets maximum, en conservant toutes les limites
du contrat administrateur, notamment les tmpfs et les protections existantes.

**Échec :** code non nul et uniquement un JSON normalisé sur stderr. Ne pas
faire passer un échec pour un succès pour récupérer un artefact. Collecter les
diagnostics privés avant ACK ; sur succès, collecter les deux outputs et leurs
empreintes avant ACK. Les booléens restent une télémétrie du code candidat,
pas une attestation indépendante.

## Observation sûre du nom d'hôte

`interpreter-host.cjs` est appelé au point de réception de l'URL interpréteur,
avant le fetch existant. Il accepte uniquement une URL HTTPS avec autorité ASCII
et nom DNS valide, normalise la casse et limite le nom à253caractères. Userinfo,
port explicite, IP littérale, localhost et autorité non ASCII sont rejetés.
Chemin, query et fragment ne sont jamais restitués.

Node émet seulement un événement interne fixe `interpreter_host` et son nom
d'hôte. Python capture les flux de Node en mémoire bornée, jette tout le reste
et valide à nouveau l'événement. Le rapport final peut contenir
`interpreter_hosts`, liste de1à4 noms validés ; le collecteur valide cette liste
à son tour. Une erreur ou un timeout Node peut donc laisser ce nom disponible
sans exposer son message d'erreur libre.

Un nom absent reste absent : aucune valeur réelle n'a été observée ou inventée.
Ce champ **n'autorise jamais une destination**. Le filtre candidat doit toujours
refuser l'hôte inconnu. L'instrumentation n'implémente pas, à elle seule, une
opération « attestation seulement » : le profil/arrêt de cette observation
limitée reste à préparer par l'administrateur avant autorisation réseau.

## Résultats hors réseau et limites

23tests en3,255s, network-none, read-only, capacitésALL retirées, NNP,
2CPU/1536Mio RAM/swap identique,128PID, nofile128/core0, tmpfs/tmp16Mio,
/job16Mio et /outputs1152Mio nosuid/nodev/noexec. Aucun secret, volume de données
ou socket ajouté.

Les15tests candidat couvrent la version réelle du script, le seul fournisseur,
le directeur yt-dlp, les tokens synthétiques, proxy/TLS/arguments, erreurs et
flux filtrés, cache, arrêt des enfants, observateur Node réel sur URLs simulées
et présence du patch avant fetch dans le JavaScript compilé.

Les8tests collecteur couvrent succès/fichier diagnostic, échecs sans fuite,
succès sans token refusé, schema/trace/tailles/hôtes/clés dupliquées, symlink,
capture d'un sous-processus réel exécutant le wrapper avec **seul le téléchargement
remplacé par une simulation**, échec du wrapper réel, dépassement de flux,
timeout et annulation imbriquée collecteur→wrapper→processus analogue à Node.
Le petit média synthétique sert seulement à tester la collecte : ce n'est pas
une vidéo décodable ni une preuve de téléchargement.

Rejouer localement sans activation :

```
make web-bgutil-candidate-image
make web-bgutil-candidate-test
```

Preuves : `web/.cache/bgutil-collector-20261001/` : build.log, tests.log,
image-inspect.json, import.json et installed-sha256.json.

**Non qualifiés :** intégration au courtier et API outputs/diagnostics avant ACK,
filtre Unix dédié et accès exclusif, seccomp/AppArmor du runtime administré,
DNS/IP publiques épinglées, TLS, WARP sans repli, refus des destinations et
redirections interdites. Aucun profil candidat n'est actuellement enregistré
pour permettre à Tarjama ces tests : ne pas contourner cette absence par un
accès direct au runtime ou le relais partagé.

## Message administrateur

La nouvelle candidate contient le collecteur de votre proposition et
l'observateur Node limité aux noms d'hôte. Utilisez le digest398bb558…,
avec commande directe du collecteur, pas le Go de la base. Les23tests hors
réseau passent. Production et protections inchangées.

Merci de reprendre la qualification du profil administrateur dédié : deux
outputs/media et diagnostic.json, limite1Gio+4096octets, diagnostics d'échec
avant ACK et collecte de succès avant ACK, confinement identique. Qualifiez
d'abord ces chemins avec une simulation séparée hors réseau, sans autoriser
la fixture simulée en production. Le relais/filtre dédié et son accès exclusif
restent à installer/qualifier sous accord distinct.

Le nom réel BotGuard reste inconnu et refusé ; aucun accès Google/gstatic
général ni élargissement du filtre Tarjama. Toute observation réseau limitée,
puis toute autorisation d'un nom effectivement obtenu, reste à approuver
séparément. Aucune activation implicite ni téléchargement réel demandé ici.
