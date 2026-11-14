# Repli audio borné — qualification privée du 14 novembre2026

## Preuves et limite du diagnostic

Reçu administrateur : `/mnt/tarjama-context-recovery/codex/YOUTUBE_VIDEO_AUDIO_FINDINGS_20261114.json`. Image précédente DockerID01f4dbf070c236718ae43abe448303417d31c87779642f4c284200c2410fc0bb, clientTV/GVS, protections inchangées.

- Vidéo réellement téléchargée en27,047s : AV1,1920×1080,3612,817542s,124599227octets, SHA256 `0a2c0a0df8ba5086defa5223b1d9cff3c733c23ddce6d522363a7e3980a6c4ba`. Métadonnées et décodage début/milieu/fin PASS selon admin; pas de décodage intégral revendiqué.
- Audio refusé en15,028s, remote `21c6154e6b7d39c3d3f038337a317a8c`, HTTP403 de la voieCDN. Liaison visitor_data attendue/utilisée concordante, jeton obtenu/appliqué, échéances déclarées futures, solution n retournée : tous ces faits sont vrais. Ils ne prouvent pas l'acceptation cryptographique parYouTube.
- Le format/codecaudio réellement refusé et la liste des alternatives de cet appel n'ont pas été conservés. Les itags251/140 des tests ci-dessous sont **des fixtures**, pas une attribution de l'échec réel.
- Les3essais initiaux sont consommés. Aucun nouvel essai réseau ni IA par l'agent. La vidéo réussie exclut un rejet systématique global, sans déterminer pourquoi ce flux audio échoue.

## Défaut de robustesse établi dans le code effectif

Inspection hors réseau de yt-dlp2026.10.23.233055 dans l'image effective : `build_format_selector` implémente `/` avec PICKFIRST. Il retourne la première sélection **non vide**, avant le téléchargement. `ba[protocol=https]/b[height<=1080][protocol=https]` signifie donc «meilleur audio s'il existe, sinon meilleur format combiné», pas «essayer le combiné après un403».

