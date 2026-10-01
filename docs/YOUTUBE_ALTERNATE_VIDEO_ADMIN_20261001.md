# Essai sur une autre vidéo — demandé par le propriétaire

Objectif : vérifier si le refus récent se reproduit sur une autre source, sans
changer simultanément yt-dlp, WARP, paramètres ou protections. Le propriétaire
suppose que les tentatives répétées sur Sirat pourraient contribuer au blocage ;
cette hypothèse n'est pas démontrée. Un succès sur une autre vidéo ne permettra
pas de distinguer à lui seul effet de la source, du temps, de l'IP ou du client.

Source proposée : https://www.youtube.com/watch?v=b1MKJ5gHig0
Vidéo arabe France24 d'environ1min54, déjà utilisée dans le test indépendant,
distincte de Sirat. Ne pas essayer Sirat dans cette qualification.

Candidate : `tarjama-media:ytdlp-nightly-20261001`, Docker ID
`sha256:b4351ef96ffcdfd3a20f5efda2506c76e313aa6ced72d3a020e0a360fc834d31`.
Import : `preview.local/atelier/media@sha256:d17bde8575a85f230f49bb5e8cead6b4156fc4a17bc6adecfead0c8f5465b1b6`.
Version2026.09.27.232945. Voir YOUTUBE_YTDLP_UPDATE_ADMIN_20261001.md et les
passations YTDLP_UPDATE_RESULT.md / FULL_MEDIA_RESULT.md.

## Procédure bornée

1. Revoir la disponibilité et l'identité exacte de la candidate. Remplacer
   temporairement seulement l'image download selon la procédure administrée,
   après drain/active0. Aucun domaine, cookie, repli réseau ou autre profil changé.
2. Une seule opération track=video sur b1MKJ5gHig0, mêmes arguments et limites
   que l'essai vidéo Sirat. Pas de retry supplémentaire ni de traitement métier.
3. En cas d'échec, conserver diagnostics privés avant ACK et rapporter les statuts
   observés sans déduire l'hôte exact d'une valeur other_host. En cas de succès,
   vérifier empreinte, piste vidéo, durée et décodage début/milieu/fin hors réseau.
   L'audio séparé et le parcours complet ne font pas partie de cet essai comparatif.
4. Acquitter après copie des preuves, nettoyer uniquement les temporaires de cet
   essai, restaurer exactement le profil précédent avec active0. Aucun appel IA,
   export, modification des textes/projets, activation durable ou boucle d'essais.

Le compte codex ne dispose pas d'un job enregistré permettant cet essai ni du
droit de changer le profil administré. La présente passation prépare la demande,
elle ne rapporte pas un résultat déjà obtenu.

## Résultat reçu

Passation `ALTERNATE_VIDEO_RESULT.md` lue : opération
`ec4ffab2ce966b5d110d0567dab3fffa`, fin11:27:02UTC, échec exit1 en6s,
aucun média. Même image nightly vérifiée. Quatre redirections HTTP302 YouTube
vers www.google.com/anti_bot, puis CONNECT403 refusés localement ; tunnel
YouTube/WARP200. Aucun Googlevideo observé. Playerother LOGIN_REQUIRED/anti-robot,
playerweb OK : un playerOK ne prouve pas l'accès média.

Le blocage se reproduit donc sur une source distincte ; il n'est pas limité à
Sirat. Cela n'établit pas la cause IP/client/session/historique. Profil original
restauré, active0/draining=false, aucune donnée ou protection modifiée, aucun IA.
La revue des fournisseurs de jetons reste une piste séparée, non une réparation
validée : voir `YOUTUBE_BROWSER_AND_TOKENS_20261001.md`.
