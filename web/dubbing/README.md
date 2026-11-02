# Doublage web : bibliothèque préparatoire, génération non activée

Source des algorithmes : `mhjd/tarjama-studio`, branche
`tts-local-experiments`, commit `3a57a42`, fichiers examinés sans fusion globale :
`tts_export.py`, `qwen_voice.py`, `qwen_sample.py`, `retime_video.py`,
`speech_mix.py`, `align_subtitles.py`, `web_subtitles.py`, pont `cmd/local-api`.
Les textes des comptes, modèles, caches et médias du Mac n'ont pas été importés.

## État exact

- Fonctionne et testé : page unique, partition S1 de relecture, édition des
  segments constitutifs, sauvegarde blur/flush, export original et SRT en bas.
- Préparé et testé sans modèle : plan de paragraphes vocaux, file PostgreSQL
  distincte avec leases/checkpoints, attente du premier export, annulation,
  rejet des résultats périmés, calcul indicatif d'estimation qui s'abstient faute
  de mesures suffisantes, algorithmes de recalage/mixage/alignement et adaptateurs
  locaux sans téléchargement automatique.
- **Pas encore opérationnel** : aucun driver raccordé au courtier pour enchaîner
  ces opérations, aucun second téléchargement doublé dans l'UI. Les essais réels Qwen,
  Whisper et la comparaison des clones sont documentés dans
  `web/review/tts-qualification-20261101/README.md` ; ils ne constituent pas
  un worker de production. La case est visible mais désactivée, et l'API
  refuse `dub=true` avant de créer des travaux. Aucun flag client ne l'active.
  Ne pas confondre cette préparation avec une fonctionnalité de doublage livrée.

## Algorithmes et contrats

`internal/studio/dubbing.go` porte les paragraphes : phrases entières, cibles
souples de 60 s source/700 caractères et pause de 1,5 s. Une longue phrase
est scindée aux limites de segments connus ; un segment de plus de 60 s ou
4 000 caractères est refusé. C'est une partition **vocale**, pas celle des captions.
Les trois voix ont été comparées sur des rendus courts ; le propriétaire a choisi
4482 par défaut. 1770 et 6318 restent les deux autres options.

`timing.py` et `speech.py` reprennent les fonctions pures des prototypes :
1,5 seconde de parole originale réellement détectée avant le français, nouvelle
introduction après au moins 3 s sans parole, voix naturelle + marges de 350/200 ms,
image et original recalés ensemble, gaps conservés à la grille d'images près.
Le niveau de fond proposé est -24 dB, à qualifier à l'écoute sur bruit/musique.
`analyze_wav` doit recevoir le VAD WebRTC mode 2 sur fenêtres 30 ms ; ce module
ne remplace pas le VAD par une simple durée de silence supposée.

`alignment.py` reprend la normalisation lexicale du prototype et les contrôles
stricts de couverture, bornes, monotonie et conservation des IDs/textes ; les
comparaisons normalisées ne réécrivent jamais le texte affiché. Réinitialisation
à chaque prise, pas de découpage temporel proportionnel au nombre de caractères.
`runtime.WhisperBaseAligner` prépare le pendant Linux/PyTorch de Whisper Base :
modèle local uniquement, têtes d'alignement multilingues, texte connu et analyse
de chaque prise. Un facteur de vitesse peut être utilisé **pour l'analyse
seulement**, comme dans le prototype. L'audio livré au spectateur ne le subit pas.
Le profil administré Whisper Base a été qualifié sur les prises réelles ; cet adaptateur Python distinct n’a pas été utilisé pour ces essais.

`media.py` prépare les pièces recalées et l'assemblage documentaire. Il évite le
`mix.wav` PCM complet du prototype en mixant directement au mux final H.264/AAC.
Les crédits CML-TTS/Kyutai/CC-BY et l'indication de synthèse sont dans les
métadonnées MP4. Le caller de confiance doit produire `subtitles.ass` avec S1
**après** l'alignement sur la voix, avant `final_mux`. Ne pas utiliser le vieux
regroupement `studio.ASS` du pont CLI et ne pas rendre les paragraphes entiers
comme des sous-titres. Cette liaison S1→caption doublée a été exercée par le script de qualification ; elle reste à raccorder au worker.

