# Candidate de diagnostic YouTube — 1 octobre 2026

## Point de départ

Passation lue : `/home/codex/.tarjama-youtube-admin-20261001/README.md`.
L’audio Sirat réussit, mais l’essai vidéo du 09:12 UTC échoue. Dans cet essai,
CONNECT YouTube est accepté puis quatre CONNECT www.google.com sont refusés
par notre filtre. La catégorie anti-robot est également présente. La finalité
de ces demandes Google et leur lien causal avec l’échec restent inconnus.
Ne pas ouvrir google.com sur cette seule observation.

## Candidate construite, importée, non activée

- Source : `web-vps@aff9ff7`.
- Tag Docker : `tarjama-media:diagnostic-safe-20261001`.
- Docker ID : `sha256:19ebad74eee322e92943a4345b5fbfbd69036f822246ae0fd651a0666298330d`.
- Import K3s : `preview.local/atelier/media@sha256:1f835736c8590b9651b403efa7050bd6650eaba94ab9437249c5abf8503dc8a7`.
- Architecture linux/amd64, taille Docker 314654138 octets.
- Aucun service, profil ou déploiement actif modifié par cet import.

Image de retour du profil download, attestée par la passation administrateur :
Docker `sha256:76c8571d850066a9ddc74310ec5fee7b6fc27d53ca68a19d09c23a0c5b54007c`.
Ne pas substituer les autres profils à cette occasion.

## Changement exact

Le téléchargement active le flag fixe `--verbose`. Les captures stdout/stderr
restent bornées et internes au processus. En cas d’échec seulement, l’outil
émet un JSON synthétique versionné, construit uniquement à partir de valeurs
fixes, au lieu d’une copie expurgée de lignes arbitraires. Les marqueurs sont
extraits avant élimination du texte sensible : une ligne mentionnant les cookies
ne détruit plus l’information anti-robot ou l’hôte qui y figurait.

Champs : `diagnostic_version=1`, `category`, et au plus 16 `events` comportant :

- `stage` : webpage, player_api, player_javascript, javascript, media_transfer,
  redirect ; ce sont des marqueurs observés dans le log, pas une trace HTTP.
- `host` : noms publics exacts reconnus (dont www.google.com), familles CDN
  normalisées, ou other_host. Aucun chemin, query, identifiant vidéo, credential,
  fragment, port ou sous-domaine arbitraire n’est restitué.
- `refusal` : connect_refused seulement sur un marqueur explicite de refus du
  tunnel ; http_403_origin_unknown pour un HTTP Error 403 sans origine démontrée.
- `category` : catégorie fixe existante, dont youtube_bot_check.

Exemple conceptuel, sans prétention de résultat réel :
`{"stage":"redirect","host":"www.google.com"}`.
Un hôte sans stage redirect signifie seulement qu’une URL correspondante figure
dans le log. L’absence d’hôte ne prouve pas l’absence de connexion. stdout est
analysé avant stderr : les événements ne constituent pas une chronologie réseau
globale. Pour distinguer CONNECT local et réponse HTTP sous TLS, conserver la
capture administrée correspondante et laisser l’origine inconnue si nécessaire.

yt-dlp 2026.08.19 et Node v22.23.2 vérifiés dans la candidate. Proxy loopback,
formats, délais, nombres de reprises, allowlist, WARP, TLS et sandbox inchangés.
Le code actuel contient aussi les changements média antérieurs : le diff du
profil download à revoir est `isolated_tool.go`, notamment son flag verbose et
sa sortie diagnostique ; aucune activation des autres profils n’est demandée.

## Tests réalisés

Tests Go ciblés avec race detector : PASS (1,327 s), contrats isolés,
catégorisation et confidentialité. Couverture : faits conservés malgré cookies,
identifiants/path/query/signature et sous-domaines sensibles supprimés, sortie
JSON bornée, HTTP 403 ordinaire sans attribution abusive à YouTube.

Candidate exécutée sans réseau, rootfs read-only, UID10002, capabilities
retirées, NNP, tmpfs et limites CPU/mémoire/PID : échec attendu exit1, catégorie
connection_refused, étape webpage et hôte www.youtube.com visibles. Aucun appel
YouTube réel ni IA pendant cette préparation.

Preuves locales : `web/.cache/youtube-diagnostic-20261001/` : build.log,
tests.log, offline.log et import.json. Import sérialisé, disque après construction
environ 18 Gio libres ; aucune suppression de données ou d’images existantes.

## Protocole à revoir puis qualifier côté administrateur

1. Revoir le diff et la candidate. Garder l’image précédente disponible pour
   retour arrière. Ne changer que l’image du profil tarjama-download-v1 après
   revue ; préserver ses paramètres, relais, sandbox et limites.
2. Faire un unique essai track=video de YuV8IY-Bgoc via le profil réel, en dehors
   des jobs métier. Capturer les seuls éléments réseau nécessaires comme lors
   du précédent essai. Ne lancer ni audio supplémentaire, ni Groq, ni LLM,
   ni export et ne modifier aucun texte ou job utilisateur.
3. Avant ACK, copier les diagnostics privés et métadonnées dans les preuves
   administrées. Faire une synthèse sûre de l’étape et des hôtes observés,
   du refus CONNECT vs HTTP sous TLS et du signal anti-robot. Pas de stderr brut,
   de cookies ou d’URLs signées dans le rapport public.
4. Si l’opération échoue encore, arrêter les essais. Ne pas ouvrir de domaine,
   ajouter de cookie, contourner WARP ou multiplier les clients. Expliquer ce
   que les nouvelles preuves démontrent et ce qui reste inconnu.
5. Si elle réussit, vérifier le média hors réseau avec l’UID propriétaire,
   conserver empreinte et rapport avant ACK puis retirer seulement l’artefact
   temporaire du test. Un succès isolé ne prouve pas une résolution durable.

La candidate applicative affichant une erreur publique plus précise n’est pas
déployée non plus. Ne pas déployer d’ancienne recette de l’application publique.

## Prompt à transmettre

Lis `docs/YOUTUBE_DIAGNOSTIC_ADMIN_20261001.md` dans le dépôt Tarjama. La
candidate média est construite et importée, non activée. Revois son changement
de diagnostic structuré avant de remplacer uniquement l’image download pour
un essai vidéo unique, selon le protocole du document. Conserve les diagnostics
avant ACK. L’objectif est d’expliquer la demande www.google.com et de distinguer
le refus CONNECT local de l’échec anti-robot, sans élargir les protections ni
consommer de crédits IA. Rapporte la cause démontrée ou les incertitudes restantes.
