# Candidate privée028 — géométrie ancienne et reprise d'assemblage

## Incident et périmètre

Le 13 novembre à16:11:02 UTC, après la reprise027 et l'acquisition des fenêtres source/VAD, lots, TAR, FLAC scellé et VAD voix, le rendu privé s'arrête sur `Dimensions vidéo invalides`. Le snapshot du job conserve `width=0,height=0,duration_ms=3612829`; `directAlignedASS` transmettait directement ces dimensions à `DubbingASS`. Il ne s'agit pas d'un nouvel échec du courtier. Les182 checkpoints correspondent à91 voix et91 alignements; ils ne doivent pas être régénérés.

Copie uniquement : namespace `tts-long-13806e73`, job `955d0ec1fa2ba59703cd6d166046e6af`, schema `test_0854aafda71fef1cbda41f5ae1221908`, DB `qualification`. Pin attendu `5135f0a4287ac971be46056fb51c0055`, source315186658 octets SHA256 `81eb39de20e5bd422be10f984a70e620f6b59fa12a65191c8243f9f35b8d54fa`. L'administrateur doit confirmer de nouveau le pin committed avant préparation. Aucun runner, quota, projet utilisateur ou service public n'est modifié par cette candidate.

## Interface métadonnées indépendante

Profil administré `tarjama-source-info-v1`, même pin RO et SHA, FFprobe uniquement, 1CPU/256MiB/60s. Entrée fixe `manifest.json` : `{version:1,source:{size,sha256},source_ms}` avec durée source <=7200000. **Pas de sample_rate ni de champs de fenêtre.** Sortie unique `source-info.json` <=2048 octets, exactement six clés : `version,source_sha256,duration_ms,fps,width,height`. Version1, source identique, durée à±100ms, cadence rationnelle validée sans arrondi, dimensions paires2..1920/2..1080. Une dimension positive déjà connue et contradictoire est refusée.

La clé dédiée `info-v1-SHA256(profile/assembly_key/pin/manifestSHA)` est persistée avant POST. Le hash/taille et le JSON de sortie sont vérifiés; la preuve liée au job/propriétaire/projet/version/génération/pin/source est enregistrée dans `dubbing_source_geometry` **avant ACK**. Une réponse d'ACK perdue rejoue le reçu et ne relance pas le probe. L'erreur ACK reste temporaire (`errDubbingAckPending`), plutôt que de faire échouer le job et retirer son pin. Les diagnostics d'un probe échoué restent conservés sans ACK automatique.

Si la géométrie est déjà valide, aucun probe n'est ajouté. Sinon le renderer utilise une **copie locale** du projet complétée par cette attestation; S1/ASS, manifeste et validation transactionnelle de publication utilisent cette même vue. Le document projet, le snapshot d'entrée, version/génération, textes, voix et timestamps restent inchangés. Les contrats source-window/source-flac v1 demeurent stricts et inchangés, dont le correctif terminal AAC administré6109. Aucun cache acquitté n'est élargi ou réécrit.

## Fondation de reprise privée réutilisable

Migration028, appliquée par le migrateur natif seulement sur la copie, ajoute la preuve de géométrie et `dubbing_private_assembly_recoveries`. Cette seconde table est un journal d'intentions **TestOnly**, limité à trois tentatives explicites par job, réutilisable après des défauts applicatifs pré-rendu revus. Elle ne généralise pas des retries automatiques de broker, ne renouvelle pas un pin et ne remplace pas027.

La commande vérifie sous transaction SERIALIZABLE et verrou de claim :

- singleton synthétique, original succeeded, job failed sans lease/attente mémoire, même source/propriétaire/projet/version/génération/paragraphes;
- même pin committed en DB et reçu GET mTLS complet, aucun média ordinaire actif;
-182 prises/alignements ACK et fichiers vérifiés avec leurs clés/pins historiques;
- tous les fichiers source/info/VAD/compose présents en DB acquittés, taille/SHA et identités; régions VAD validées; manifeste TAR variable ordonné avec silences explicites, membres liés aux compose acquittés, empreinte du flux vérifiée sans archive temporaire; un FLAC scellé committed+ACK, hash lu en flux et reçu GET handoff SHA/taille/manifeste/échantillons conforme;
- aucune nouvelle opération assemble irrésolue/annulée : seuls les échecs historiques déjà couverts par027 sont exemptés. Aucun diagnostic inconnu n'est ACK;
- aucune soumission du rendu parent ni intention de publication déjà créée. Un défaut après soumission nécessite la réconciliation/publication existante, cette commande le refuse.

L'intention enregistre token, raison bornée, SHA256 d'une preuve de revue administrateur, identités et empreintes des prises, des caches, du snapshot et du job original. Seul `failed -> queued` est écrit. Même token et preuves sur queued idle rejouent le commit sans nouvelle tentative; les autres états/identités/fichiers divergents sont refusés. Les trois tentatives sont un budget dur, jamais réinitialisé par un worker.

Le chemin variable utilisé par le renderer ne remplit pas l’ancienne table `dubbing_audio_batch_checkpoints` : son absence est normale. L’audit utilise le manifeste durable du TAR lié au handoff, vérifie chaque membre contre son compose et reconstitue seulement son empreinte vers `io.Discard` (aucun nouveau fichier, upload ou job TAR). Si des lignes de l’ancien chemin existent, elles sont aussi préservées et contrôlées.