`runtime.py` prépare un adaptateur llama.cpp CPU avec actifs locaux à empreinte
SHA256 obligatoire, référence clonée connue, langue française, température 0,3,
top-p 1, top-k 50 et pénalité 1,5. Le texte passe par un fichier privé, pas dans
les arguments visibles des processus. La compatibilité exacte des options
(`-f`, `-mm`, référence et conditionnement) doit être vérifiée avec le binaire
épinglé de l'administrateur. Ce n'est pas une équivalence démontrée de MLX 4 bits.
Les 768 frames et le délai de 15 min sont des gardes candidats, pas des réglages
finaux : une prise vide/proche du plafond échoue, elle n'est jamais tronquée ou
accélérée pour tenir. Aucun chargement PyTorch Qwen non quantifié en repli.

## Ordonnancement préparé

Migration additive `007_dubbing.sql`, sans réécriture des projets. La file et
les unités sont distinctes des `jobs` existants. `ClaimDubbing` attend la réussite
de l'export original, puis prend une seule unité lourde globalement. Phases
préparées : synthèse, alignement, rendu par paragraphe puis assemblage. Le
checkpoint validé fait avancer l'unité ; un nouveau worker reprend après la
dernière unité validée. Un lease expiré ne permet pas à l'ancien worker de
publier ; version, génération et identité sont revérifiées dans la transaction.
Annuler le doublage ne change pas la disponibilité du premier MP4.

Le futur driver devra envoyer un heartbeat et annuler l'opération distante quand
ce heartbeat échoue, récupérer/vérifier les empreintes des résultats avant de
committer, et gérer les caches privés par job et leur rétention. **Ces effets
runtime ne sont pas garantis par la seule bibliothèque de file.** Le nettoyage
réel après annulation/OOM/disque plein et les délais dépassés restent à qualifier
avec le profil administré ; les tests actuels vérifient l'arrêt d'un sous-processus
possédé et les barrières de publication, pas un déploiement de ce profil.

Le calcul indicatif refuse une estimation à partir de la seule mesure TTS du
18 octobre. Il exige au moins trois observations positives par phase, de même
recette/voix/qualité, et arrondit à la minute. Le raccord SQL/driver→estimation
publique de la file et du restant n'est pas encore fait. Pour le moment, l'UI
indique explicitement l'indisponibilité du doublage plutôt qu'un faux délai.

`cooperative_threads` propose un nombre de threads entre unités sous le plafond
administré ; zéro signifie attendre faute de mémoire. Il ne modifie aucun quota
cgroup. Le seuil mémoire par défaut et le plafond éventuel de 3/4 CPU sont des
hypothèses à qualifier. Ce mécanisme n'est pas activé dans un worker de production.

## Tests et activation

`make web-dubbing-test` exécute les tests sans modèle ni API payante. Le test
média requiert FFmpeg/libass ; il est rejoué dans une image locale immuable avec
2 CPU, 512 Mio, 128 processus, réseau coupé, racine readonly, /tmp borné à 512 Mio.
Les intervalles de parole sont synthétiques dans ce test : aucune conclusion
sur la qualité de VAD, Whisper, des voix ou leur intelligibilité n'en découle.

Avant activation, provisionner le profil applicatif privé, qualifier l’image de
rendu et les limites, puis raccorder le driver et les deux téléchargements,
l’ETA et la rétention. Les références audio ont été comparées sur des extraits
courts ; le profil actuel n’utilise pas les transcriptions de référence. Ne pas activer le
bouton uniquement parce que les tests synthétiques passent.

Voir `docs/WEB_REVIEW_DUBBING_20261101.md` et
`docs/DUBBING_ADMIN_REQUEST_20261101.md`. Aucun déploiement autorisé ici.

Depuis la qualification, la proposition administrateur et le contrat candidat sont décrits dans `docs/DUBBING_BROKER_CONTRACT_DRAFT_20261101.md`. Le transport mTLS préparé et la clé idempotente de phase sont testés localement, mais ne sont pas raccordés au worker ; aucun profil applicatif ne les expose encore.

`dubbing_runner.go` prépare l’exécution d’une unité : renouvellement de bail, annulation du contexte si le bail est perdu et checkpoint accepté avant l’acquittement distant. Les tests emploient un exécuteur factice ; le driver réel, la réconciliation après acquittement raté et le nettoyage distant restent à raccorder et qualifier.
