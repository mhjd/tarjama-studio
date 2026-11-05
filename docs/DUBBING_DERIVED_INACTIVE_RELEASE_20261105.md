# Candidate inactive et retour arrière — 5 novembre 2026

**Statut : recette de changement à finaliser avec l'administrateur, non exécutable telle quelle.** La qualification privée ci-dessous est réussie ; elle n'autorise aucune migration réelle, publication ou activation. Les noms des objets et la configuration K3s effective ne sont pas connus de façon fiable dans ce dépôt : ne pas appliquer les anciennes recettes Compose/preview à l'atelier. La source de vérité pour les autres services, ressources, secrets, réseau et protections est l'état administrateur effectivement déployé.

## Résultat de qualification reçu

L'administrateur rapporte `tts-derived-complete-pod-run.yml ok=9` : `TestLiveAPIWorkerRealModelsSIGKILL` PASS en 114,83 s, marqueurs `PASS_PRIVATE_API_REAL_MODELS_WORKER_SIGKILL` et `PASS_PRIVATE_REAL_WORKER_CANCEL_AND_PIN_RETIREMENT`. Le test a utilisé l'image web dérivée, le binaire worker exact dans l'image de qualification, Qwen/Whisper/rendu et un média synthétique borné. Premier MP4 accessible avant, pendant et après ; second MP4 de 206 151 octets, SHA256 `6c4c74538a732a48e0eac324e52405c3c3b5466ad181f05f8632b484549fbe39`. SIGKILL du processus worker, expiration de bail forcée, reprise, annulation et retrait du pin ont été exercés. L'export initial utilise `LocalMedia` de qualification.

Preuves rapportées, privées et non relues ici : `/srv/vps-storage/tts-release-build-20261105/tts-derived-a25bba4e/evidence-success` et `journal/result.mp4`. L'administrateur indique avoir inventorié puis supprimé le handoff et la fixture synthétiques, les ressources temporaires et les secrets ; courtier candidat arrêté, production inchangée. Le résultat ne qualifie pas le système de fichiers de l'image worker dérivée dans ce parcours complet, Keycloak réel, une panne de nœud, ni le doublage d'une conférence longue avec voix réelle.

Le binaire exact des images, SHA256 `ee58819e2b2eff175d43fdae07d63704e9e38e71df1e864a84e9e21b6b50a1dc`, a déjà été migré deux fois sur une restauration représentative privée, sans modification des empreintes de lignes `users`, `projects`, `jobs` selon le reçu administrateur. Cette répétition ne valide pas un retour arrière des anciens binaires sur ce schéma.

## Recette inactive proposée

Inventaire lisible par machine : `web/deploy/qualification/derived/release-candidate-inactive.json`. Sa valeur `activation=false` et ses références sont des **intentions de revue**, pas des contrôles exécutoires. Candidate construite depuis `aec6a29` ; les changements ultérieurs sous backend concernent exclusivement le test de qualification `dubbing_api_worker_live_test.go`, absent du binaire de service. La correspondance doit être recontrôlée au moment du choix final.

| Rôle | Image candidate importée rapportée | Référence précédente rapportée |
| --- | --- | --- |
| Web/API | `docker.io/library/tarjama-web:dubbing-candidate-aec6a29` ; ID local `sha256:aa72ecbf6f82f889fae06b9216c5d340fc16a6ea2565ea5769d9b7964de991d4` | `preview.local/atelier/web@sha256:6c10eaae8915fb4eb56c5f892aa3d39331d304b2374c5236b9c8d5bb520acb0e` |
| Worker métier existant | `docker.io/library/tarjama-worker:dubbing-candidate-aec6a29` ; ID local `sha256:3b40127480a90c7c93a8fbc12595970d66673f81e2ec5ad55da77b811f53009e` | `preview.local/atelier/web@sha256:04ebb99ade53f09d3c11ad190707fb4bb2a1ac49d8133bc2235516d72ba5d88a` |

Les tags importés restent mutables ; l'administrateur doit les corréler aux manifestes et configurations OCI/CRI effectivement présents sur chaque nœud et retenir des références immuables utilisables par K3s. Ne pas confondre ID Docker, index OCI, manifeste et imageID CRI. Les références précédentes sont un instantané rapporté, pas une preuve qu'elles sont encore actives au moment d'une future intervention.

