# Suite de qualification : image worker et conférence longue

Aucune activation ni aucun déploiement. La candidate courte préparée dans `web/deploy/qualification/derived-worker-image/README.md` demande un lancement administrateur privé avec le courtier candidat ; ses tests locaux n'exercent pas les vrais modèles. Vérifier d'abord cette étape et conserver les reçus, notamment les vrais PID et sorties `-9` du worker.

## Ce qui bloque le long parcours existant

Le test Go actuel `TestLiveAPIWorkerRealModelsSIGKILL` exige exactement la fixture de 228 806 octets, sa SHA, une durée de 6 000 ms et un seul segment synthétique. Il lit la source et le MP4 doublé intégralement en mémoire et limite le résultat lu à 32 Mio. Modifier uniquement le nom de fichier ou la variable d'environnement ne constitue donc pas un essai long : il faut un scénario distinct à entrées bornées, génération de nombreux segments avec timestamps valides, téléchargement/contrôle des deux MP4 par flux et suivi de l'espace, des checkpoints et de la reprise.

Le rendu direct rapporté d'une conférence de 3 612,829 s et 1080p a pris 1 698,9 s et produit 511 751 461 octets, mais utilisait une voix synthétique et ne valide ni Qwen sur une heure ni l'intelligibilité. Les deux prises réelles Sirat mesurées précédemment ont demandé environ six secondes de calcul par seconde de voix ; ce ratio n'est qu'un ordre de grandeur. Avant un long Qwen, mesurer sur plusieurs unités réelles bornées avec les quotas administrés et vérifier la capacité et le plancher disque. Ne pas interpoler une durée garantie ni demander automatiquement une augmentation des limites.

## Contrat à préparer avec l'administrateur

- Source de qualification privée et autorisée, copiée sans modifier l'original ni les projets ; identifier durée exacte, cadence rationnelle, dimensions, taille et SHA. La vidéo d'environ une heure déjà signalée est une candidate ; ne pas exposer le volume atelier au pod.
- Transcription/traduction **correspondant exactement à cette source**, segments horodatés validés et sous une identité synthétique, sans secrets ou données de projet réel. À défaut, un rendu long à piste synthétique reste possible mais ne prouve pas la qualité linguistique ni la chaîne complète Qwen.
- Courtier candidat, pin lié au média de qualification, profil de rendu et handoffs qualifiés, PV RO, journal durable et PostgreSQL isolé ; réservations et plancher de l'annexe fixés avant admission. Prévoir les deux MP4, la source épinglée, l'audio et le nettoyage sans copies arbitraires ni accès SQL du courtier. Ne pas changer les protections ni déployer les profils de test en production.
- Scénario applicatif distinct : original réellement rendu et disponible avant/pendant/après le doublage, checkpoints persistants, source/VAD, Qwen/Whisper, composition, sous-titres et rendu depuis l'image worker candidate, publication version/bail, annulation et SIGKILL/reprise. Contrôler les fichiers par flux, SHA/taille, ffprobe et décodage intégral sous quota ; échantillonner début/milieu/fin et plusieurs raccords pour durée, dérive, silence, vitesse, lisibilité et son. L'écoute humaine reste nécessaire pour juger naturel et intelligibilité.

Les copies source, données textuelles horodatées, capacité de sortie et accès mTLS/PV sont administrés et ne sont pas accessibles au compte applicatif ici. Ne pas déclarer ce parcours PASS sur la seule base du rendu long à voix synthétique ou du pod court. Le présent document n'autorise pas la suppression des preuves ni ne prétend que le scénario long est déjà implémenté.