`process_info` appelle le downloader du seul format retenu. UnHTTP403 n'entraîne pas une nouvelle sélection parmi les autres formats; il remonte comme échec. Un test exécutant le vrai sélecteur et le vrai HttpFD confirme qu'une seuleURL est appelée sans la candidate, malgré une alternative disponible. Source amont épinglée correspondant à la version inspectée : [YoutubeDL.py](https://github.com/yt-dlp/yt-dlp/blob/fa9886678eb65103303c627b8e013f13f8999b41/yt_dlp/YoutubeDL.py).

La candidate corrige **cette absence de repli après403**, pas la cause distante du403. La disponibilité d'une alternative réellement utilisable pour Sirat reste à qualifier.

## Modification minimale préparée

Un module `web/backend/internal/bgutilcandidate/audio_fallback.py`, raccordé au contexte HTTP existant. Activation uniquement pour le sélecteur audio exact déjà autorisé. La vidéo ne change pas. Aucun nouveau main, harness, service, profil, extraction ou processus de téléchargement.

1. Laisser yt-dlp choisir et télécharger normalement son premier format.
2. Seulement si l'échec est un objet HTTPError403 de la voie média HTTPS googlevideo, éventuellement enveloppé dans un DownloadError typé, choisir une alternative dans les **formats déjà extraits pour cette même vidéo**. Ne jamais déclencher sur le mot403/forbidden d'un message, un refus proxy/TLS ou un autre hôte.
3. Exclure le format et l'URL déjà tentés, puis réutiliser **le même sélecteur et le même ordre de qualité yt-dlp** sur les formats restants : deuxième audio, ou combiné≤1080p si plus aucun audio admissible. Même langue déclarée; une langue inconnue n'est rapprochée que d'une autre inconnue, jamais d'un doublage d'une autre langue. Pas d'itag ou codec imposé. Le repli peut donc changer codec/débit, mais ne l'abaisse pas arbitrairement selon une table maison.
4. Exiger HTTPS, domaine média, port443, absence d'identifiantsURL, même proxyfixe/TLS/source_address. Exclure DRM et formats nécessitant une sonde. Refuser les sondes automatiques audio pour éviter des requêtes supplémentaires cachées. Aucun autre client, jeton, identité ou destination directe.
5. Retirer les partiels fixes du premier format, puis appeler le downloader natif pour cette seule alternative. Aucun troisième format, même si les deux échouent. Les retries natifs déjà configurés pour un même format restent inchangés, sous le même budget global.

La méthode de téléchargement est entourée **avant** que process_info ne transforme le premier403 en échec global; la même opération et le même compteur de téléchargement sont conservés. Pas de nouveau lancement yt-dlp ni de réextraction/token à chaque tentative. Le fichier final reste `/outputs/media`; son format réel est ensuite inspecté par les profils média existants, sans dépendre d'une extension.

## Budgets communs, nettoyage et diagnostic

**30minutes globales**, pas30minutes par format : le Go garde son contexte30minutes, sa commande/prlimit et le profil administrateur inchangés. La candidate dispose en plus d'une échéance monotone unique démarrant avant l'extraction. Vérification avant une tentative et avant/après chaque lecture; jamais de nouvelle échéance au repli. Le délai socket20s reste inchangé. UnSIGKILL externe relève toujours du nettoyage du courtier; une finalisation Python n'est pas garantie aprèsSIGKILL.

**1GiB global de corps média remis au downloader**, incluant données partielles, retries et deuxième format. Les lectures des réponses sont bornées au reliquat; une longueur connue supérieure au reliquat est refusée avant lecture. Les budgets ne sont pas remis à zéro en supprimant un partiel. Cette mesure concerne les octets de corps livrés par la coucheHTTP au downloader, pas les headers/TLS ou les échanges de métadonnées/attestation. Les quotas réseau/disque du courtier sont inchangés. Une taille exacte connue peut réussir au plafond; si la taille est inconnue et atteint le plafond, refus conservateur plutôt qu'une lecture supplémentaire pour chercherEOF. Le fichier final et chaque fichier restent aussi soumis aux limites existantes1GiB.

Nettoyage uniquement de `media`, `media.part`, `media.ytdl` dans le répertoire de sortie isolé; aucun glob ni chemin client. Dossier ouvert sans suivre de lien, seuls fichiers réguliers à un lien acceptés. Un contenu préexistant refuse l'opération. Aucun fichier de preuve hors de ce job n'est effacé. Après échec/deadline/quota : partiels retirés; après succès : seul média complet conservé. Les anciens médias et preuves sont intacts.

Le Go conserve des faits fermés dans `http.audio_attempts` (2maximum) : numéro1/2, format_id uniquement numérique≤6chiffres ou other, codec enum, audio_only/combined, issue enum. `http.audio_media_bytes` est borné à1GiB. Aucune URL/query, token, signature, texte libre ou header. Les faits GVS/JS précédents restent disponibles. En cas de repli réussi, un diagnostic filtré **category=success** est désormais conservé après vérification du fichier; le403 de la première tentative n'est pas transformé en échec global. Avant cela, le chemin Go ne conservait la trace qu'en cas d'échec.

## Tests réellement exécutés

Le banc utilise l'image précédente, UID10002, réseau interdit, lecture seule,1CPU/256MiB, temporaires bornés en tmpfs. **Le vrai YoutubeDL, son sélecteur, RequestDirector, HttpFD et ses écritures de fichiers sont exercés**; les réponsesHTTP sont des fixtures mémoire, pas des appelsYouTube. Aucun modèle ni IA.

Cas couverts :

- sélecteur seul : premier403 terminal sans repli; candidate : premier403 puis autre audio réussi;
- tous formats refusés : deux seulement, pas le troisième;
- message contenant403 ouHTTP403 sur un autre hôte : aucun repli;
- partiel premier format supprimé avant le deuxième, octets conservés dans le compteur;
- deuxième format ne récupère pas un budget neuf; taille inconnue bornée et taille connue exactement au plafond;
- deadline non réinitialisée, y compris dépassement pendant la dernière lecture; pas de succès publié après échéance;
- combiné seulement en absence d'autre audio admissible, hauteur/protocole inchangés;
- exclusion de formats qui déclencheraient des sondes cachées et des doublages YouTube d’une autre langue;
- hooks réellement raccordés au contexte d'observation et trace fermée après téléchargement natif;
- nettoyage refusant les liens et préservant un fichier témoin;
- testsGo du filtrage des tentatives/octets, catégorie de succès après premier403 et plafonds de la commande existante.

Les lignes ERROR403 des cas négatifs sont attendues; elles ne constituent pas un échec du banc. Les comptes exacts et empreintes finaux figurent au reçu après construction. Les tests ne démontrent ni validité audiovisuelle des fixtures de corpsHTTP, ni réussite audio distante, ni parcours frais de bout en bout.

## Livraison et décision administrateur

Dockerfile `web/deploy/qualification/youtube-repair/Dockerfile.audio`, dérivé uniquement de l'image privée01f4, versions yt-dlp/Node/EJS/BgUtils et actifs de sécurité conservés. Le binaire Go est remplacé pour le filtrage et la conservation du diagnostic de succès; les seuls changements Python sont le raccord HTTP et le module de repli. Pas de reconstruction du harness. Empreintes finales dans `/mnt/tarjama-context-recovery/codex/YOUTUBE_AUDIO_DELIVERY_20261114.json`.

**Aucun essai supplémentaire n'est lancé ni réputé autorisé par le budget initial.** Après revue et décision opérationnelle de l'administrateur : un seul job audio privé, clé neuve, même probe en modeproduction et mêmes protections/quotas, image immuable de cette livraison. Point d'entrée effectif `/usr/local/bin/tarjama` (le collecteur historique ENTRYPOINT reste présent mais n'est pas ce cheminproduction) :

