# Pilote privé Sirat long — créneau du 6 novembre 2026

État : raccordement et contrôles légers préparés, **pas de qualification longue exécutée**. Le code de cette livraison est au commit `4933b2f` sur `web-vps`, après `0eeff03`. Aucune publication ou activation du doublage n'est autorisée par ce document.

Le manifeste, l'orchestrateur, les commandes exactes, les prérequis et la procédure de reprise sont dans [web/deploy/qualification/long-sirat/README.md](../web/deploy/qualification/long-sirat/README.md). Le scénario de contrôle des deux exports est décrit dans [web/dubbing/long-qualification/README.md](../web/dubbing/long-qualification/README.md).

## Ce qui est prêt

- Pod privé à images immuables, PostgreSQL jetable persistant pour la reprise, identité et projet synthétiques, 966 segments, réseau restreint, relais mTLS candidat et montages source/pin et livraison en lecture seule. La source attendue est `137c057111f14904aba9086d91713665.mp4`, 315 186 658 octets, SHA256 `81eb39de20e5bd422be10f984a70e620f6b59fa12a65191c8243f9f35b8d54fa`, génération 1. Le reçu doit lier cette identité, ce projet et cette génération. Les textes, secrets synthétiques et preuves restent privés.
- Le précontrôle et la création ne lancent aucun traitement ; le lancement exige une fenêtre coordonnée explicite. Un journal durable, un verrou hérité et une barrière de démarrage des workers évitent de relancer silencieusement des jobs après recréation. La reprise conserve les mêmes jobs et l'échéance initiale, et refuse un projet ou des segments modifiés. Une interruption non capturable impose toujours de réconcilier les jobs et ressources distantes.
- Contrôles prévus : disponibilité du premier MP4 avant, pendant et après le doublage ; lecture par flux, SHA, métadonnées et décodage intégral des deux fichiers, puis revue humaine des sous-titres, raccords et sons. Le décodage ne prouve pas la qualité perceptive.
- L'administrateur indique que l'alias du qualificateur `preview.local/atelier/dubbing-qualifier@sha256:9e5f9068efe6ea73e71e00b32467a9e8300affccb9e731a92c12c1058d8ff98d` a été créé et vérifié dans K3s. Cette information n'a pas été revérifiée dans un pod lors de ce créneau.

## Tests réellement effectués

- 13 tests unitaires du manifeste, précontrôle, verrou et orchestration ; Kubernetes et courtier y sont simulés. 10 tests du scénario et des contrôles de flux : API simulée, SIGKILL réel du pilote suivi d'une reprise sans nouveau job, refus de délai/segments incohérents et nettoyage des décodeurs sur SIGTERM.
- PostgreSQL Docker jetable sur volume persistant : initialisation avec fixture synthétique, arrêt brutal du conteneur PostgreSQL, redémarrage et reprise ; refus d'une version ou de segments modifiés et d'une base non marquée. Le conteneur et son volume de test ont été supprimés. Ce test ne simule pas la panne du nœud ni le worker complet.
- Service média réel isolé hors réseau : export d'une vidéo synthétique d'une seconde, `LOCAL_MEDIA_TINY_EXPORT_PASS`, 18 693 octets. Ni modèle vocal ni conférence n'ont été exécutés.
- Les qualifications antérieures transmises par l'administrateur — dont le pod court avec vraie image worker, modèles, SIGKILL et reprise — restent des preuves distinctes ; elles ne valident pas ce nouveau pod long.

## Ressources et intervention administrateur

Le README du pilote est le contrat exécutable de référence : PVC source en lecture seule, livraison 8 Gio en lecture seule, stockage 4 Gio, scratch 4 Gio, journal 2 Gio, PostgreSQL 1 Gio. Il détaille les identités, secrets, images, policies, cgroups et commandes `preflight`, `create`, `run` et `recreate`. Les plafonds du pod totalisent 9,75 CPU et 4 992 Mio ; les profils Qwen/Whisper et leurs ressources restent hors pod. La somme des limites n'est pas une mesure de charge réelle.

L'administrateur doit fournir et qualifier la copie source épinglée et son reçu mTLS, le volume de source RO qui expose précisément les mêmes octets, le volume de livraison RO, les secrets et PVC privés, la disponibilité des images sur le nœud, le courtier candidat, l'espace physiquement réservé et les cgroups pertinents. Prévoir aussi un second pin possible côté worker, l'archive audio jusqu'à 1 Gio, le FLAC jusqu'à 768 Mio, les temporaires et la marge du courtier. Les tailles nominales des PVC ne prouvent pas une réservation physique. Un créneau séparé est nécessaire avant le traitement long ; tenir compte des autres services et de VibeProve.

Le service média utilisé pour le premier export copie temporairement la source dans `long-scratch` et limite entrée et premier résultat à 1 Gio. Le contrôle final lit les MP4 par flux sans nouvelle copie complète sur disque, mais peut les relire plusieurs fois. La source pin initiale ne doit pas être retirée pendant l'essai.

## Non testé et limites

- Aucun pod long réel, prévol K3s complet, reçu mTLS live, montage source/pin réel ou réservation physique n'a été exercé par cette livraison. La capacité et les permissions effectives restent à qualifier dans l'environnement privé.
- Aucune synthèse Qwen longue, aucun encodage complet Sirat, aucun test des 966 segments en doublage complet ni mesure de temps/CPU/mémoire/disque de ce parcours. La durée réelle peut dépasser les échéances ; elles ne sont pas une prévision de performance.
- Pas de qualification de qualité réelle des trois voix, de l'intelligibilité, de la synchronisation des sous-titres, des silences et des raccords sur cette conférence ; l'écoute et la vérification humaine restent nécessaires.
- Pas de panne de nœud, ni d'essai complet de reprise du nouveau pod et des modèles ; les scénarios locaux ou les preuves courtes antérieures ne démontrent pas ces cas. SIGKILL, perte de session et indisponibilité d'API ne garantissent pas une annulation distante ; inventorier et réconcilier pins, handoffs et temporaires avant nettoyage.
- Le test du premier export utilise le service média local de qualification, pas le courtier média de production. Keycloak réel, comportement de charge de production et activation publique ne sont pas qualifiés ici.

Aucune donnée de projet utilisateur ni protection de production n'a été modifiée. Aucun traitement IA, rendu long ou déploiement public n'a été lancé pendant ce créneau.
