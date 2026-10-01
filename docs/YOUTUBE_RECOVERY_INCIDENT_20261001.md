# Échec de récupération YouTube — 1 octobre 2026

## Constat réel

L’utilisateur signale des reprises échouant pour Sirat un nabi. Le worker
déployé rapporte, pour le job `5c0b132ddac10ce20714876655475c54`
de type `restore_download` :

- 08:02:54 UTC : opération `007d94bb7d4af486eab1d2b84a6e3b38`,
  profil `tarjama-download-v1`, catégorie `youtube_bot_check`.
- 08:04:04 UTC : opération `0b1d7d772339a1221024acf61295e151`,
  même profil, catégorie `http_403`.

La cause amont connue est un refus YouTube, pas une erreur LLM.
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
