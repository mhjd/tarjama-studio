# Échec de récupération YouTube — 1 octobre 2026

## Résultat confirmé après qualification HTTP (09:41 UTC)

Passation administrateur lue :
`/home/codex/.tarjama-youtube-admin-20261001/HTTP_OBSERVER_RESULT.md`.
L’unique essai vidéo instrumenté `091d4edeeda2cf61b6b1b3afc0de950f`
échoue avec exit1, sans média, sans traitement IA ni modification des textes.

Le client reçoit réellement quatre redirections HTTPS HTTP302 de www.youtube.com
vers www.google.com, classe anti_bot (/sorry ou /sorry/*). Les connexions vers
YouTube via egress puis WARP sont acceptées200. Les tunnels vers Google sont
ensuite refusés403 par notre filtre avant TLS vers Google. Ces403 ne sont donc
pas des réponses de Google ou d’un serveur média. La redirection YouTube précède
le refus local ; ouvrir Google ne corrigerait pas à lui seul le contrôle anti-robot.

Des réponses API player HTTP200 coexistent avec un statut LOGIN_REQUIRED et
motif youtube_bot_check pour un client normalisé other, et OK pour web. Cela
ne prouve pas l’existence de formats vidéo exploitables. Les listes bornées ne
permettent pas de reconstruire une chronologie globale de chaque client.

La cause de la demande Google est démontrée pour cet essai. Le déclencheur du
contrôle YouTube (IP/session/client/autre) reste inconnu, et cette preuve ne
doit pas être extrapolée aux anciennes opérations sans diagnostics. WARP n’a
pas empêché le contrôle anti-robot dans cet essai ; aucune panne de WARP n’y
est démontrée. Le téléchargement vidéo reste bloqué, sans réparation qualifiée.

L’administrateur a restauré octet pour octet la configuration du courtier et
l’image download originale `76c8571d…`, active0/draining=false. La candidate
observatrice n’est pas active. Aucun domaine supplémentaire autorisé et aucun
déploiement applicatif effectué. Les preuves restent dans le répertoire privé
administré mentionné par sa passation, conservées avant ACK.

Suite produit possible : proposer la réimportation de la même vidéo dans le
projet existant, sans perdre les textes ni relancer l’IA. Cette possibilité
n’équivaut pas à une résolution du téléchargement YouTube. Toute autre stratégie
de téléchargement nécessite une revue et un essai séparés ; pas de reprises
automatiques en boucle ni d’ouverture de domaine sans justification.

## Constat réel

L’utilisateur signale des reprises échouant pour Sirat un nabi. Le worker
déployé rapporte, pour le job `5c0b132ddac10ce20714876655475c54`
de type `restore_download` :

- 08:02:54 UTC : opération `007d94bb7d4af486eab1d2b84a6e3b38`,
  profil `tarjama-download-v1`, catégorie `youtube_bot_check`.
- 08:04:04 UTC : opération `0b1d7d772339a1221024acf61295e151`,
  même profil, catégorie `http_403`.

La première catégorie atteste un refus anti-robot YouTube. Le 403 seul ne permet
pas de distinguer un refus source d’un refus du filtre CONNECT. Pas d’erreur LLM.
Le code perdait la catégorie après sa journalisation : une erreur générique
arrivait dans Store.Fail, puis MediaRecovery ignorait le message public du job.

## Correction applicative préparée

Les refus anti-robot, HTTP 403 et vidéo indisponible du profil de téléchargement
conservent désormais leur catégorie et un message public fixe. Ils restent
terminaux, sans boucle de reprises automatiques. Les diagnostics privés bruts
ne sont jamais exposés. MediaRecovery affiche le message public uniquement
en état failed ; les états actifs continuent d’ignorer les messages périmés.

Cette correction explique l’échec, elle ne débloque pas YouTube. Aucun
téléchargement réel ni traitement IA supplémentaire n’a été lancé pendant
l’investigation. Aucun texte utilisateur n’a été modifié. Pas de déploiement.

## Qualification réseau restante

La recette active contient WARP_HTTP_PROXY et conserve l’image egress rétablie
le 27 septembre. La passation administrateur de ce jour attestait HTTPS YouTube
200 via WARP, sans parcours vidéo complet. Les logs egress consultés aujourd’hui
sont vides : le passage effectif des deux requêtes en échec par WARP n’est donc
pas attesté. Ne pas conclure que WARP est hors service ou que son IP est bloquée.

### Prompt pour l’administrateur

Investiguer les deux opérations ci-dessus sans modifier les protections ni
relancer en boucle. Vérifier le trajet du profil réel tarjama-download-v1 vers
egress puis WARP, la disponibilité du proxy, et la version/configuration
effective de yt-dlp et de son environnement JavaScript. Distinguer le refus
anti-robot de la page et le refus 403 d’un flux média. Récupérer les diagnostics
privés encore disponibles, sans publier cookies, URLs signées ou stderr brut.
S’ils ont été nettoyés après ACK, le signaler. Ne pas utiliser de cookies
personnels ni ouvrir de nouvelles destinations. Rapporter le diagnostic et
la correction proposée avant tout changement d’infrastructure.

## Vérifications

Test Go ciblé : conservation des catégories, absence de reprise automatique,
absence d’attribution à YouTube pour d’autres profils ; diagnostic borné privé.
Résultat : PASS. Compilation TypeScript et Vite : PASS.
La suite UI de récupération vérifie aussi le message de refus sur ordinateur
et les deux dimensions mobiles : 3 tests PASS (45,9 secondes), avec conservation
des retouches et disparition des messages périmés lors de la reprise.
## Comparaison avec les téléchargements réussis

Investigation complémentaire demandée par le propriétaire :

- Les preuves administrateur du 28 septembre attestent un téléchargement réussi
  (projet `10e13003f35f1fc6d1f58021db38ea6c`). Le test indépendant du 30 septembre
  atteste également préparation et transcription réussies.
- Image egress, WARP_HTTP_PROXY `172.31.250.2:40001`, LISTEN_ADDR, GOMAXPROCS
  et sortie `warp-downloads` identiques dans la recette réparée du 27 septembre,
  celle du thème du 28 septembre et celle du 1 octobre.
- La branche download de isolatedToolCommand est inchangée entre la source du
  profil qualifié `a4e92c9` et le code applicatif déployé `b7a02f6` : proxy
  loopback explicite, mêmes formats, délais et paramètres yt-dlp.
- La séquence download-video/download-audio utilise les mêmes paramètres pour
  download et restore_download. Les modifications ultérieures de regroupement
  concernent export, pas ces téléchargements.
- La copie Docker locale de l’image média qualifiée du 24 septembre existe ;
  `yt-dlp --version`, exécuté sans réseau, rapporte `2026.08.19`. Ce contrôle
  n’atteste pas l’image actuellement sélectionnée par le courtier administré.
- État réel : six services Ready, révision `d3526b5cd9653ad8` ; aucun diagnostic
  média enregistré dans cette recette active. Les logs egress sont vides.

Ces comparaisons n’identifient pas la cause racine. La sélection effective du
profil courtier, son relais, WARP et ses adresses de sortie sont administrés :
ils ne sont pas décrits intégralement par la recette applicative. Aucun accès
Docker réseau n’a été utilisé pour contourner cette frontière. Pas de nouvel
essai réel, de déploiement ou d’annulation d’un travail utilisateur.

## Message administrateur complémentaire

Diagnostiquer une régression de téléchargement sur Tarjama, révision
`d3526b5cd9653ad8`, tous les services Ready. Le téléchargement fonctionnait
le 28 septembre (preuve dans `/home/codex/.keycloak-business-admin-20260928/`)
et le parcours indépendant du 30 septembre a réussi sa préparation. Le
1 octobre, le job restore_download `5c0b132ddac10ce20714876655475c54` échoue :
opération `007d94bb7d4af486eab1d2b84a6e3b38` à 08:02:54 UTC, catégorie
youtube_bot_check ; opération `0b1d7d772339a1221024acf61295e151` à 08:04:04 UTC,
catégorie http_403. Profil `tarjama-download-v1`.

La comparaison applicative ne trouve pas de changement de commande download,
d’image egress ni de configuration WARP. Vérifier la définition ET l’image
effectives du profil, le relais loopback18080 → egress → WARP, puis le statut
WARP et les adresses de sortie. Comparer avec les opérations réussies et
examiner les diagnostics privés existants avant ACK si encore disponibles.
Le 403 peut venir du filtre CONNECT ou du flux YouTube : identifier lequel,
sans publier les URLs signées, cookies ou stderr brut. Vérifier aussi la version
effective de yt-dlp, Node et les diagnostics d’extraction JavaScript/PO token.

Si les preuves existantes sont insuffisantes, faire un seul essai borné via le
profil réel sur la source Sirat un nabi fournie (YouTube ID `YuV8IY-Bgoc`),
sans lancer transcription, correction, traduction ou export, sans modifier
les textes du projet. Préserver les protections, le thème et le routage public ;
pas de sortie directe, d’élargissement réseau, de cookies personnels ni de
reprises en boucle. Rapporter la cause démontrée, les changements nécessaires
et la qualification après correction. Ne pas appliquer un ancien déploiement.
