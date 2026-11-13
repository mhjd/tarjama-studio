# Reprise privée de l'assemblage182 après fenêtre AAC — 13 novembre

Cette candidate ajoute une commande Go et la migration027, sans toucher au profil Python administré. Elle ne démarre aucun worker ni modèle et n'ACK jamais l'ancien remote. Les anciens chemins de reprise voix refusent l'assemblage et changeraient la mauvaise identité : ils ne conviennent pas ici.

Incident rapporté : job privé `955d0ec1fa2ba59703cd6d166046e6af`, namespace `tts-long-13806e73`, 91 paires voix/alignement **182 unités** conservées. Source 3 612 829 ms, SHA256 `81eb39de20e5bd422be10f984a70e620f6b59fa12a65191c8243f9f35b8d54fa`; fenêtre échouée remote `9d3e47e52956575ddca385348cb92767`, start_sample172296000/window_samples1119792. Les63 VAD précédents sont acquis. Pin `5135f0a4287ac971be46056fb51c0055` confirmé committed DB/GET mTLS, SHA/taille inchangés selon reçu administrateur `source-pin-after-tail-failure-20261113.json`.

Correctif runner administrateur : seulement32 échantillons manquants (0,667 ms). Profil réparé par padding terminal AAC strict <=1 ms/EOS; essai réel indépendant PASS en12,483 s, exactement1 119 792 échantillons, FLAC591099 octets. SHA du runner installé/qualifié communiqué : `6109bfda5b080ff2bdc3d79eabbc18c34669c535f1499cd9a66f643cb49785a3`. **L'application n'assouplit aucun contrôle d'échantillons**, n'édite pas ce runner et ne reproduit pas cet essai réel.

## Mécanisme candidat

- Audit sous transaction sérialisable et verrou de claim : copie isolée (un utilisateur/projet/job ordinaire/job doublage), original succeeded, même propriétaire/projet/version/génération/source/plan, job failed sans lease ni attente/annulation média/publication.
- Les182 checkpoints doivent être acquittés et leurs fichiers/alignements vérifiés avec les clés historiques et leurs anciens pins authentifiés. Leur identité d'assemblage demeure strictement identique.
- **Le même pin committed est obligatoire**, confirmé par GET mTLS. Un pin retired est refusé : le repin changerait les clés des caches et n'est pas improvisé par cette commande.
- Audit des fenêtres source acquises : probe FPS2 s et63 fenêtres VAD, définitions/paramètres exacts, ACK, fichiers source/info et leurs empreintes. Audit des VAD source acquis : clés, rôle, durées, empreintes et fichiers régions. Aucune écriture de ces lignes/fichiers. Les VAD peuvent partager une clé si l'audio d'entrée est identique; la couverture attendue reste celle des63 fenêtres.
- L'ancien remote doit encore être failed, sans sortie ni ACK. GET diagnostics borné et comparaison SHA256 avec **l'empreinte du diagnostic revu fournie par l'administrateur**; aucun contenu n'est imprimé ou recopié dans la DB. Le SHA du profil corrigé est une attestation administrateur enregistrée, pas une attestation d'image prétendument fournie par l'API.
- Migration027 `dubbing_assembly_window_recoveries` : une tentative explicite par job, conservant ancien key/remote, nouvelle key, pin/manifeste/source, token, empreintes du diagnostic/profil revu et des caches. Requeue transactionnelle, sans modifier l'ancien échec. Même token/identités sur job queued sans lease : rejeu idempotent après commit/réponse perdue; autre token ou état running/cancelled/succeeded refusé.
- L'adaptateur source consulte cette ligne : **seule la fenêtre échouée** reçoit `source-retry-SHA256(...)`. Les clés des63 fenêtres, des VAD et du parent assemble restent inchangées. Le worker ne réclame donc aucune synthèse ou aucun alignement : à182 il reste uniquement assemble. Le dernier VAD puis les phases TAR/voix/VAD/S1/rendu restent soumis aux réservations et gardes déjà administrées.

## Préparation administrateur, aucun lancement effectué ici

