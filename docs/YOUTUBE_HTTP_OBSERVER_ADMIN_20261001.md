# Observation HTTP réelle du téléchargement — candidate non activée

Passation lue : `/home/codex/.tarjama-youtube-admin-20261001/CANDIDATE_RESULT.md`.
Le précédent diagnostic cherchait des mots dans --verbose ; il ne permettait
pas d’établir les redirections. Cette candidate observe les objets de requête
et de réponse de la bibliothèque HTTP, sans déchiffrement par proxy intermédiaire.
Le blocage vidéo reste ouvert : aucun nouvel essai réel n’a été lancé ici.

## Image à revoir

- Source : `web-vps@4814c0f`.
- Tag : `tarjama-media:http-observer-20261001`.
- Docker ID : `sha256:a934d36ecb3239635c4f490e38edcff495f365469da6ea00d2154732da391479`.
- Import K3s : `preview.local/atelier/media@sha256:8f7e79167feba9ee3375e20eab4501cde8f3adab6df237e275eefd4c17d8319d`.
- Architecture linux/amd64 ; taille Docker 1183298230 octets.
- Image précédente du profil : `sha256:76c8571d850066a9ddc74310ec5fee7b6fc27d53ca68a19d09c23a0c5b54007c`.
- Aucun service, profil, permission ou recette actif modifié par l’import.

Le disque a environ 16 Gio libres après import (85 % utilisé). Pas de nettoyage
global ni de suppression d’images/données existantes ; ne pas multiplier les builds.

## Diff à revoir

`web/backend/internal/downloaddiagnostic/main.py` ajoute un observateur de la
version épinglée yt-dlp. L’exécutable CLI yt-dlp est remplacé dans le profil outil
par son interpréteur de venv appelant ce wrapper puis `yt_dlp.main` avec les
mêmes arguments. Le flag --verbose de la candidate précédente est retiré : les
paramètres de téléchargement retrouvent ceux de l’image qualifiée originale.
Node v22.23.2 et yt-dlp 2026.08.19 vérifiés dans la candidate.

Pas de modification des URL, headers, corps, cookies, handlers sélectionnés,
retries, formats, proxy loopback18080, WARP, allowlist, TLS ou limites.
Le wrapper ne lit pas de secret applicatif et ne fait aucun appel HTTP supplémentaire.

L’observation se fait dans les méthodes HTTPConnection.putrequest/getresponse
et _tunnel, utilisées par urllib et Requests/urllib3 dans cette image épinglée :

- Request : hôte normalisé et classe fixe tirée du chemin, sans chemin restitué.
- Response : hôte et statut HTTP effectif ; le corps est laissé intact.
- Redirect : statut 3xx et Location effectivement reçue, résolue relativement
  à la requête ; seuls hôtes source/cible et classe fixe sont restitués.
- Connect : résultat du tunnel, 200 après acceptation, statut de refus si fourni
  explicitement ; code absent si une erreur ne permet pas de l’établir.
- Player : après `_extract_player_response`, client fixe, statut de jouabilité
  fixe et indicateur youtube_bot_check issu de reason, sans le texte de reason.

Le contexte player est limité aux réponses passant par cette méthode : absence
d’événement player ne signifie pas absence de réponse de jouabilité ailleurs.
Les messages d’erreur généraux conservent leur catégorie séparée.

