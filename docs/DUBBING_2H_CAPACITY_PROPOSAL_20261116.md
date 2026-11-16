# Proposition minimale de capacité 2 h — NON EXÉCUTÉE

La campagne fraîche R2 reste une conférence Sirat d'une heure, depuis URL et avec ses nouveaux textes/prises. Aucun résultat de cette campagne n'est présumé disponible ou réussi. Le test ci-dessous est distinct : capacité du rendu direct sur une source presque deux heures, pas qualification complète URL → ASR → traduction → voix de deux heures.

## Entrées et provenance

Après succès et scellement R2 seulement, conserver ses prises WAV, alignements, piste finale, plan, ASS et empreintes en lecture seule. Ne modifier aucune DB, aucun checkpoint, ID, pin, journal ou résultat R2 pour les faire passer pour ceux d'un autre projet. Réutiliser les octets audio en tant qu'entrées explicites d'un **nouveau job technique de rendu courtier**, pas en injectant de fausses lignes de synthèse/alignement dans le worker.

Source de stress déjà retenue par l'administrateur (chemin exact) :
`/srv/vps-storage/tts-release-build-20261105/sirat-repeat-7200-v5-20261107/sirat-repeat-7200.mp4`.
Reçu communiqué : 628537095 octets, SHA256 `6e4a67f8fc0be6a4b56bd40a94d1aca990644a25ab38ccf4e5bfb2ca573e18c8`, durée 7199,844 s, H.264 1920×1080/AAC. Revalider le reçu, les octets et la cadence exacte par l'administration ; ce compte n'a pas relu la fixture root. Ne pas substituer la v2 de 7200,011 s (hors borne).

## Le plus petit essai utile

Une seule soumission au profil privé courant de rendu direct, recette `tarjama-direct-stream-sync-v2` **si et seulement si installé/qualifié avec ces bornes par l'administrateur**. Utiliser le transport mTLS et la réservation déjà existants ; aucun nouveau harness ou fournisseur. Épingler la source v5 sous une nouvelle identité technique, génération 1, via le helper existant.

Reprendre le plan réel R2, puis le répéter à l'offset de raccord **mesuré dans la fixture v5**, sans supposer qu'il vaut exactement la durée de l'original. Réutiliser les prises et alignements R2, en ordre. À la fin coupée de la seconde occurrence, omettre la dernière prise entière si elle ne tient pas ; couvrir le reste par silence/vidéo originale. Ne jamais tronquer une prise, accélérer artificiellement la voix ou réclamer que les phrases omises aient été synthétisées. Recaler les timestamps de la deuxième occurrence et régénérer l'ASS avec le S1 actuel, sans réutiliser le regroupement CLI ancien. Le raccord et l'omission finale sont consignés dans un manifeste technique séparé.

Composer la piste française en **une passe audio** à partir des WAV/FLAC vérifiés R2 ; le profil TAR/FIFO existant peut recevoir deux références explicites aux mêmes octets sous des noms de membres distincts et validés. Pas de jonctions FLAC récursives, pas de nouvelle synthèse, pas d'alignement IA. Pour le strict minimum de durée seulement, une unique occurrence R2 suivie de silence est possible, mais sous-charge la seconde heure et ne doit pas être présentée comme stress représentatif ; préférer la répétition ci-dessus.

Le rendu consomme les noms fixes existants : source épinglée `/source.mp4`, entrées `manifest.json`, `voice.flac`, `subtitles.ass`, sortie FIFO `result.mp4` vers réservation physique du courtier. Manifeste version 1, clés exactes du profil : `version,source,voice,subtitles,source_ms,output_ms,fps,width,height,pieces,windows`. `source/voice/subtitles` portent chacun taille et SHA ; couverture continue des pièces et fenêtres validées. Pas de commande ou chemin libre fourni au producteur.