1. Garder contrôleur/worker arrêtés, pas de reconciliation/retire avant la reprise. Conserver un dump182 et les empreintes de DB/caches/ancien diagnostic/journaux. Le correctif runner6109 doit rester qualifié et actif sur le seul courtier privé.
2. Construire le remplacement privé depuis le nouveau binaire candidat (reçu livré à côté), mêmes PVC/Secrets/identités. Le nouveau worker est nécessaire : l'ancien806e73d ne connaît pas la tentative ciblée et réutiliserait le remote failed.
3. Exécuter **le migrateur applicatif natif** `tarjama migrate` sur cette seule copie pour ajouter027, sans SQL manuelle. Il ne requeue pas le job. Confirmer182 unités/caches inchangés et une table027 vide. Ne pas utiliser le helper142, borné à son préfixe court.
4. Nouvelle intention privée : token32hex distinct des anciennes reprises, empreinte SHA256 du corps exact retourné par GET `/v1/jobs/9d3e47e52956575ddca385348cb92767/diagnostics`, SHA du runner corrigé6109 ci-dessus. Les identifiants historiques ne sont pas remplacés. L'intention peut être un Secret séparé immutable; ne pas écraser `context142-intent`.
5. Dans le conteneur privé, avec les mêmes variables `APP_MODE=test`, `QUALIFICATION_NAMESPACE=tts-long-13806e73`, DB/mTLS/runtime déjà montées, appeler la commande suivante en lisant les valeurs depuis les fichiers privés, sans les journaliser :

```sh
/usr/local/bin/tarjama dubbing-assembly-window-recovery-qualification \
  --confirmed-private-copy --reviewed-window-sample-count \
  955d0ec1fa2ba59703cd6d166046e6af "$RECOVERY_TOKEN" \
  /journal/checkpoints /journal/source /journal/vad \
  "$DIAGNOSTIC_SHA256" \
  6109bfda5b080ff2bdc3d79eabbc18c34669c535f1499cd9a66f643cb49785a3
```

La commande utilise uniquement GET pin/job/diagnostics, puis la transaction locale. Elle ne fait ni POST broker, ni ACK, ni appel Qwen, ni FFmpeg. Vérifier queued/182, une ligne027 liée au remote connu et tous les anciens hashes/ACK inchangés. Rejouer la même préparation avant claim doit confirmer l'état sans autre ligne. Ne pas relancer un token différent si elle a déjà commis.

6. Avant le worker : adapter dans la copie root-owned de qualification **les identités du nouveau binaire/image et l'inventaire de migration à027**, puis rendre un nouveau ConfigMap immutable et vérifier sa correspondance au pod recréé. Les helpers26 et leurs anciens hashes ne constituent pas une qualification de27. Conserver préfixe144/182, appels et échéances du ledger; pas de reset silencieux. Le reçu d'approbation rendu lié au config ID de l'ancien worker doit être renouvelé pour la nouvelle image, avec les mêmes182 étapes, source et réservations.
7. Seulement après revue administrateur : une invocation `tarjama dubbing-worker --qualification-one-unit` ou continuation autonome contrôlée. Attendu : source/FPS et63 VAD réutilisés, un seul nouveau source-window pour la fin corrigée, dernier VAD, puis export. Ancien diagnostic9d3e toujours sans ACK, original inchangé. Aucun essai réel effectué par cet agent. Si le créneau16:55/pod17:45 n'est plus suffisant, préserver l'état et qualifier explicitement une nouvelle fenêtre sans effacer les budgets.

## Tests ciblés

PostgreSQL jetable en tmpfs, courtier HTTP simulé, aucune donnée utilisateur : tests positifs/rejeu du commit, refus d'un second token, claim assemble sans changement de clé parent, conservation byte-for-byte des lignes182/source/VAD/original/ancienne opération. Les63 extractions **et VAD** acquis sont relus sans nouveau travail distant; seule l'extraction finale est simulée, avec réponse POST perdue503 puis rejeu idempotent du même remote, ACK seulement de sa nouvelle sortie.

Cas de refus : annulation, version différente, pin DB retired, reçu mTLS retired, ancien remote déjà ACK, diagnostic différent, altération d'un fichier voix/source/VAD. Régressions ciblées de l'adaptateur source, du découpage source et des fences du store adaptatif. Aucun test UI ni synthèse réelle. Banc neuf exécutable `/mnt/tarjama-context-recovery/codex` uniquement; ancien `/mnt/tarjama-context-tests` inutilisé. Le fichier préexistant `prepare_exit1_admin.py` reste intact et hors commit.
