# Passation unique : qualification de la candidate au 5 novembre

Base applicative `2eef6e1`, aucune activation publique. Ce document et les éventuels changements documentaires ultérieurs ne sont pas inclus dans ce commit. La qualification du retrait sûr avec consommateur réellement actif rapportée par l'administrateur est consignée dans `DUBBING_PIN_CANCEL_CONTRACT_20261105.md`. Les deux exports réels et la reprise en pod sur média synthétique de 6 s sont consignés dans `DUBBING_API_REAL_WORKER_POD_20261105.md` ; la qualification du rendu 1080p sur une source réelle d'une heure mais à voix synthétique est dans `DUBBING_LONG_REAL_QUALIFICATION_20261105.md`.

## Images : blocage de construction sur annexe

Le moteur Docker disponible utilise `/var/lib/docker` sur `/dev/sda1`, non l'annexe. Les images de base `node:22.23.2-bookworm-slim`, `golang:1.27.1-bookworm` et `debian:bookworm-slim` ne sont pas présentes localement. Au relevé, `/` avait 13 152 350 208 octets libres ; l'espace annexe accessible et monté `web/.cache/tts-final-qualification` n'avait qu'environ 488 Mio libres sur 2 Gio. L'autre espace audio monté ne propose que 958 Mio et ne doit servir qu'aux temporaires audio. Construire les images avec le moteur actuel écrirait sur `/` et ne respecterait pas la demande de construire sur annexe ni la marge de 10 Gio. Aucune image de release n'a été construite ou qualifiée depuis `2eef6e1`.

Besoin administrateur en un lot : un constructeur isolé dont **tout** le stockage de couches, caches, contexte et export est sur l'annexe, quota physique et plancher garantissant >10 Gio libres sur `/`, et un emplacement annexe privé suffisant pour les images et leurs preuves. Prévoir les images de base épinglées et le contexte de corpus de références requis par `web/deploy/Dockerfile` ; fournir les identifiants immuables, les commandes de construction et la disponibilité des dépendances sans assouplir les règles réseau. Ce constructeur ne doit ni réutiliser ni modifier le démon de production ou ses protections. Prévoir également la vérification des images importées dans le runtime isolé et de l'entrypoint Keycloak 0444.

## Migration sur copie : prérequis

Une recherche dans le dépôt et les dossiers de qualification accessibles n'a pas identifié de sauvegarde PostgreSQL restaurable représentative. Le test PostgreSQL isolé `TestDubbingMigrationPreservesExistingProjectsAndExports` couvre uniquement un schéma synthétique 001–006, la migration jusqu'à 017, sa répétition et la préservation d'un projet et d'un job d'export. Il ne qualifie pas la base réelle.

Besoin administrateur : une restauration privée et isolée représentative, dont l'utilisation est autorisée, sans accès au réseau public, avec identités/secrets neutralisés et stockage séparé ; indiquer le point d'accès et les opérations autorisées sans communiquer de secret dans ce document. Fournir la liste et les sommes des migrations de la copie, les moyens de comparer la cohérence avant/après, la mesure des verrous et une répétition du retour arrière adaptée à cette copie. Ne pas écrire sur la base active ni la bibliothèque utilisateur.

## Nettoyage et reprise

L'application propose un retrait sûr via `retire-safe-v1`, drapeau explicite `TARJAMA_DUBBING_SAFE_PIN_RETIREMENT=1`, désactivé par défaut. Les essais worker sur le courtier candidat et le consommateur actif fournissent des preuves distinctes ; ils ne valident pas toutes les combinaisons de pannes. Le scénario avec les deux exports réels, Qwen/Whisper et SIGKILL a réussi sur 6 s en pod de qualification ; il ne prouve ni panne du nœud ni longue conférence doublée.

Les opérations source et certains profils ont des réconciliateurs spécialisés ; ne pas déduire que l'annulation d'une seule unité prouve le nettoyage global de tous les jobs, handoffs, diagnostics et fichiers locaux. Une qualification intégrée reste nécessaire sur chaque phase, avec annulation et crash après création distante, avant/après reçu, ACK et suppression, puis inventaire des opérations et réservations. En particulier, les sorties en échec dont les diagnostics doivent être conservés ne doivent pas être acquittées aveuglément. Les contrats et limites sont dans `DUBBING_PIN_CANCEL_CONTRACT_20261105.md` et `DUBBING_API_REAL_WORKER_POD_20261105.md`.

## Scénario d'écoute court sans nouveau modèle

L'extrait de conférence réel Sirat déjà qualifié et les deux prises 4482 préexistantes permettent une première écoute sans nouvel appel IA ni Qwen. Deux extraits de revue réencodés à partir de l'ancien MP4 de 67 s, privés sur l'espace annexe de qualification, sont disponibles :

- `web/.cache/tts-final-qualification/results/voice-review-20261105/voix-04-16.mp4` : sortie 4–16 s, SHA256 `3a76c4a18b35918ccaa4b944fc7eac4cb3349e14660bec66e13042545cd99d9c` ;
- `web/.cache/tts-final-qualification/results/voice-review-20261105/raccord-33-49.mp4` : sortie 33–49 s, SHA256 `3750a8f4048c9c147cb06e95ce8484390aa021e865b4b60cb5584582911d3c40`, autour du silence et d'un raccord.

Ce sont des copies de revue, non des preuves du réglage de synchronisation corrigé : elles proviennent du rendu précédent dont la vidéo démarrait 83 ms après l'audio, et leur réencodage peut modifier les timestamps. Ne pas en déduire une synchronisation finale. À écouter avec casques et haut-parleurs : mots manquants ou prononciation, entrée et sortie de la voix française, intelligibilité, volume de l'original, silence et raccord, naturel des vitesses et concordance texte/parole. Comparer les mêmes instants à la source privée, puis examiner le MP4 corrigé dans son intégralité sur les points sélectionnés. Les mesures antérieures signalent une pause déjà presque silencieuse dans la source ; elles ne remplacent pas cette écoute. L'examen linguistique doit être effectué par une personne compétente. Aucun résultat qualitatif n'est présumé.

Pour un essai plus représentatif après cette revue, privilégier plusieurs extraits distincts et bornés, mesurer séparément synthèse, alignement et rendu et réutiliser leurs checkpoints ; demander une capacité explicite avant toute longue génération Qwen. Pas d'appel IA payant, pas de production.

## Conservation et nettoyage du MP4 livré

Le lien `/delivery/<remote_job_id>.mp4` est l'objet effectivement servi à l'utilisateur par la route privée ; après publication SQL et ACK, il est donc volontairement conservé pendant sept jours. Le retirer immédiatement rendrait le téléchargement indisponible. Le worker programme une intention `delete_requested` à l'expiration ou lorsque le job n'existe plus, puis envoie `DELETE /v1/jobs/ID/handoff` uniquement après ACK ; un échec conserve l'intention pour reprise. Le code candidat exige désormais une réponse terminale HTTP 200 pour marquer `deleted` : HTTP 202 n'est pas une preuve de suppression. Des tests PostgreSQL isolés et courtier simulé vérifient conservation après ACK, expiration, attente d'ACK, réponse 202 et rejeu. Ils ne prouvent pas l'exécution du nettoyage sur le futur service permanent ; celui-ci doit continuer à fonctionner pendant la période de rétention et le courtier doit préserver le lien au moins aussi longtemps.

Le nettoyage manuel administrateur `tts-dubbing-discard-synthetic-handoff.yml` (`ok=9`) concernait un objet de qualification, supprimé après vérification d'une copie privée ; il ne faut pas extrapoler cette action à un export utilisateur encore téléchargeable.