Les familles inconnues deviennent other_host. Les sous-domaines arbitraires
sont normalisés ; www.google.com reste identifiable, consent.google.com est
normalisé en google.com avec classe consent. Classes fixes : anti_bot pour
/sorry ou /sorry/*, consent pour consent.google.com, player_api, webpage, other.
Cette classe décrit une destination, pas une interprétation libre de la réponse.

Pas d’URL complète, query, fragment, token, identifiant vidéo, corps de réponse
ou valeur de header dans les diagnostics. Le wrapper imprime un objet structuré
en finally ; le Go le revalide et ne publie que des valeurs explicitement admises.
Diagnostic version2 : catégorie et marqueurs de logs secondaires plus `http`
contenant network (8 derniers), redirects (4 derniers), players (3 derniers).
Les tests vérifient une sortie inférieure à4Kio. Pas de chronologie globale
inventée entre ces listes ; chaque liste garde son ordre local. La capture
administrateur reste utile pour corréler avec egress/WARP et les tentatives.

Un CONNECT refusé se produit avant TLS vers la destination, et ne constitue pas
une réponse HTTP de cette destination. Une response observée sur ce chemin
HTTPS est reçue par le client après TLS. La candidate ne désactive ni la
vérification de certificat ni le contrôle de destination.

Limite : instrumentation spécifique aux handlers et interfaces de cette version.
Les WebSockets et un éventuel futur handler curl_cffi ne sont pas instrumentés.
Les versions et handlers ne doivent donc pas être changés pendant cet essai.
Un champ absent signifie « non observé », pas un comportement réseau démontré.

## Vérifications réalisées

- Go race : contrats outil, confidentialité, informations HTTP strictement
  filtrées, bornes, catégorisation ; PASS, 1,333s.
- Python avec la version yt-dlp qualifiée dans un conteneur network-none :
  3 tests PASS, 0,844s. Réponse locale 302 via http.client et Requests, Location
  vers Google/anti_bot observée ; body inchangé ; refus tunnel403 simulé ;
  réponse player LOGIN_REQUIRED/anti-robot simulée, reason non divulguée.
- Même suite embarquée dans la candidate : 3 PASS, 0,699s.
- Candidate exécutée UID10002, réseau absent, rootfs read-only, capacités retirées,
  NNP et tmpfs bornés : exit1 attendu, connection_refused. La trace HTTP est vide
  puisque le proxy loopback n’est pas disponible : ce n’est pas un succès réseau.
- Build, import sérialisé et diff check : PASS.

Preuves : `web/.cache/youtube-http-observer-20261001/`. Le fichier
wrapper-offline-private.log contient la sortie d’un test synthétique hors réseau,
pas un essai utilisateur. Ne pas diffuser de futurs stderr réels bruts.

## Protocole administrateur

1. Revoir les fichiers Python, download_trace.go, isolated_tool.go et Dockerfile.
   Vérifier le wrapper et l’image. Conserver le profil qualifié pour retour arrière.
2. Remplacer temporairement uniquement l’image tarjama-download-v1 selon la
   procédure administrée existante, avec admission suspendue et active=0 avant
   le redémarrage du courtier. Aucun déploiement de Tarjama ou autre profil.
3. Un seul essai track=video, source YuV8IY-Bgoc, hors jobs métier ; pas d’audio,
   IA, transcription, traduction ou export supplémentaire. Conserver la capture
   CONNECT et les diagnostics structurés privés AVANT ACK.
4. Rapporter : réponse 3xx source/cible et classe si observées, statut de tunnel
   Google, statut HTTP des réponses reçues, statut client player et indicateur
   anti-robot. Ne pas déduire une causalité non établie ni ouvrir un domaine.
5. Acquitter après copie des preuves ; restaurer la configuration qualifiée selon
   la procédure précédente. Aucun cookie personnel, sortie directe ou changement
   de protection. Si un succès intervient, qualifier le média hors réseau avant
   suppression du seul résultat temporaire ; un succès ne prouve pas une réparation.

## Message à transmettre

Lis `/home/codex/projects/tarjama-studio/docs/YOUTUBE_HTTP_OBSERVER_ADMIN_20261001.md`.
La nouvelle candidate instrumente les réponses/redirections HTTP effectives et
CONNECT, avec champs strictement filtrés, plus un signal distinct issu du player
API. Elle est construite et importée, non activée. Revois le code et le protocole
puis réalise l’essai vidéo unique décrit. Conserve les diagnostics avant ACK et
rapporte ce qui provoque la destination Google, si désormais observable. Aucun
domaine supplémentaire ni autre protection à modifier. Pas d’appels IA.
