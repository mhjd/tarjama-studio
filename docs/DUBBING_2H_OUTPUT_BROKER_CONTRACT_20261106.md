# Sortie doublée : contrat candidat et besoins administrateur

> **Borne historique remplacée dans la branche de revue** : la candidate actuelle retient 0,5× et 4 h de sortie, avec TAR 1 Gio et FLAC 768 Mio. Les valeurs 0,25×, 8 h, 4 Gio et 3 Gio ci-dessous décrivent l'ancienne proposition et ne sont pas un contrat à installer. Voir [la revue actualisée](DUBBING_RELEASE_CANDIDATE_REVIEW_20261107.md) ; profils et délais restent à qualifier.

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

Le total de 34 Gio précédemment annoncé additionnait des plafonds pathologiques de phases qui ne sont pas toutes simultanées. **Ce n'est ni une réservation demandée ni une condition préalable pour le pilote Sirat.** L'administrateur rapporte que le courtier impose déjà `min_free_bytes=10737418240` (10 Gio) et `max_reserved_bytes=21474836480` (20 Gio) ; conserver ces valeurs. Le 6 novembre, le prévol en lecture seule a relevé 33 972 686 848 octets libres sur l'annexe, soit environ 21,6 Gio au-dessus du plancher de 10 Gio. L'espace, les réservations concurrentes et les services doivent être revérifiés juste avant admission : le solde lu n'est pas une réservation.

### Budget du pilote, par phase

Source Sirat vérifiée : 315 186 658 octets, 966 segments, 8 878 mots français ; dernier segment à 3 611 274 ms. L'encodage privé antérieur de cette même source avec voix **synthétique** a produit 511 751 461 octets, soit environ 1,624 fois la source. Cette mesure est un repère, pas une garantie de taille ni de durée avec Qwen. La durée de la sortie, le FLAC, les prises et le plan réels sont inconnus avant synthèse ; ne pas les inventer. Le pilote source dure environ une heure ; le créneau opérateur de 90 minutes mentionné précédemment n'était pas une durée de vidéo ni une estimation de calcul.

| Phase | Chevauchements à considérer | Admission et preuve à relever |
| --- | --- | --- |
| Préparation / premier MP4 | source épinglée, éventuel second pin de 315 Mo, copie temporaire source et premier MP4 ; données partagées déjà présentes à ne pas compter deux fois | réserver les montants effectifs ; relever tailles, liens, scratch et free |
| Prises / assemblage TAR | checkpoints vocaux conservés, entrée TAR, réservation de sortie FLAC ; premier MP4 et pins conservés | utiliser la taille réelle des prises et du manifeste ; vérifier que TAR et FLAC restent sous les quotas du courtier |
| VAD voix | FLAC scellé et copie d'entrée VAD si le courtier en crée une ; premier MP4, pins et checkpoints | relever taille et durée réelles, reçu et ACK ; vérifier si l'espace TAR est libéré avant de le déduire |
| Rendu | FLAC scellé, copie d'entrée rendu éventuelle et réservation MP4 ; premier MP4, pins et checkpoints | calculer la réservation depuis le plan réel et une marge administrée ; plafond candidat 8 Gio, sans obligation de réserver le maximum si le profil permet une borne plus petite |

Le code ordonnance ces étapes et attend l'ACK VAD avant rendu, mais cela **ne prouve pas** que tous les octets ou réservations du courtier sont libérés immédiatement. Vérifier les reçus, ACK et compteurs de réservation réels avant de considérer qu'une phase ne chevauche plus la suivante. Si les profils ne permettent que des réservations fixes, calculer le pic de ces réservations réellement simultanées ; ne pas modifier leurs plafonds sans qualification. La somme 4 + 3 + 3 + 3 + 8 Gio représente une éventualité prudente, pas un besoin démontré du pilote. Vérifier aussi le scratch, les PVC, les pins, les checkpoints et le plancher global au-delà de `max_reserved_bytes`.

Le prévol `python3 web/deploy/qualification/long-sirat/preflight_budget.py` relit la source, vérifie taille/SHA et fournit les mesures sans modifier les données. Il ne peut ni réserver le disque, ni prédire la synthèse, ni certifier les quotas/cgroups ou le pin. Le lanceur vérifie ensuite `/delivery` toutes les deux secondes et demande l'arrêt propre à **11 Gio disponibles**, soit 1 Gio de marge au-dessus des 10 Gio ; perte d'accès au compteur déclenche également une demande d'arrêt. L'administrateur doit d'abord confirmer que `/delivery` reflète le même espace physique de l'annexe que le courtier, surveiller indépendamment l'hôte et les cgroups, et imposer l'admission atomique du courtier. La garde applicative seule ne garantit pas le plancher contre une écriture concurrente rapide, un SIGKILL, un système de fichiers différent ou un courtier qui continue après perte du pilote. En cas de déclenchement, vérifier l'annulation effective et réconcilier jobs, pins, handoffs, réservations et fichiers avant nettoyage ciblé ; conserver les preuves.

Les limites CPU/RAM restent celles des profils et du pod qualifiés ; aucun changement des protections, archives VibeProve ou production. La prochaine étape est un **seul** essai privé coordonné, après remise par l'administrateur d'un namespace/PVC et d'une identité mTLS de qualification, pin commité et profils compatibles 610a407, réserve par phase et surveillance externe. Les services candidats étaient signalés inactifs et le compte applicatif ne peut pas accéder seul à leur administration ou à la bibliothèque privée. Ne pas démarrer un service ou lancer un traitement avant ces précontrôles. Un résultat réel nécessite les deux MP4, mesures de temps/CPU/mémoire/disque, reçus, écoute et contrôle des raccords ; aucun de ces résultats n'est encore établi par ce prévol.

## Vérifications et limites

- Test Go ciblé : source 2 h allongée acceptée ; test purement mathématique au minimum 0,25× et refus en dessous ; borne 8 h et +1 échantillon sur TAR/handoff, limite 3 Gio et +1 octet sur reçu, VAD 8 h et +1 ms, cadence fractionnaire. Pas de média long créé.
- Tests Python sur manifestes : TAR 480 parties silencieuses à 8 h et refus à 8 h + 1 échantillon ; contrôles de durée/trames VAD. Tests FFmpeg courts en conteneur isolé : TAR/FIFO, archives incorrectes, interruption, reprise, quota, PCM ; contrôle de taille du rendu direct avec fichier creux ; VAD réel sur une seconde synthétique. Les premières commandes avec mauvais répertoire ou accès au montage ont échoué et ont été corrigées ; elles ne constituent pas des PASS.
- Un test Go additionnel dépendant du moteur S1 a échoué sur l'hôte faute du moteur de sous-titres dans son PATH ; il n'est pas compté comme réussi. Les tests ciblés listés ci-dessus ont été relancés séparément et passent.
- Aucun rendu ou VAD réel de 8 h, transfert de plusieurs Gio, image candidate, charge longue, concurrence, infrastructure, qualité vocale ou intégration mTLS de ces limites n'a été qualifié. Prévoir tests courts réels d'abord, puis validation longue isolée coordonnée avec l'administrateur ; mesurer le temps, la mémoire et le disque, tester bornes exactes/dépassements, SIGKILL, reprise, annulation et aucune publication partielle.
- La limite source 1 Gio, l'option d'export `low`, les conditions d'admission et l'intelligibilité restent des sujets distincts de la seule borne temporelle. Ces modifications ne constituent pas une release 2 h prête à activer.
