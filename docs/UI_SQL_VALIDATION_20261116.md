# Validation UI et SQL du 16 novembre 2026

Source applicative figée : `2ca48ca4f35abbda2617fe6c87371a3d57259fe3`, binaire de release `58253c9676e6e585148cbfbf3260f8ff5d324f7d79a88cd167b64400f4f88223` inchangé. Le dist frais et ses quatre fichiers ont été vérifiés par SHA256 sur disque et par HTTP dans le banc privé. Aucun rebuild de l'application, image, publication, appel IA ni accès aux données publiques/R2.

## Résultats

- **107 scénarios Playwright distincts validés, zéro ignoré.** Exécution complète : 103 PASS et quatre échecs d'environnement ; rejeu ciblé des quatre : 4 PASS en 29,2 s. Aucun changement des assertions UI, ni des sources/frontend/dist. Le rapport ne présente pas la première exécution comme entièrement verte.
- Les deux tests de 1 200 segments ont d'abord subi un OOM au plafond navigateur 512 Mio. Rejeu à 736 Mio : 2 050 ms/12 layouts sur 412 px et 1 924 ms/13 layouts sur 1440 px ; aucun OOM. Le cgroup a atteint sa limite avec récupération mémoire : cela n'est pas une promesse de marge mémoire ni un test sur téléphone réel.
- Les deux tests mobile-density échouaient uniquement à `video.saveAs` : le FFmpeg 1013 disponible en cache ne supporte que VP9, alors que Playwright 1.55.1 demande VP8. Le rejeu utilise le FFmpeg 5.1.9 déjà présent dans le runtime, via un wrapper fixe ; les deux vidéos sont produites. Aucun navigateur ni dépendance système téléchargé.
- **2 tests SQL PASS**, sans skip, sur PostgreSQL 17.11 jetable. Ils vérifient migration répétée et préservation du projet/export, refus de readiness sans 028, puis rétablissement. Commit des seules assertions de tests : `036f91b7c77c5f21300e5669a3cca92ca8711792` (compte 28 et migration 028, au lieu de 17/017). Les migrations et le code de production ne changent pas.

Le fixture Go exact et le binaire de tests studio ont seuls été compilés, une fois chacun, avec Go 1.27.3, CGO désactivé, GOPROXY off, module cache existant RO ; 35,086 s, pic cgroup 847 503 360 octets, 2 CPU/1 Gio. L'exécution SQL a pris 4,048 s. Les providers du fixture sont simulés ; ses imports et exports utilisent réellement FFmpeg sur quatre secondes synthétiques. Cela ne teste pas le courtier réel, les modèles, Keycloak ou une base représentative restaurée.

## Isolation et ressources

PostgreSQL sans réseau externe ni port hôte, UID 10001, rootfs RO, caps retirées, tmpfs jetable. Navigateur et fixture partagent seulement son namespace réseau privé. Pas de clés réelles, montages identity, socket Docker ou volume d'application. Chrome for Testing 156.0.8078.4 déjà en cache et Node 22.23.4 existant ; Playwright et npm restent ceux du lockfile. Les bibliothèques hôte sont montées RO dans le navigateur seulement ; le fixture utilise ses bibliothèques normales et les scripts S1 figés de 2ca.

Budget cumulé final : navigateur 736 Mio/1,25 CPU, fixture 128 Mio/0,5 CPU, PG 160 Mio/0,25 CPU, soit **1 Gio et 2 CPU au total**. L'exécution complète utilisait 512+320+192 Mio avec le même total. Les tentatives invalides préalables (ESM du wrapper, libc partagée, stockage tmpfs insuffisant) sont conservées séparément et exclues du verdict. Le stockage synthétique final neuf sur l'annexe était borné à 64 Mio ; son maximum observé final est d'environ 1,1 Mo. Le choix tmpfs initial refusait à juste titre la réserve native de 3 Gio de l'application ; aucune garde n'a été abaissée.

Gardes mesurées par le driver : racine et annexe ≥10 Gio, loop ≥96 Mio, MemAvailable ≥3,5 Gio, délais bornés. Tous les passages ont terminé sans franchir les gardes. Les trois conteneurs propres au banc sont supprimés, sans volumes ni DB persistants. Le dist, les sources et les preuves restent conservés. Aucun service public n'a été modifié.

## Livraison et nettoyage ciblé

Reçu privé expurgé : `/mnt/tarjama-context-recovery/codex/UI_SQL_DELIVERY_20261116.json`. Rapports Playwright complet/ciblé, logs SQL/compilation, captures, traces, vidéos, hashes des exécutables et reçus de garde sont dans `ui-sql-20261116/` voisin. Les causes natives restent lisibles dans les logs privés ; le reçu ne se réduit pas à leurs hashes.

Sur demande explicite : seul le shadow npm de ce build (232 354 640 octets), ses node_modules et Node copié, et les deux exécutables fixture/tests temporaires (289 342 671 octets supplémentaires au total) ont été retirés après usages. Cache npm original, Go cache préexistant, navigateur original, outils originaux, images et archives restent intacts. Les seuls médias synthétiques neufs de ce banc (1 079 841 octets) ont été inventoriés/hashés puis retirés. Aucun fstrim effectué par l'agent ; l'administration peut trimmer les blocs déjà libres du seul loop autorisé. Les anciens reçus décrivent la présence des outils au moment des builds ; les reçus de nettoyage documentent leur retrait ultérieur.

## Deux heures et limites de release

[Proposition minimale de capacité du rendu direct](DUBBING_2H_CAPACITY_PROPOSAL_20261116.md), préparée seulement : réutiliser les futurs artefacts scellés R2 et la fixture Sirat v5 de 7 199,844 s, avec provenance technique distincte, sans nouvelle génération ni faux checkpoints. Aucun test 2 h lancé, aucun nouveau harness. Quotas, pin, raccord mesuré et fenêtre de ressources à confirmer avant admission. R2 reste une preuve fraîche 1 h ; un rendu technique 2 h ne prouverait pas seul toute la chaîne API/worker/deux MP4 de 2 h.

Limites conservées : OIDC réel, modèles réels, téléphones réels, migration sur copie représentative et campagne R2 relèvent de qualifications distinctes. Aucun doublage activé ni déploiement autorisé par cette validation.
