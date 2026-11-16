# Capacité 2 h : préparation courte, sans lancement

**État : préparateur testé seulement. R2 a échoué sur CDN vidéo 403 avant tout fournisseur, selon l'administrateur. Aucun artefact frais n'est donc disponible.** Une campagne fraîche distincte (R3) et ses deux MP4 vérifiés sont prérequis. Ne réutiliser ni les textes du 29 septembre, ni les 182 étapes du pilote ancien. Aucun travail sur BG, aucune modification Go, image ou lancement dans cette livraison.

Le préparateur `web/dubbing/capacity_2h.py` réutilise directement `direct_render_candidate.build_graph` pour les bornes et la continuité du vrai rendu. Il prépare les JSON du protocole `tarjama-direct-stream-sync-v2` existant ; **aucun superviseur, client réseau, boucle de surveillance ou nouveau producteur**. Le courtier et le root existants gardent réservation physique, cgroups, échéances et nettoyage. Le brouillon antérieur de superviseur est conservé, abandonné, dans le banc privé ; il n'est pas livré comme chemin exécutable.

## Entrées étroites fournies après une campagne fraîche réussie

Le root prépare un export RO de quatre fichiers, sans Secret, cookie ni bibliothèque publique :

- `report.json` : rapport natif final `status=passed`, même run ID, prompt `translation-v7-short-respect-marks`, deux artefacts externes `fully_decoded=true` ;
- `manifest.json`, `voice.flac`, `subtitles.ass` : **entrées du rendu doublé final** de cette campagne fraîche, déjà acquises. Réutiliser le FLAC final, donc toutes ses prises fraîches, évite de recomposer leurs petits lots. Le manifeste lie leurs tailles/SHA ;
- une attestation root-owned 0444 (lisible par UID limité, pas besoin d'un processus root) contenant le contrat ci-dessous. Les chemins CLI restent ceux d'une qualification privée, jamais le volume de production.

Attestation JSON à remplir avec des preuves réelles, **pas un reçu de succès préfabriqué** :

```json
{
  "version": 1,
  "fresh_run_id": "<32 hex de la nouvelle campagne réussie>",
  "files": {
    "report.json": {"size": "<entier>", "sha256": "<SHA réel>"},
    "manifest.json": {"size": "<entier>", "sha256": "<SHA réel>"},
    "voice.flac": {"size": "<entier>", "sha256": "<SHA réel>"},
    "subtitles.ass": {"size": "<entier>", "sha256": "<SHA réel>"}
  },
  "fresh_voice_samples": "<compte entier du reçu FLAC/TAR déjà validé, 48 kHz>",
  "timeline_compatible": true,
  "repeat_offset_ms": "<raccord source mesuré dans la fixture v5, entier>",
  "safe_cuts": [
    {"source_ms": "<fin de pièce réelle>", "output_ms": "<fin de pièce correspondante>", "complete_take": true, "alignment_sha256": "<SHA alignement de la prise complète>"}
  ],
  "source_pin": {
    "id": "<nouveau pin technique 32 hex>", "stage": "committed", "generation": 1,
    "size": 628537095,
    "sha256": "6e4a67f8fc0be6a4b56bd40a94d1aca990644a25ab38ccf4e5bfb2ca573e18c8"
  },
  "output_quota_bytes": "<quota ENTIER du profil réellement réservé, pas une hausse demandée au job>"
}
```

Les chaînes `<...>` de cet exemple sont volontairement invalides. Les quantités sont des entiers dans le vrai fichier. Les coupes sont attestées à partir des paragraphes/prises/alignements durables de la campagne fraîche, après parole complète, **pas déduites de la seule fin d'un sous-titre** ; elles doivent aussi être des frontières exactes du plan existant et ne pas traverser une cue ou fenêtre de voix. La coupe retenue est la dernière admissible avant la fin raccourcie de la seconde occurrence. Le reste est silence français et image/audio original ; aucune prise n'est tronquée.

Source : fixture privée v5 déjà retenue, `/srv/vps-storage/tts-release-build-20261105/sirat-repeat-7200-v5-20261107/sirat-repeat-7200.mp4`, 7 199,844 s, 628 537 095 octets, SHA ci-dessus. Le root la vérifie et l'épingle sous une identité technique distincte ; le préparateur ne crée/retire aucun pin. Le root doit recontrôler le reçu mTLS vivant avant soumission. Le raccord et la compatibilité avec la nouvelle source téléchargée sont à mesurer, pas à supposer. Un écart de durée ≤100 ms peut être normalisé explicitement dans le plan vidéo (ratio consigné) ; au-delà, refus. La voix reste à sa vitesse naturelle.

## Commandes de préparation et composition, à exécuter plus tard

Depuis le dépôt, avec l'export frais RO `/fresh`, le reçu RO `/attestation/capacity.json` et un répertoire privé neuf `/prepared` :

```sh
python3 -B web/dubbing/capacity_2h.py prepare \
  --receipt /attestation/capacity.json --fresh /fresh --output /prepared
```

Cela écrit le plan non soumissible `capacity-plan.json` (`render_ready=false`), l'ASS S1 existant répété/décalé sans reflow, `voice-graph.txt` et l'argv descriptif de composition. Pas de fichier audio ni de POST. Les sources et les snapshots restent intacts ; une sortie existante différente est refusée.

Le root utilise ensuite **son sandbox média existant sans réseau ni secrets**, 2 CPU/1 Gio maximum, pour ces commandes FFmpeg ordinaires. Avant tout `atrim`, décoder le FLAC frais en s16 mono 48 kHz vers un compteur d'octets (pipe, pas fichier PCM) et exiger exactement `details.full_voice_samples*2`, avec code retour FFmpeg 0. Le compte attendu vient du reçu FLAC validé, pas de `format.duration` potentiellement absent. Si ce contrôle manque/échoue, arrêt. Le même root garde ses limites temps/disque et la réservation audio ; pas de nouveau runner.

```sh
# Exécuté par le root existant avec pipefail et contrôle des deux codes retour :
ffmpeg -nostdin -v error -threads 2 -protocol_whitelist file,pipe \
  -i /fresh/voice.flac -map 0:a:0 -ac 1 -ar 48000 -f s16le pipe:1 | wc -c

# Une seule composition audio ; aucune génération/ASR/alignement IA :
ffmpeg -nostdin -v error -threads 2 -protocol_whitelist file,pipe \
  -i /fresh/voice.flac -filter_complex_threads 1 \
  -filter_complex_script /prepared/voice-graph.txt -map '[v]' \
  -c:a flac -fs 805306368 /prepared/voice.flac
ffprobe -v error -show_streams -of json /prepared/voice.flac > /prepared/voice-probe.json
python3 -B web/dubbing/capacity_2h.py finalize \
  --receipt /attestation/capacity.json --fresh /fresh --output /prepared
```

Le plafond `-fs` n'est **jamais** une preuve de fin : `finalize` exige 48 kHz mono FLAC, time_base 1/48000 et compte d'échantillons exact. Un dépassement/counter absent refuse le manifeste ; pas de voix tronquée acceptée. Le FLAC est décodé une fois par occurrence et encodé en une passe, sans chaîne de 120 jonctions. L'ASS conserve les formes religieuses et annotations exactes déjà produites par la campagne fraîche.

## Un seul job de rendu, protocole qualifié inchangé

Après `finalize`, les fichiers sont `request.json`, `inputs.json`, `manifest.json`, `voice.flac`, `subtitles.ass`. La clé est stable et lie manifeste, nouveau pin et run frais ; pas d'écriture DB ni faux checkpoints. Le root existant, avec son identité mTLS **par fichiers protégés uniquement**, suit le protocole déjà qualifié :

1. POST `/v1/jobs` avec `request.json` (profil fixe `tarjama-direct-stream-sync-v2`, pin et SHA v5, params vides). Sauver le job ID authentifié ; un seul job. En cas de réponse perdue, même clé/definition, jamais nouvelle tentative improvisée.
2. PUT des **trois noms fixes** `/v1/jobs/ID/inputs/{manifest.json,voice.flac,subtitles.ass}`, Content-Length et `X-Content-SHA256` égaux à `inputs.json`. POST `/v1/jobs/ID/run`.
3. Suivi et annulation par le **root/watchdog existants** ; pas de boucle d'agent ni script de supervision ajouté ici. Le courtier rend avec son vrai profil, source épinglée RO, un seul encodage vidéo et sortie réservée.
4. Au succès, POST/GET `/v1/jobs/ID/handoff`, comparer taille/SHA au reçu et conserver les preuves avant ACK. Lecture RO de `ID.mp4` depuis la remise qualifiée pour les contrôles ci-dessous. Aucun téléchargement/copie complète pour chaque contrôle.

Quotas : source ≤2 h et ≤1 Gio, sortie plan ≤4 h, vitesse 0,5–4, ≤1000 pièces/fenêtres, FLAC ≤768 Mio, ASS ≤4 Mio, manifeste ≤2 Mio. Le préparateur applique les vrais validateurs de graphe. Il refuse un quota inférieur à **1,25× la taille fraîche mesurée, proportionnelle à la durée de sortie du plan**. Cela ne garantit pas la taille compressée : le plafond physique du profil reste décisif. Le 1 Gio privé du pilote ne suffit pas nécessairement ; jamais de hausse silencieuse par `params`.

Admission physique root : compter les phases simultanées réelles et ce qui existe déjà. Composition : plafond du nouveau FLAC plus sa réservation selon mécanisme existant. Rendu : FLAC préparé conservé + upload FLAC réservé + ASS/manifeste + quota MP4 physique ; source déjà épinglée, pas nouvelle copie par fenêtre. Maintenir racine ≥10 Gio, annexe ≥10 Gio après réservations et seuil opérationnel vidéo ≥10,75 Gio, MemAvailable ≥3,5 Gio, DiskPressure False ; fenêtre max4 h coordonnée, pas de Qwen concurrent. Ni garde ni profil modifiés par le préparateur. Relever temps/CPU/mémoire/I/O/disque avec l'observateur/root existants ; budget réel à confirmer après campagne fraîche, aucun calcul lancé ici.

## Vérifications existantes, sans secrets ni réseau

Dans le décodeur privé existant, MP4 en montage RO `/result.mp4`, manifests RO et preuves sur volume neuf writable. Pas d'identité fournisseur, socket Docker ou volume public dans le décodeur :

```sh
ffprobe -v error -count_frames -show_streams -show_format -of json \
  /result.mp4 > /prepared/result-probe.json
python3 -B web/dubbing/capacity_2h.py check \
  --receipt /attestation/capacity.json --fresh /fresh --output /prepared
ffmpeg -nostdin -v warning -xerror -threads 2 -protocol_whitelist file,pipe \
  -i /result.mp4 -map 0:v:0 -f null - 2> /prepared/decode-video.log
ffmpeg -nostdin -v warning -xerror -threads 2 -protocol_whitelist file,pipe \
  -i /result.mp4 -map 0:a:0 -f null - 2> /prepared/decode-audio.log
```

`check` vérifie 1920×1080, H.264/AAC, deux pistes, cadence rationnelle exacte, `round(output_ms*fps/1000)` images, durée ±200 ms et début des deux pistes à zéro ±5 ms. Son statut dit **métadonnées seulement**, pas PASS global : exiger aussi les deux décodages complets code0, absence d'alertes DTS/PTS, taille/SHA par lecture séquentielle égales au reçu authentifié et taille≤quota. Garder les logs natifs privés, pas seulement un hash.

Pour début, milieu, fin et raccord (`details.repeat_output_offset_ms`) : utiliser les commandes FFmpeg habituelles `-ss <secondes bornées> -i /result.mp4 -map 0:v:0 -frames:v 1 <repère>.png` et `-ss ... -map 0:a:0 -t 3 -c:a pcm_s16le <repère>.wav`, en séquence sous les mêmes caps. Points : 0,5 s, moitié, fin−2 s, raccord−1,5 s, raccord+0,5 s et transition vers le silence final. Pas de réencodage long supplémentaire. Écouter les raccords/sons/silences et inspecter les captions aux mêmes repères ; la présence de fichiers ou le décodage n'attestent pas l'intelligibilité ni une revue humaine.

## Nettoyage ciblé

Succès : preuves taille/SHA/metadata/décodages et revue conservées, ACK du seul job capacité pour libérer ses entrées. Le handoff peut rester temporairement pour l'écoute, avec rétention explicitée. Quand la preuve vidéo jetable n'est plus nécessaire, DELETE `/v1/jobs/ID/handoff` via le root existant, GET constate absence ; ne pas confondre avec la remise fraîche R3. Retrait du seul pin technique via `retire-safe-v1` après ses consommateurs, jusqu'au reçu retired. Retirer le nouveau FLAC de préparation seulement après vérification de son hash et succès/ACK. Conserver manifestes, logs et petits extraits ; aucun nettoyage de la campagne fraîche ou d'archives. Échec : diagnostic avant ACK, arrêt pour revue, pas de réparation ni relance automatique ajoutée.

Ce test ne produit qu'un MP4 de capacité du rendu. Il ne prouve pas le parcours URL/ASR/traduction/voix2h, premier export2h/disponibilité concurrente, reprise de nœud, source>1Gio ou qualité indépendante d'une répétition. Aucun de ces résultats n'est déclaré acquis.

## Recette de publication, revue séparée et inactive

La correction administrateur fait foi : **recette v1 effective `1a5c5236a931b5e3`**, six services `web/worker/egress/db/authdb/keycloak`. Le **service egress** doit conserver exactement `preview.local/atelier/web@sha256:19994f1cb8ab15277356be24380fba1982e62753d216ddb41a459effcdd5d39a`. `a296dc8…` est le **profil de téléchargement public**, pas une image de ce service. Les confondre est un refus du vérificateur.

Le root exporte la recette effective en JSON (sans convertir les secrets en valeurs), son hash et une preuve `{active_revision, active_recipe_sha256, public_download_profile_docker_id}`. Il prépare sa copie prospective avec seuls les champs images web et worker changés vers les refs OCI immuables du reçu final root. Aucun candidat historique aec6/f18/2ca recyclé. Outil de diff en lecture seule :

```sh
python3 -B web/deploy/qualification/derived/review_publication_20261116.py \
  --current /review/effective-v1.json --candidate /review/image-only.json \
  --evidence /review/effective-receipt.json \
  --web-image '<ref OCI web finale@sha256:...>' \
  --worker-image '<ref OCI worker finale@sha256:...>' --output /review/review.json
```

L'outil refuse tout autre changement (services, args, montages, ressources, réseau, secrets, activation) et requiert les deux refs immuables. Les deux nouvelles images ont été construites par root selon son reçu `worker-release-ae7095a5c2d2-20261116/receipt.json` : ce fichier n'est pas lisible par ce compte, donc aucun plan effectif n'a été prétendu validé ici. Les IDs Docker locaux `6c9dd420…`/`5887b429…` ne sont pas supposés être les configs CRI. Le root doit reprendre ses vraies correspondances manifest/index/config, faire dry-run serveur, répétition migration/retour arrière avec binaire exact, puis instruction propriétaire distincte. Aucun doublage activé ni septième service ajouté par une publication d'images seules.