```text
/usr/local/bin/tarjama isolated-tool download https://www.youtube.com/watch?v=YuV8IY-Bgoc audio
```

Garder le diagnostic avantACK, même si le repli réussit. Si succès : vérifier SHA/taille/piste audio/durée et décodage dans le sandbox sans réseau ni secret; puis assemblage avec la vidéo privée déjà qualifiée via le profil média existant. S'il n'existe pas d'alternative admissible ou si les deux sont refusées, arrêt, sans essayer d'autres clients/tokens/formats. Aucune campagne fraîche complète avant validation des deux pistes; la campagne échouée et les preuves précédentes restent intactes. L'agent s'arrête après livraison, sans surveillance ni déploiement public.

## Reçu final de construction

- Source Python et contrat : **cafdef6fe7bb01d89c092cfb17a41cbe6a32a716**; source du binaireGo : **74d9c9c** (les changements suivants concernent uniquement la langue du repli Python et sa documentation).
- Image privée locale : `tarjama-media:youtube-audio-fallback-20261114`, **Docker image ID `sha256:47df4efe7ef82e8043c7294cdd8183adace4903fe628546ab95316b3e62c4d8c`**. Cet ID n'est pas une référence OCI de registre; aucun importCRI/activation. USER10002:10002 et collecteur historique inchangés; le probe production doit continuer à choisir explicitement `/usr/local/bin/tarjama`.
- Binaire statique : `/mnt/tarjama-context-recovery/codex/bin/tarjama-youtube-audio`, SHA256 `ebdb32fdb01c7fa2c42e2fb095b27eb383d3325ca1a8c29da8bb8be8310dacaf`.
- SHA256 : audio_fallback.py `6b37c05d18699b2a7702e06795996f1e0f25bf507e740170625fc49e88259c54`; network_trace.py `9d841d2c62d505a5d0e6865e4fad578e94a6f66292b9f7ae39db79e088953eea`.
- **30testsPython PASS dans l'image finale en0,890s** :15cas nouveaux (vrai sélecteur/downloader/fichiers et réponses mémoire) et15régressionsHTTP/GVS/JS, dont vrai chargement Node/EJS. **7testsGo ciblés PASS en0,038s**, aucun PostgreSQL/IA. Aucune substitution des modules de l'image lors de ces tests finaux.
- Les7actifs sensibles contrôlés (main, runner, adaptateur, session_manager, generate_once, Node, protocol_trace) sont byte-for-byte ceux de la base01f4. yt-dlp2026.10.23.233055, EJS0.8.0 et dépendances conservés. Inventaire `/srv/vps-storage/tts-release-build-20261105/youtube-repair-20261114/audio-fallback/final-image-inventory.json`.
- Builds sous garde, caches/tempGo sur le banc monté réservé; GOPROXYoff. Docker classique `--pull=false --network=none`. Minimum pendant le build image : root **10938806272octets** (>10GiB), annexe **22906363904octets** (>12GiB); arrêt garde=false, sortie0. Aucun prune, nouvelle archive lourde ou suppression d'image/preuve.

La candidate est prête pour revue et **décision d'un essai audio supplémentaire**, pas qualifiée sur le CDN réel. Aucun appel réseau externe n'a été fait par l'agent dans cette itération. Les tests de transport ne sont pas des fichiers audio validés. La vidéo1080p déjà qualifiée, le refus audio et l'échec de la campagne fraîche restent des preuves distinctes préservées. `prepare_exit1_admin.py` préexistant reste exclu des commits.
