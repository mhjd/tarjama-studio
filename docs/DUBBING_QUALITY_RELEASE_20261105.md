# Qualité du doublage : preuves bornées et plan avant release

Code candidat figé pour les contrôles ci-dessous : `154de6c`. Cette note ne constitue pas une validation auditive ni une autorisation de publication. Les extraits sont privés, issus d'une conférence existante ; aucun appel IA distant ou nouvelle synthèse Qwen n'a été lancé pour cette revue.

## Essai existant et preuves à écouter

La campagne du 1er novembre a comparé les voix 4482, 1770 et 6318 après clonage sur le **même passage** de Sirat de 23,06 s : même texte, graine 42, température 0,3, 2 CPU, Qwen Base 1.7B Q4, Whisper Base et rendu local avec sous-titres S1. Deux autres passages de la même conférence — salutations et noms — ont été réalisés uniquement avec 4482. Le propriétaire a déjà choisi 4482 comme voix par défaut. Les mesures et réserves détaillées sont dans `web/review/tts-qualification-20261101/README.md` ; les anciens essais ne sont pas présentés comme un nouveau test indépendant ou comme preuve de généralisation.

Copies privées préparées dans `/srv/vps-storage/tts-release-build-20261105/voice-review-20261105/` :

| Fichier | Durée | SHA256 |
| --- | ---: | --- |
| `4482-dubbed.mp4` | 20,875 s | `42883e970074dbf0828079d7da9248ea6f5066428dc6e4ac63d69c288a01fc8d` |
| `1770-dubbed.mp4` | 20,084 s | `be45ed0f9deb02d0025f7a6ba054ec5d1b8501aaea87c7131012d4a20a88ccbf` |
| `6318-dubbed.mp4` | 20,250 s | `1083e59d3aef86958ad5a88e9009dd4c0889bfc62a80b57ef89ed2f9cde217f3` |
| `voix-04-16.mp4` | 12,016 s | `3a76c4a18b35918ccaa4b944fc7eac4cb3349e14660bec66e13042545cd99d9c` |
| `raccord-33-49.mp4` | 16,021 s | `3750a8f4048c9c147cb06e95ce8484390aa021e865b4b60cb5584582911d3c40` |

Les cinq fichiers ont été décodés intégralement hors réseau, avec vidéo H.264 et audio AAC. Les deux derniers sont des extraits réencodés de l'ancien rendu Sirat, lequel présentait un décalage initial d'environ 83 ms ; ils servent à examiner voix, mix et raccord, **pas** à certifier la synchronisation du rendu corrigé. Aucun des cinq ne prouve l'absence de dérive ou une qualité générale.

Mesure exploratoire identique `silencedetect` sous -55 dB pendant au moins 0,4 s sur les vidéos comparatives : les trois ont un silence de 0,260 à 1,276 s ; 4482 a aussi une plage de 19,177 à 19,683 s. L'extrait de raccord présente une plage de 6,320 à 7,810 s, correspondant environ à 39,320–40,810 s dans son parent. Une pause presque silencieuse existe dans la source à proximité (voir `DUBBING_SIRAT_REAL_20261104.md`). Ces seuils détectent un niveau de signal, pas une erreur ni une preuve d'intelligibilité ; le silence d'introduction n'a pas été attribué à une cause vérifiée.

Écoute à réaliser sur les trois comparatifs à volume identique et sans normalisation supplémentaire, puis sur les deux extraits 4482 : intelligibilité, naturel et respect de la ponctuation, noms et salutations, mots tronqués, entrée de la voix originale puis baisse de son volume, continuité et silence au raccord, sous-titres et confort de vitesse. Comparer au média source et au texte connu. Une personne compétente en français et arabe doit juger la fidélité ; aucune écoute humaine ni mesure perceptive nouvelle n'a été effectuée ici. La décision sur la qualité reste ouverte même si le choix de voix par défaut est connu.

## Coûts mesurés et plan conférence

Sur le passage comparatif, Qwen a produit respectivement 17,52 / 16,72 / 16,88 s de voix en 116 / 103 / 116 s, chargement et attente inclus : environ 6,62 / 6,16 / 6,87 s écoulées par seconde de voix. Whisper a pris 33 / 23 / 30 s. Sur deux prises 4482 distinctes, 35,28 s ont pris 213,44 s et 25,36 s ont pris 156,29 s ; l'alignement a pris 24,12 et 18,14 s. Ce sont des durées murales observées, non des temps CPU purs, et pas un tarif financier.

Le rendu vidéo séparé d'une source réelle 1080p de 3 612,829 s avec voix synthétique a pris 1 698,9 s à 2 CPU et 1 Gio ; sortie 511 751 461 octets pour 315 186 658 octets d'entrée. Il ne mesure pas la synthèse d'une heure ni une voix réelle continue. La limite testée de 8 Gio en sortie vidéo et 768 Mio pour le FLAC est un plafond, pas une estimation ni une garantie. L'annexe et les autres services partagent des ressources ; une estimation de file doit rester indicative et s'abstenir si les historiques sont insuffisants.

Avant toute conférence longue, geler un essai **distinct** sur au moins trois extraits de conférences indépendantes, dont un avec pause intra-phrase, un avec débit élevé et un avec noms/formules. Utiliser la même phrase et le même contexte pour chaque voix ; conserver un extrait non utilisé pour le réglage comme contrôle final. Limiter d'abord les sources à 30 s chacune et les sorties à 30 s de voix par essai ; maximum neuf synthèses, une seule à la fois, 2 CPU, 4 Gio pour Qwen, 15 min par opération et 60 min de campagne, arrêt sur seuil administrateur, erreur, manque d'espace ou temps dépassé. Les limites sont des bornes proposées, non une nouvelle autorisation de changer les quotas. Réserver physiquement les sorties et temporaires sur annexe, vérifier avant admission le plancher administré et au moins 10 Gio libres sur `/`, suivre CPU, RSS maximal, disque, durée réelle de voix, attente, synthèse, alignement, rendu et nettoyage séparément. Ne pas réutiliser les données de contrôle pour régler puis prétendre qu'elles sont indépendantes. Ne pas promettre qu'une heure tient sans une mesure représentative et la qualification complète des réservations.

## Tests de la candidate

Dans un conteneur isolé et PostgreSQL jetable : 251 tests backend réussis et 31 ignorés (notamment qualifications externes non activées) ; 43 tests Python du doublage réussis. Les autres paquets Go testés et `go vet ./...` passent. TypeScript et build Vite passent en lecture seule avec sortie sur l'annexe. Une première tentative Python a échoué car le conteneur n'avait pas les droits de lecture du montage ; une première tentative Vite a échoué sur son cache de configuration en lecture seule. Les journaux sont conservés dans `/srv/vps-storage/tts-release-build-20261105/full-regression-154de6c/` ; les reprises avec UID approprié et chargeur Vite adapté ont réussi.

La suite Playwright navigateur et `go test -race` n'ont pas été exécutées : aucun Chromium ni compilateur C n'est disponible dans l'environnement de test courant, et l'image `tarjama-web-tools:test` n'est pas disponible. Les 31 tests ignorés ne sont pas des réussites. La qualification réelle Qwen, SIGKILL/reprise et annulation sur 6 s a été rapportée par l'administrateur pour le binaire `787ef53` ; la correction ultérieure `154de6c` des confirmations de handoff est couverte ici par les tests simulés, pas par un nouveau test réel. L'image finale de release et son parcours sur l'infrastructure permanente restent à construire et qualifier. Pas de déploiement.