Pour construire la recette finale, partir d'une capture en lecture seule de l'état effectif administré, **ne remplacer que les deux images** après identification des bons conteneurs, et conserver tous les autres champs, y compris ingress, SSO, proxy, egress, ressources, montages, comptes et secrets. Le doublage doit rester indisponible : `TARJAMA_DUBBING_RELEASE_ENABLED` absent ou `0` dans l'API ; aucun worker `dubbing-worker` actif, aucune nouvelle route ou permission de production et aucun montage de courtier expérimental. L'API et le worker métier existant restent des rôles distincts. Les profils `*-test-*`, l'identité mTLS de test et l'image de qualification ne sont pas des composants de production.

Cette recette ne modifie pas Keycloak. Le correctif persistant de copie du realm `0444` est dans `web/deploy/keycloak/entrypoint.sh`, mais les images web/worker ci-dessus ne sont pas une image Keycloak ; sa présence dans une future image Keycloak et sa qualification doivent être vérifiées séparément avant toute publication de cette image.

## Ordre à préparer, jamais à exécuter sur simple lecture

1. Avant toute autorisation : relever les objets et versions réellement actifs, les digests et imageIDs par nœud, travaux en cours et ressources ; conserver un export privé des manifestes et de la configuration, sans exposer les secrets. Confirmer que les images de retour sont présentes et utilisables. Faire un diff limité et faire relire par l'administrateur.
2. Inventorier les migrations effectivement appliquées, leurs sommes et les dépendances de l'ancien code. Répéter sur une copie restaurée à jour avec les deux générations d'images ; mesurer disponibilité et verrous. Préparer une sauvegarde et une restauration vérifiées, ainsi que le traitement des écritures survenues après sauvegarde. La répétition déjà reçue est une preuve utile, pas une permission d'exécuter une migration en production.
3. Après **instruction séparée** et conditions validées, l'administrateur définit l'ordre exact de maintenance, migration et remplacement des deux rôles en gardant le doublage désactivé. Il vérifie l'image effective, `readyz`, les connexions et projets existants, la séparation des comptes, les exports et le traitement métier ordinaire ; il compare les protections réseau et SSO à l'état initial. Arrêter et enquêter sur tout écart.
4. La future activation du doublage est une décision et une qualification distinctes : contrat permanent du courtier, quotas, montage RO scellé, gestion des pins et handoffs, supervision, qualité vocale et charge longue restent à qualifier. Ne pas appliquer les paramètres du banc de test aux utilisateurs.

## Retour arrière à répéter sur copie avant toute mise en service

- Conserver une copie privée, horodatée et vérifiée des recettes effectives et des références OCI précédentes, ainsi que leur disponibilité dans le runtime. Une simple étiquette ou un `rollout undo` supposé ne démontre pas que les anciennes couches, secrets et politiques sont disponibles.
- Sur un environnement isolé, faire d'abord migrer une copie représentative avec l'image candidate, puis démarrer les **anciennes images exactes** sur ce schéma et ces états de jobs ; vérifier login, accès aux données, isolation, exports, worker et absence de traitement invalide. Aucun succès de ce test n'est actuellement documenté. Ne pas supposer qu'une migration additive est compatible en retour.
- En cas d'incident pendant une future opération autorisée : bloquer les nouvelles demandes, préserver jobs, checkpoints, pins, handoffs, journaux et éventuelles sorties, et laisser l'administrateur arrêter proprement les processus concernés. Si la compatibilité a été prouvée, restaurer les images **et paramètres effectivement sauvegardés**, sous contrôle de santé ; vérifier les parcours ci-dessus. Ne pas lancer un ancien worker contre des états qu'il ne comprend pas.
- Si le schéma est incompatible, arrêter la procédure et appliquer seulement un plan de restauration/reprise revu avec l'administrateur. Restaurer une base entière peut effacer des écritures intervenues depuis le dump ; ne jamais le faire automatiquement. Ne pas supprimer les tables de doublage, projets ou médias en guise de retour arrière.

## Limites avant release

Keycloak réel et le parcours d'inscription en HTTPS n'ont pas été testés avec cette candidate ; le précédent essai OIDC utilise un fournisseur synthétique, et le présent essai insère les sessions. L'image worker dérivée a passé des contrôles et un test métier séparés, mais pas ce parcours complet dans son environnement exact. Un rendu d'une heure avec voix synthétique ne valide ni intelligibilité, ni synchronisation d'une conférence réellement doublée, ni coût de Qwen sur une heure. Les preuves privées et les limites de qualité doivent être revues. Le montage permanent, les quotas, la récupération en panne de nœud et le retour arrière opérationnel restent à qualifier.
