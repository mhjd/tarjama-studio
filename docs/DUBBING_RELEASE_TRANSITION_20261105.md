# Plan de transition de la candidate doublage — sans activation

**Actualisation finale du 5 novembre :** le parcours privé avec image web dérivée, binaire worker exact, modèles réels, deux exports, SIGKILL/reprise et annulation est rapporté PASS par l'administrateur. Les anciens paragraphes ci-dessous sont conservés comme historique et leurs réserves sur cet essai précis sont supersédées. Voir `DUBBING_DERIVED_INACTIVE_RELEASE_20261105.md` pour le reçu, la recette inactive, les limites exactes et le retour arrière à qualifier. Aucune activation ni migration réelle n'est autorisée.

Ce document prépare une revue ; aucune commande ci-dessous ne doit être exécutée sur l'atelier actif sans instruction distincte. Point de départ applicatif `6d5dc17`, suivi des commits de qualification. La recette `web/deploy/compose.dubbing-candidate.yml` est un modèle isolé, pas la recette effective de production. Les adaptations administrateur, Keycloak et réseau en vigueur doivent être reprises dans toute recette finale ; ne pas remplacer la recette active par une ancienne copie.

## Préparation et compatibilité

- Construire depuis le commit final les images web/worker immuables et relever leurs digests ainsi que leurs SBOM et dépendances. Le correctif Keycloak permanent du dépôt copie le realm puis le met en mode `0444` ; vérifier sa présence dans l'image construite. Ne pas modifier le master realm ou l'authentification.
- Relever en lecture seule les migrations déjà appliquées à la base, la version effective des images, les jobs actifs et l'état du stockage. Vérifier la capacité, la sauvegarde et surtout la restauration sur une base isolée. Ne pas appliquer de backfill à une bibliothèque réelle avant qualification du pin.
- Les migrations `007` à `017` ajoutent les structures de voix, de jobs, de checkpoints, pins, handoffs et publications ; `008` modifie une contrainte existante. La candidate n'ajoute pas ici de nouvelle migration SQL. Comparer les fichiers et sommes réellement appliqués, puis répéter les migrations manquantes sur une copie restaurée avec la commande de migration de l'image candidate ; ne pas supposer que les 17 sont absentes. Mesurer verrous et durée. Conserver les journaux et ne pas supprimer de tables ni de projets au retour arrière.
- La lecture seule de la quarantaine doit être un montage vérifié dans les pods autorisés et les inodes doivent être scellés par le courtier ; le droit de lecture seul ne prouve pas leur intégrité. Créer les répertoires persistants exigés avant le démarrage de `dubbing-worker`. Monter secrets et identités en lecture seule et prévoir leur rotation. Le courtier ne reçoit aucun accès SQL.
- Les noms de profils de qualification sont codés dans la candidate ; ne pas les présenter comme des profils permanents validés. Le profil rendu v2 et les autres profils doivent être fournis selon un contrat immuable/versionné préservant les anciens profils ou le code adapté et requalifié. Vérifier les références et attributions des voix ainsi que l'accès exclusif au courtier privé et à PostgreSQL.

## Répétition privée puis publication séparément autorisée

1. En environnement isolé : déployer les images et la base de test restaurée, toujours sans activer l'API publique ; qualifier le worker, le courtier et la publication sur médias et identités synthétiques. Exécuter aussi les cas changement de projet, perte du bail, annulation, réponse perdue, SIGKILL worker, interruption du courtier et redémarrage du nœud. Vérifier que l'original reste disponible avant le second MP4 et que les objets périmés ne sont pas servis.
2. Qualifier la source réelle privée et l'essai long suivant `DUBBING_LONG_REAL_QUALIFICATION_20261105.md`, y compris écoute et mesures ; une piste synthétique ne qualifie pas l'intelligibilité d'un doublage.
3. Avant tout déploiement effectif, préparer un ordre et un retour arrière adaptés à l'état réel : snapshot vérifié, application des seules migrations manquantes, nouvelle API et worker existant sous contrôle de santé, worker doublage séparé et désactivé au niveau API, surveillance des réconciliations, puis contrôles des projets existants. Ne poser `TARJAMA_DUBBING_RELEASE_ENABLED=1` qu'après validation des qualifications et une instruction explicite distincte. Aucune des étapes de ce plan ne constitue cette autorisation.
4. Sur incident, désactiver la création de nouvelles demandes, arrêter proprement le worker candidat après avoir conservé checkpoints, intentions, baux et diagnostics, et revenir aux images/recette précédentes uniquement après contrôle de compatibilité avec le schéma migré. Conserver les fichiers scellés et les enregistrements de nettoyage ; ne jamais supprimer ou restaurer la base entière sans procédure administrateur et validation adaptée aux écritures utilisateurs intervenues entre-temps. Vérifier les parcours existants et l'isolation après retour arrière.

## Preuves applicatives au 5 novembre

