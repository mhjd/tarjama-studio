# Sortie doublée : contrat candidat et besoins administrateur

Statut : **code candidat testé hors réseau, non construit pour release, non installé et non activé**. La source reste limitée à 7 200 000 ms (2 h). Le propriétaire accepte que la sortie soit plus longue, sans accélérer la voix ni tronquer. Ce document regroupe la demande infrastructure ; aucun plafond administré ni service réel n'a été modifié.

## Borne et comportement

`directTimeline` refuse chaque portion dont la durée de sortie dépasse quatre fois celle de la source : vitesse vidéo minimale 0,25×. Des portions contiguës couvrent la source. La somme est donc au plus 4 × 2 h = **28 800 000 ms, soit 8 h**. Cette borne est une enveloppe de sécurité, pas une durée attendue. La voix demeure à sa vitesse naturelle ; un plan qui exigerait un ralentissement inférieur à 0,25× échoue explicitement, sans sortie partielle publiée. La limite de deux heures continue à s'appliquer à la source et aux fenêtres VAD source ; elle ne doit pas être appliquée à l'audio final.

Le code Go centralise ces limites dans `web/backend/internal/studio/dubbing_limits.go`. Plan, lots, TAR, reçu audio, validation et livraison VAD, manifeste de rendu acceptent jusqu'à 28 800 000 ms ou 1 382 400 000 échantillons mono 48 kHz ; au-delà ils refusent. Les profils candidats `web/dubbing/onepass_tar_fifo_profile.py`, `onepass_fifo_variable_profile.py` et `voice_window_profile.py` suivent la même borne. Le rendu direct avait déjà une limite de 8 h.

## Demande groupée au responsable du courtier

Préparer **uniquement hors production** des images immuables et profils candidats distincts, en conservant les contrôles mTLS, FIFO, identités, empreintes, réservation préalable, baux, reprise, tombes, ACK et refus sans publication partielle. Ne pas remplacer les profils test ou actifs existants ; les noms actuellement codés en dur dans l'application doivent être reliés à des contrats explicitement versionnés ou modifiés conjointement, puis le binaire reconstruit et qualifié. Les anciens digests ne contiennent pas cette correction.

| Contrat | Nouvelle limite candidate | Conservation |
| --- | --- | --- |
| Source vidéo | 2 h ; limite applicative actuelle de 1 Gio pour certains chemins | pin immuable, identité/hash/version et accès RO |
| TAR d'entrées audio | 4 Gio ; au plus 1 000 parties, chacune au plus 60 s et 16 Mio | USTAR strict, streaming, pas d'extraction ni chemin libre |
| FLAC final mono 48 kHz | 3 Gio et 1 382 400 000 échantillons | FIFO courtier, contrôle SHA/taille/échantillons, reçu et handoff scellé |
| VAD de la voix complète | même FLAC 3 Gio ; 28 800 s, 960 000 trames de 30 ms | décodage continu, 2 Mio de sortie, refus si trop de régions |
| Entrée voix du rendu direct | 3 Gio, durée 8 h | source épinglée, plan/S1 bornés, un seul encodage vidéo |
| MP4 doublé | plafond actuel 8 Gio pour le candidat ; reste à dimensionner | flux vers réservation, validation intégrale avant publication |

Le VAD proposé dans `web/dubbing/vad_long_candidate.py` est dérivé du profil administré lisible `/opt/vps-tts-vad/vad_profile.py`, SHA256 original `2bd0dabcb4a95311e36311419047fffe7fa6249d82b2c7ae59925ed68d4ddd55` ; sa version du dépôt change les bornes à 8 h / 3 Gio. Il conserve son algorithme et sa limite de 10 000 régions. Revoir le code et la dépendance native WebRTC avant construction. La durée du profil source et les fenêtres de la vidéo source restent à 2 h. Les limites de durée, de taille de fichier et du nombre de parties/régions sont indépendantes : une durée de 8 h ne garantit pas qu'un fichier ni un plan arbitraire respecte les quotas.

Les images et les limites d'admission du courtier doivent être alignées pour TAR, VAD, rendu et handoff ; les plafonds Go ou du script ne constituent pas une réservation. Le profil actuellement qualifié pour VAD s'arrête à 2 h, les limites anciennes du transport étaient 1 Gio TAR / 768 Mio FLAC : **ne pas considérer ces anciens profils compatibles**. Fournir les nouveaux digests, contrats mTLS et reçus, et qualifier notamment délai d'upload, temps d'exécution, cgroup, rotation d'identité et redémarrage du courtier. Un simple remplacement d'image sans changement des réservations du courtier n'est pas suffisant.