Les clés des voix, fenêtres, VAD, compose, TAR, pin et **du parent assemble** restent inchangées. Seul le répertoire des nouvelles entrées ASS/manifeste reçoit un suffixe local `-review-TOKEN`, afin de conserver un éventuel ancien artefact partiel. À182 le claim suivant est seulement `assemble`; les adaptateurs existants relisent leurs caches, sans nouveau Qwen/TAR s'ils sont valides. Les anciens journaux, erreurs inconnues, tables023/024/026/027 et anciens remotes ne sont pas modifiés.

La fondation reste volontairement limitée à ce job91 paragraphes dans cette copie reconnue; elle ne permet pas une reprise arbitraire d'un projet utilisateur. Un pin retired, une annulation utilisateur, une nouvelle erreur broker ou une quatrième tentative exigent une revue explicite, pas une nouvelle commande improvisée.

## Procédure administrateur — non exécutée ici

1. Garder contrôleur/worker fermés, préserver dump182 et empreintes DB/caches/journaux/diagnostics, original MP4 et lien FLAC. Aucun `Once`/reconciler avant requeue : un job failed ne doit pas provoquer le retrait du pin. Confirmer le pin en DB/GET, source SHA/taille et attestation de profil metadata installé.
2. Remplacer uniquement le binaire/image privé, mêmes PVC/identités et protections. Le reçu de build voisin fournit source et SHA exacts. Appliquer `tarjama migrate` sur cette seule DB clone :028 doit suivre027. Ne pas utiliser de SQL manuelle ou le helper142 ancien.
3. Relever une preuve privée de l'échec applicatif (job/version/génération, erreur,182, pin et inventaire des caches); fournir son SHA256 comme `REVIEW_SHA256`. Ce SHA est une attestation d'opérateur, pas un diagnostic broker prétendument existant. Générer un nouveau token32hex immutable, distinct des précédentes tentatives.
4. Avec les **variables et chemins déjà montés** du worker, `APP_MODE=test`, `QUALIFICATION_NAMESPACE=tts-long-13806e73`, `TARJAMA_DUBBING_WORKER_EXPLICIT=1`, `TARJAMA_DUBBING_SAFE_PIN_RETIREMENT=1`, et les chemins mTLS protégés inchangés :

```sh
tarjama dubbing-private-assembly-recovery-qualification \
  --confirmed-private-copy --operator-reviewed-pre-render-failure \
  955d0ec1fa2ba59703cd6d166046e6af \
  "$RECOVERY_TOKEN" legacy_geometry_missing "$REVIEW_SHA256" \
  --preserve-all-checkpoints
```

Le client prend les racines checkpoint/source/VAD/compose/audio-delivery depuis la configuration existante, jamais un chemin/commande fourni au broker. La préparation ne fait que GET pin et GET handoff plus audit fichiers/transaction. Aucun POST broker, modèle, ACK, retrait ou publication. Rejouer une fois la même commande avant claim confirme son idempotence. Vérifier queued/182, nouvelle ligne028, hashes182 et caches inchangés, original et FLAC toujours disponibles.

5. Adapter le manifeste/ConfigMap immutable et les contrôles de hash/image/migration à cette candidate. Garder les appels/budgets/préfixes du ledger. **Ne pas modifier silencieusement les échéances16:55/17:45 de l'ancien banc** : si nécessaire qualifier explicitement un nouveau créneau/pod, en conservant les preuves et budgets précédents.
6. Après prévol administrateur seulement : une unité native `tarjama dubbing-worker --qualification-one-unit`. Seul nouveau travail attendu si géométrie absente : probe FFprobe, puis S1/ASS et rendu direct sous quota privé1GiB. Toute nouvelle synthèse/TAR est une anomalie à arrêter. Confirmer la disponibilité du premier MP4, les deux sorties et le retrait des pins/handoffs selon les protocoles existants après publication durable.

## Preuves et limites

Treize tests ciblés PASS (dont des sous-cas négatifs), migration rejouée deux fois sur la copie synthétique, sur PostgreSQL jetable en tmpfs et broker HTTP simulé, sans média utilisateur, sans synthèse et sans migration réelle du banc privé. Ils couvrent validation stricte des six clés/empreinte/durée/FPS/dimensions, ancien schéma fenêtre inchangé, perte ACK après preuve durable et rejeu sans probe, snapshot/document inchangés, validation réelle de l'intention de publication avec géométrie locale, reprise après commit avant claim, conservation182/caches et clé parente, limite3 tentatives et refus unsafe.

Le dossier de livraison `/mnt/tarjama-context-recovery/codex/bin` contient binaire/test/rapport JSON et logs. Compilation uniquement avec caches/temp dans le banc exécutable réservé2GiB, GOPROXY=off; pas de Docker build, image/importCRI ou déploiement par cet agent. Le fichier préexistant `prepare_exit1_admin.py` demeure inchangé et exclu.

À qualifier encore par l'administrateur : profil metadata réel + nouvelle image, migration028/préparation sur la copie182, rendu/publication réels sous réserve disque et nouveau créneau si nécessaire. Aucun succès réel du rendu long après028 n'est revendiqué ici.