La suite backend avec PostgreSQL isolé et le rendu synthétique ont été exécutés ; le test `TestAPIWorkerCrashRecoveryAndCancellation` part de l'API, laisse le worker réclamer le job, tue son processus par SIGKILL, reprend après expiration simulée du bail, puis annule par l'API et vérifie que l'original reste réussi. Son exécuteur média/modèle est synthétique : ce test ne valide ni la commande binaire complète, ni le courtier mTLS réel. `TestDirectPublicationIntentIsDurableFencedAndInvisible` vérifie notamment version, bail, confidentialité, commit et reprise d'ACK sur courtier simulé. Le pod Sirat réel a testé le rendu direct et sa publication avec prises préexistantes ; il ne prouve pas un démarrage complet API → modèles par la commande worker finale. Ces points exigent la qualification intégrée administrateur avant de qualifier la release.

Image de test locale construite hors réseau après ajout du scénario API/SIGKILL :
`tarjama-dubbing-tests:api-crash-20261105`, ID local
`sha256:343a11d2d63f5c4a8522f877abd2785d8ce4394870bc1f34d0a7cc928cea396e`.
Commande dans un pod de qualification avec PostgreSQL isolé et
`TEST_DATABASE_URL` fourni par secret :
`/test -test.run '^(TestAPIWorkerCrashRecoveryAndCancellation|TestDubbingWorkerSIGKILLReclaimsExpiredLease|TestDirectPublicationIntentIsDurableFencedAndInvisible)$' -test.count=1 -test.v`.
Les tests créent leurs schémas isolés. Ils n'ont besoin ni de médias réels ni
de courtier ; ils ne valident donc pas le raccordement mTLS de production.


## État après essai intégré privé

L'administrateur rapporte le passage du scénario API, modèles réels, SIGKILL
et reprise jusqu'à publication sur un court extrait synthétique ; détails et
réserves dans `DUBBING_API_REAL_WORKER_POD_20261105.md`. L'annulation par API
pendant une phase en cours est également testée avec exécuteur simulé : perte
du bail détectée, unité interrompue sans checkpoint additionnel et original
conservé. La révocation et le nettoyage sur le courtier réel restent à qualifier.

Les points bloquant une release sont : (1) profils permanents, images et montages
administrés réellement raccordés, versions distinctes attestées et quotas
qualifiés ; (2) essai de la commande binaire finale et de l'export original
réel dans le parcours complet, avec annulation réelle et reprise après panne
du nœud ; (3) qualité et synchronisation perceptive des voix et raccords, et
validation d'un doublage représentatif long — le rendu 1 h à voix synthétique
ne valide pas les modèles sur une heure ; (4) inventaire et nettoyage sûrs des
pins/opérations après annulation et après suppression de projet, y compris pannes
entrecroisées ; (5) répétition de migration/retour arrière avec la recette
effective et une restauration représentative. La publication exige ensuite une
instruction distincte.

## Contrôles complémentaires du 5 novembre

Le résultat administrateur du parcours à deux MP4 réels avec modèles et SIGKILL est consigné dans `DUBBING_API_REAL_WORKER_POD_20261105.md` ; il remplace la réserve sur l'export original **simulé** pour cet essai précis, mais non la réserve sur le courtier média de production. En parallèle, un nouveau test PostgreSQL isolé `TestDubbingMigrationPreservesExistingProjectsAndExports` a construit un schéma synthétique avec migrations 001–006, ajouté un projet et un job d'export réussi, puis appliqué deux fois les migrations jusqu'à 017 : projet et état du job inchangés. Cela ne teste pas une copie réelle, les durées de verrouillage, la recette en service ou un retour arrière opérationnel.

Les tests isolés de reprise après SIGKILL, annulation pendant une unité, rejet des publications périmées et reprise du retrait après perte de réponse et suppression de projet passent. L'annulation avec courtier Qwen réel a été testée séparément ; la fermeture d'un pin avec consommateurs concurrents et la chaîne complète d'annulation avec toutes les opérations spécialisées restent à qualifier.

## Actualisation : courtier candidat et readiness

L'administrateur rapporte le passage de la chaîne complète à deux exports sur le courtier candidat `40007`, avec retrait sûr du pin et nettoyage : voir `DUBBING_API_REAL_WORKER_POD_20261105.md`. Le correctif de montage du lien dur audio doit suivre la recette finale. Cette preuve conserve les limites des médias synthétiques et du rendu `LocalMedia` en test.

Le contrôle de disponibilité applicatif vérifie désormais **toutes** les migrations embarquées au lieu d'un sous-ensemble se terminant à `007`. Un test PostgreSQL isolé vérifie qu'une migration récente manquante rend la disponibilité négative et qu'elle redevient positive lorsque le registre est complet ; les tests de migration et de publication ciblés passent. Ce contrôle compare les noms enregistrés, pas les empreintes ni la structure SQL : il ne remplace pas la revue des sommes et la répétition sur copie avant toute migration réelle. Aucune recette active n'a été changée.