## Plan de quotas à mesurer avant admission

Pour 8 h, le PCM mono s16 48 kHz représente exactement 2 764 800 000 octets, environ 2,58 Gio. Le plafond de 3 Gio FLAC donne une marge par rapport à ce PCM, mais n'est **pas une garantie universelle** de compression ni une qualification de format. La sortie doit échouer proprement si sa taille dépasse le plafond ; le TAR est limité indépendamment à 4 Gio et chaque fichier d'entrée à 16 Mio. Les tailles extrêmes, les limites de 1 000 parties et de 10 000 régions restent à tester avec des conférences représentatives.

Pour un seul job, budget conservateur si les réservations et copies coexistent : TAR 4 Gio + FLAC scellé 3 Gio + entrée VAD 3 Gio + entrée rendu 3 Gio + MP4 final 8 Gio = **21 Gio**, sans compter les pins, checkpoints, source, premier MP4, base, scratch ou marge. Le handoff par lien dur ne consomme pas une deuxième copie physique tant qu'il s'agit du même inode ; vérifier la topologie réelle. Les copies VAD et rendu peuvent éventuellement être libérées séquentiellement après preuve, mais ne pas les soustraire avant qualification. Les PV du pilote décrits dans `DUBBING_LONG_SIRAT_90MIN_20261106.md` ajoutent au maximum 4 + 4 + 2 + 1 Gio, et deux pins peuvent représenter jusqu'à 2 Gio selon la limite de source : **jusqu'à 34 Gio** avant marge et seuil d'espace libre, dans ce calcul conservateur. Ce n'est ni une réservation effective ni une garantie de capacité.

Avec le plancher historique de 30 Gio si l'administrateur le maintient, il faudrait environ 64 Gio libres avant cette réservation conservatrice, plus marge et autres travaux. Le dernier `df` observé ici montrait environ 33 Gio libres sur l'annexe : ce budget intégral ne peut pas y être admis en supposant ce plancher ; confirmer les chiffres actuels et la simultanéité réelle, puis augmenter la capacité ou établir un autre budget mesuré sans abaisser les protections. Pour plusieurs jobs, multiplier les réservations qui peuvent coexister et inclure la concurrence des autres services. Plafonner CPU, mémoire, processus, temps et espace dès l'admission ; absence de place, délai, interruption ou erreur doivent préserver les checkpoints valides et empêcher toute publication partielle.

## Vérifications et limites

- Test Go ciblé : source 2 h allongée acceptée ; test purement mathématique au minimum 0,25× et refus en dessous ; borne 8 h et +1 échantillon sur TAR/handoff, limite 3 Gio et +1 octet sur reçu, VAD 8 h et +1 ms, cadence fractionnaire. Pas de média long créé.
- Tests Python sur manifestes : TAR 480 parties silencieuses à 8 h et refus à 8 h + 1 échantillon ; contrôles de durée/trames VAD. Tests FFmpeg courts en conteneur isolé : TAR/FIFO, archives incorrectes, interruption, reprise, quota, PCM ; contrôle de taille du rendu direct avec fichier creux ; VAD réel sur une seconde synthétique. Les premières commandes avec mauvais répertoire ou accès au montage ont échoué et ont été corrigées ; elles ne constituent pas des PASS.
- Un test Go additionnel dépendant du moteur S1 a échoué sur l'hôte faute du moteur de sous-titres dans son PATH ; il n'est pas compté comme réussi. Les tests ciblés listés ci-dessus ont été relancés séparément et passent.
- Aucun rendu ou VAD réel de 8 h, transfert de plusieurs Gio, image candidate, charge longue, concurrence, infrastructure, qualité vocale ou intégration mTLS de ces limites n'a été qualifié. Prévoir tests courts réels d'abord, puis validation longue isolée coordonnée avec l'administrateur ; mesurer le temps, la mémoire et le disque, tester bornes exactes/dépassements, SIGKILL, reprise, annulation et aucune publication partielle.
- La limite source 1 Gio, l'option d'export `low`, les conditions d'admission et l'intelligibilité restent des sujets distincts de la seule borne temporelle. Ces modifications ne constituent pas une release 2 h prête à activer.
