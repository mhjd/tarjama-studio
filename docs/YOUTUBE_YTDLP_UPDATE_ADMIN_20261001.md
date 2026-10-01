# Qualification yt-dlp à jour — candidate sans activation

Le propriétaire demande de mettre yt-dlp à jour pour comparer le blocage YouTube.
La dernière stable officielle reste 2026.08.19, déjà installée. La dernière
nightly disponible au contrôle est 2026.09.27.232945. Son changelog inclut
« Use Safari UA for web_embedded client » ; cela ne prouve pas une réparation.

Sources vérifiées :
- https://github.com/yt-dlp/yt-dlp/releases/tag/2026.08.19
- https://github.com/yt-dlp/yt-dlp-nightly-builds/releases/tag/2026.09.27.232945

## Artefact préparé

- Dockerfile versionné : `web/deploy/Dockerfile.ytdlp-candidate`.
- Base locale : `tarjama-media:http-observer-20261001`, Docker ID
  `sha256:a934d36ecb3239635c4f490e38edcff495f365469da6ea00d2154732da391479`.
- Tag candidate : `tarjama-media:ytdlp-nightly-20261001`.
- Docker ID : `sha256:b4351ef96ffcdfd3a20f5efda2506c76e313aa6ced72d3a020e0a360fc834d31`.
- Référence importée :
  `preview.local/atelier/media@sha256:d17bde8575a85f230f49bb5e8cead6b4156fc4a17bc6adecfead0c8f5465b1b6`.
- Archive officielle vérifiée par SHA256 :
  `895f2e80f60a9e54ca8ee40328c0e788794481444bd17698521cfafc4b318afc`.
- Version exécutée : 2026.09.27.232945 ; dépendance EJS 0.8.0.
- Taille Docker : 1231714833 octets ; disque après import : 85 %, environ16G libres.

La candidate dérive de l'observateur HTTP déjà revu par l'administrateur.
Seule l'installation yt-dlp et ses dépendances requises changent. Aucun nouveau
client explicite, cookie, proxy, domaine, format, retry ou argument ajouté.
Les changements de comportement internes de la nightly sont précisément l'objet
du test. L'image active et les profils normalisation/export restent inchangés.
Le Dockerfile dépend de la base locale exacte indiquée : vérifier son ID avant
reconstruction. L'application n'est pas redéployée.

## Vérifications réalisées et limites

Build et pip check PASS. Trois tests de l'observateur embarqués PASS (0,702s),
réseau absent, rootfs read-only, capabilities retirées et NNP. Ils vérifient la
redirection, le corps intact, le refus CONNECT et le signal player filtré avec
cette version. Ce sont des contrôles synthétiques, pas un téléchargement réel.
Preuves : `web/.cache/ytdlp-nightly-20261001/`.

La dernière qualification réelle reste celle de HTTP_OBSERVER_RESULT.md :
redirections YouTube302 vers Google/sorry, suivi de CONNECT403 local. Le déclencheur
anti-robot reste inconnu. Aucun succès réel revendiqué pour cette candidate.

## Essai administrateur demandé

Lire aussi `docs/YOUTUBE_HTTP_OBSERVER_ADMIN_20261001.md` pour les champs filtrés.
Revoir la dérivation et la compatibilité avec le profil, puis :

1. Conserver la configuration qualifiée et vérifier les images disponibles.
   Suspendre l'admission, attendre active=0, remplacer temporairement seulement
   l'image download selon la procédure administrée. Conserver protections et WARP.
2. Faire UNE opération hors jobs métier, track=video, source YuV8IY-Bgoc,
   mêmes paramètres que l'essai091d4edeeda2cf61b6b1b3afc0de950f. Pas d'audio seul,
   d'IA, d'export, de texte ou de retry supplémentaire.
3. Conserver diagnostics filtrés et capture privée AVANT ACK. Rapporter statut,
   redirections, CONNECT, player, durée et taille éventuelle. Si succès, vérifier
   hors réseau la présence vidéo/audio, durée et décodage début/milieu/fin.