## Reprise de qualification : binaire et blocages actuels

Depuis `bd8b7a6`, le binaire Go a été construit hors réseau avec `-trimpath`, en utilisant le cache et la sortie sur l'espace annexe de qualification vérifié monté. Fichier privé `web/.cache/tts-final-qualification/results/release-binary-bd8b7a6/tarjama`, SHA256 `995da3ae8c66903a66245c9e442755f8647db13e12558747eab42526cf79eb48`. L'espace est monté `noexec` : une copie temporaire de ce seul binaire a servi à tester les commandes puis a été retirée. La commande `migrate` a réussi deux fois sur PostgreSQL synthétique isolé ; la commande `dubbing-worker` a refusé de démarrer sans son opt-in explicite. Ce ne sont ni une image finale, ni une migration sur copie représentative, ni un test de traitement worker réel.

À la vérification, `/` disposait de 13 148 127 232 octets libres ; le stockage Docker est toujours `/var/lib/docker` sur `/`, et l'espace de qualification annexe de 2 Gio ne disposait que d'environ 465 Mio. Les images de base de la recette ne sont pas dans le cache. Il manque donc toujours un constructeur isolé dont le stockage de couches et l'export sont sur une annexe suffisamment dimensionnée. Aucune image finale n'a été construite ni importée.

Aucune copie restaurée représentative et autorisée n'a été trouvée dans les emplacements accessibles. Le compte applicatif ne peut pas traverser la livraison privée `/var/lib/vps-tts/test-qualification/delivery` ; le véritable binaire ne peut donc pas être qualifié localement avec ce montage RO et le courtier sans le pod isolé administrateur. Les besoins précis restent ceux de `DUBBING_RELEASE_SINGLE_HANDOFF_20261105.md` ; aucune modification de permissions n'est demandée sur la bibliothèque réelle.

Avant tout test Qwen long, les seules mesures réelles disponibles sur Sirat sont environ 213,44 s pour 35,28 s de voix et 156,29 s pour 25,36 s, hors rendus complets ; elles suggèrent environ six fois la durée vocale pour ces deux prises, sans garantie ni extrapolation de coût financier, et ne mesurent pas le doublage entier. Les modèles, l'alignement, le rendu, les quotas et l'impact doivent être mesurés séparément sur plusieurs extraits bornés avant toute extrapolation. Aucun appel IA payant ni génération vocale longue n'a été lancé lors de cette reprise.

### Répétition représentative administrateur

L'administrateur rapporte un `pg_dump` cohérent de la base active restauré dans un PostgreSQL jetable : le binaire du commit `bd8b7a6`, SHA256 `995da3ae8c66903a66245c9e442755f8647db13e12558747eab42526cf79eb48`, a exécuté `migrate` deux fois avec succès ; les empreintes des lignes `users`, `projects` et `jobs` étaient inchangées. Dump privé de 4,3 Mo et rapport conservés par l'administrateur, conteneur supprimé, base active inchangée. Le rapport privé est inaccessible à l'agent applicatif : résultat transmis, non revérifié ici. Ceci qualifie la répétition sur cette copie et ce binaire, pas l'image finale ni le déploiement ou le retour arrière opérationnel.

### Réconciliation VAD après annulation

La réconciliation des ACK VAD ne traite plus les checkpoints d'un job annulé, expiré ou périmé comme des travaux actifs : un cache local manquant dans ce cas ne bloque plus tous les travaux suivants. Les données distantes ne sont pas acquittées aveuglément ; leur nettoyage et la conservation des diagnostics nécessitent toujours la procédure dédiée. Tests PostgreSQL isolés et courtier simulé : checkpoint actif manquant non acquitté, échec VAD non acquitté avant diagnostic, et checkpoint annulé non bloquant et non acquitté. Cette correction postérieure à `bd8b7a6` doit être incluse dans les futures images et qualifiée ; le binaire déjà répété n'en contient pas le code.

### Qualification du binaire worker réel

L'administrateur rapporte le passage de la vraie commande `dubbing-worker` avec API, modèles réels, SIGKILL/reprise, second MP4 et annulation pendant synthèse suivie de la retraite du pin ; preuve et limites dans `DUBBING_REAL_COMMAND_POD_20261105.md`. Cela lève la réserve sur la commande pour le binaire et le scénario de qualification précis, mais non sur l'image finale de release ou une panne du nœud.

La candidate applicative postérieure exige désormais un HTTP 200 terminal avant de considérer comme achevées les annulations et suppressions des handoffs audio et vidéo. Une réponse 202 conserve l'intention et évite un ACK prématuré ; tests sur PostgreSQL isolé et courtier simulé. Cette correction n'est pas présente dans le binaire `787ef53` de l'essai administrateur et doit être incluse et requalifiée dans l'image finale. Les anciens objets d'export restent conservés selon la politique de rétention.