Prévol : source ≤7200000 ms, vitesse de chaque pièce entre 0,5 et 4, sortie ≤14400000 ms, ≤1000 pièces/fenêtres, FLAC ≤768 Mio, ASS ≤4 Mio, manifeste ≤2 Mio. Aucun changement de plafond produit. Refuser tout plan dépassant ces bornes, sans couper la voix. Ces bornes viennent de `dubbing_direct_manifest.go`, `direct_stream_profile.py` et `direct_render_candidate.py` au commit 2ca48ca.

## Ressources, admission et arrêt

Un seul job vidéo ; 2 CPU, RAM 1 Gio, pas de Qwen concurrent, aucun Groq/OpenRouter/Qwen lancé par cet essai. Utiliser les sorties déjà scellées R2 et une copie privée unique de la source épinglée ; aucune recopie MP4 complète pour la vérification. Compter physiquement les réservations simultanées (source privée, TAR si composition, FLAC conservé, inputs rendu, sortie), et libérer chaque étape uniquement après reçu durable/ACK. Le budget est la somme des **phases réellement simultanées**, pas la somme de tous les plafonds.

L'administrateur doit confirmer le quota effectif de sortie du profil avant admission. Le 1 Gio du pilote précédent n'est pas une garantie pour deux heures 1080p. Estimation à partir du R2 mesuré : rapport sortie/source et durée de sortie prévue, avec marge documentée d'au moins 25 % pour l'échantillon ; cela ne remplace jamais le quota physique ni le refus à dépassement. Si le quota courant ne couvre pas cette estimation, arrêt avant soumission et demande ciblée de dimensionnement, sans hausse silencieuse. La valeur 8 Gio historique n'est pas supposée active.

Planchers : racine ≥10 Gio, annexe ≥10 Gio **après réservation**, seuil opérationnel vidéo ≥10,75 Gio pendant traitement ; MemAvailable ≥3,5 Gio et DiskPressure False. Prévoir les inputs et réservations avant de démarrer. Une fenêtre murale de 4 h maximum pour le rendu, cohérente avec le timeout du producteur ; arrêter proprement/annuler le seul job technique si la marge est menacée, conserver le diagnostic avant ACK. Ne pas modifier une échéance existante. Pas de déploiement/publication dans l'application.

Mesurer temps mural, CPU cgroup, memory.peak/OOM, I/O et minima df avec les outils existants `sample_resources.py` et le watchdog administrateur. Le rendu réel 1 h a précédemment pris 1698,9 s sous 2 CPU/1 Gio ; l'extrapolation ~3400 s est indicative, pas une promesse pour les nouveaux textes/plans. Aucune heure de Qwen n'est nécessaire.

## Preuves et verdict limité

Conserver manifestes/empreintes R2 et techniques, pin, profil/image exacts, réservations, diagnostics, reçu de handoff, taille/SHA et ACK. Faire vérifier le MP4 en conteneur sans réseau ni secret : décodage intégral séparé des deux pistes, nombre d'images et cadence rationnelle, débuts audio/vidéo, durée attendue du plan, sous-titres début/raccord/fin, fenêtres audibles autour du raccord et fin, absence d'avertissements DTS et de troncature. Vérification par flux ou montage RO, sans recopies complètes ; nettoyage ciblé du handoff seulement après preuve conservée.

Le plus petit essai ne produit qu'un MP4 doublé technique 2 h. Il ne revalide pas un premier export de 2 h ni sa disponibilité concurrente, l'UI, la reprise complète, les quotas fournisseurs, une source >1 Gio ou la qualité linguistique indépendante de la répétition. Les deux vrais MP4 et leur disponibilité dans R2 restent une preuve **1 h**. Pour annoncer le parcours complet 2 h, un contrôle distinct du premier export et du worker/API de deux heures restera nécessaire ; ne pas fabriquer cette preuve par duplication des checkpoints.

Références existantes : `docs/DUBBING_TWO_PART_QUALIFICATION_20261107.md`, `web/dubbing/long-qualification/README.md`, contrats du courtier administrés. Aucun calcul, soumission, pin ni fichier audio de stress créé dans cette livraison.