4. Après copie et ACK, restaurer exactement la configuration précédente, avec
   active=0 avant redémarrage. Ne pas activer durablement la nightly sur un seul
   succès. Aucun domaine supplémentaire, cookie personnel ou sortie directe.

Le téléchargement réel ne peut pas être exécuté par codex avec les capacités
enregistrées actuelles : le remplacement du profil download et la collecte des
diagnostics privés passent par l'administrateur. L'import de l'image n'active rien.

## Prompt prêt à transmettre

Lis `/home/codex/projects/tarjama-studio/docs/YOUTUBE_YTDLP_UPDATE_ADMIN_20261001.md`.
Le propriétaire demande un essai avec yt-dlp à jour. La dernière stable est déjà
installée ; la nightly2026.09.27.232945 est construite, testée hors réseau et importée.
Revois la candidate puis réalise l'essai vidéo unique décrit, avec les protections
actuelles et les mêmes paramètres. Préserve les diagnostics avant ACK, rapporte
le résultat et restaure le profil qualifié. Ne relance aucun traitement IA ni
export utilisateur ; ne change aucun domaine ou cookie.

## Résultat réel reçu — 1 octobre, après qualification administrateur

Passation : `/home/codex/.tarjama-youtube-admin-20261001/YTDLP_UPDATE_RESULT.md`.
Opération `fc78ae538c303afb030da0c6697203c6` réussie en12s :
124599227 octets, AV1 1920x1080, 3612,817542s, empreinte et trois fenêtres de
décodage vérifiées. Capture : tunnels CONNECT200 vers YouTube et Googlevideo,
aucun CONNECT403 observé. Pas de diagnostic HTTP/player structuré en cas de
succès : ne pas affirmer l'absence de toute redirection HTTP.

L'absence d'audio dans track=video est attendue : `IsolatedMedia.Process`
télécharge séparément video puis audio et utilise `tarjama-mux-v1`, avant probe
et normalisation. L'essai n'a pas vérifié ces opérations complémentaires.
Le profil précédent est restauré ; la candidate reste non active.
Le succès n'établit pas à lui seul la causalité de la mise à jour ni sa durabilité.

Prochaine qualification proposée à l'administrateur, avant activation durable :
utiliser cette image exacte pour un parcours média borné de Sirat, avec video,
audio, mux, probe et normalisation via les profils existants. Vérifier durée,
présence des deux pistes et décodage avec audio au début/milieu/fin. Conserver
preuves avant ACK ; pas de transcription, LLM, export ou modification d'un
projet existant. Restaurer le profil après qualification. Rapporter aussi les
temps distincts pour séparer téléchargement et préparation du lecteur.
Une activation persistante du seul profil download reste à coordonner avec
l'administrateur après ce résultat ; ne pas remplacer les autres profils média.

## Parcours complet tenté — échec, candidate non retenue comme réparation

Passation : `/home/codex/.tarjama-youtube-admin-20261001/FULL_MEDIA_RESULT.md`.
À10:52UTC, opération vidéo `fb3c2898e98fff47b055b650f849c2f4` : échec exit1
en6,07s, aucun média. La même nightly qui avait réussi à10:12 n'a pas reproduit
ce succès. Audio, mux, probe, normalisation et décodage n'ont donc pas été lancés.

Diagnostic : webpage/player_api200, requête Googlevideo avec réponse200, puis
nouvelle requête Googlevideo et réponse HTTP403 dont l'hôte est normalisé
other_host. Player observé other/OK. Pas de redirection ou refus CONNECT conservé
dans les anneaux bornés ; pas de capture réseau supplémentaire. Ne pas attribuer
le403 à un domaine exact, à notre filtre ou à une IP sans preuve supplémentaire.
Le motif diffère de la redirection anti-robot démontrée dans l'essai précédent.

Profil original restauré, active0/draining=false, protections et projets inchangés.
Aucun appel IA. Parcours complet NON QUALIFIÉ ; aucune activation permanente
de la candidate comme réparation. Les succès intermittents ne justifient ni une
boucle de tests ni un changement réseau. La réimportation manuelle implémentée
reste une voie indépendante du téléchargement YouTube ; son déploiement n'est
pas attesté par cette qualification administrateur.
