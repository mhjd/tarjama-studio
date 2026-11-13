# Découpage Qwen : intégration privée du 11 novembre 2026

Candidate applicative `806e73d`, basée sur `5a9d8be`, sans déploiement, sans lancement Qwen par cet agent ni modification des 142 checkpoints réels. Le changement applicatif est réservé à `APP_MODE=test`. Les fichiers du banc précédent et ses diagnostics restent intacts. Les preuves administrateur ajoutées ci-dessous sont distinctes des tests applicatifs à modèles simulés.

## Ce qui est raccordé

- Le worker conserve le coordinateur de pin existant, puis utilise le compteur `tarjama-tts-qwen-vocab-v1` avant chaque sous-partie. Le compteur et la synthèse reçoivent exactement les mêmes octets, avec un LF ajouté pour compenser celui supprimé par `-f`; aucune interprétation des échappements.
- Le reçu numérique est contrôlé strictement : version 1, `prompt_positions_with_voice=wrapped_tokens+3`, contexte 1536, plafond 768 frames. Le budget d'admission est `prompt_positions_with_voice + 768 + 32 <= 1536`. Ce n'est pas une prédiction de la durée générée.
- Un refus préventif produit un motif distinct `counted_prompt_budget`. Un échec distant JSON authentifié `context_exhausted` ou `generation_limit` provoque une subdivision récursive bornée, sans couper de mot. Les deux motifs restent distincts. Les autres échecs ne sont pas convertis en dépassement de contexte.
- L'arbre durable conserve les plages d'octets exactes du texte, leur ordre, les timestamps du paragraphe source, les identifiants de sous-parties et les sorties vérifiées. Profondeur maximale 6, au plus 64 feuilles. Un mot indivisible ou une limite atteinte produit un refus, jamais une troncature.
- Les sorties WAV sont contrôlées et persistées avant ACK. Après un ACK perdu ou une interruption, les feuilles terminées sont réutilisées. Les échecs de contexte restent sans ACK, avec identité/catégorie dans la migration 026; le reconciler générique ne supprime pas leurs diagnostics.
- Assemblage PCM mono 24 kHz/16 bits dans l'ordre, sans rééchantillonnage ni nouvel encodage. Le WAV parent reprend le chemin attendu par l'alignement existant. Sa durée est limitée à 60 s : un paragraphe dépassant cette borne est refusé explicitement. Il reste à qualifier une éventuelle extension, pas à masquer ce refus.
- Les écritures de l'arbre sont protégées par bail, propriétaire/projet, version/génération, identité des paragraphes et CAS. Les unités de paragraphe déjà enregistrées restent inchangées.

## Contrat réel et limites

Profil synthèse : `tarjama-tts-qwen-4cpu-v1`. Runner qualifié fourni par l'administrateur : SHA256 `5cb8ecab6cea1e3c849868de4108629739da81693721a0d4d322d8f93c3ffea5`. Compteur qualifié : SHA256 `024f0e1eaeea4d3f3634bb1998d70983aa9407adb80ecce4189da789cde495ca`.

Le manifeste de succès réellement consommé contient `audio_seconds`, `audio_sha256`, `voice_id`, `voice_sha256`, `recipe=qwen-b11669-q4-v1`. Il n'expose ni EOS ni frames. La candidate enregistre donc `runner_guard_passed`, `frames=0` comme valeur non renseignée et le SHA configuré du runner; elle n'invente pas une observation EOS. La garantie de succès du runner est technique (sortie moteur 0, compteur présent, frames sous plafond et garde de durée), pas une preuve que tous les mots sont prononcés. L'alignement et l'écoute restent nécessaires.

Le SHA configuré lie administrativement le profil qualifié; le manifeste HTTP ne fournit pas une attestation cryptographique de l'image. Ne pas reconfigurer ce profil silencieusement.

Preuve indépendante fournie par l'administrateur : passage 71, job `9ee55a4654acf67336e6fdfc06cf6450`, échec en 186,435 s, `generation_limit`, 768 frames avec contexte 1536. Le budget initial de 205 positions passe, mais ne suffit donc pas à empêcher une limite de génération. Diagnostic conservé sans ACK. Ce compte rendu ne prétend pas avoir exécuté ou écouté les deux nouvelles sous-parties réelles.

## Preuves réelles administrateur reçues après le commit applicatif

Ces résultats sont rapportés par l'administrateur; cet agent n'a ni relancé les synthèses ni consulté directement leurs fichiers privés.

| Preuve | Résultat attesté |
| --- | --- |
| `ordinal71-parts-20261111-0` | Première sous-partie réelle : succès, 22,08 s d'audio en 84,162 s; sortie sauvegardée avant ACK. |
| `ordinal71-parts-20261111-1` | Seconde sous-partie réelle : succès, 18,96 s d'audio en 78,143 s; sortie sauvegardée avant ACK. |
| `app-context-counter-live-20261111-v2.log` | Binaire applicatif SHA `bfd2cf1d36c73f2f80061640bda1ce01467cdcce841bb005e6789879d707dbd4`, exécuté sous UID10002 contre le vrai courtier mTLS : `TestContextCounterLiveOnly` PASS, `wrapped_tokens=26`, `prompt_positions_with_voice=29`, replay cache/ACK PASS. Identité éphémère supprimée. |
| `ordinal71-assembled-alignment-20261111/status.json` | Assemblage réel administrateur PASS : WAV parent 41,04 s, PCM conservé exactement sans réencodage. Alignement Whisper Base sur texte connu : 120 mots alignés en 23,179 s. |

Les deux prises correspondent à la même source SHA256 `ca2001212645d86b97bf7ca36f65a0ca0e90a1a5d592080006a02850e0480bd5`, avec découpage textuel sans perte à une frontière proche du milieu, selon le reçu administrateur. Leur durée cumulée est 41,04 s. L'assemblage et l'alignement réels ont maintenant passé les contrôles ci-dessus, sans nouvelle synthèse. Ce n'est ni une écoute, ni une transcription ASR indépendante : les raccords audibles et l'intégralité des mots prononcés restent à vérifier.

Ces preuves qualifient séparément le **client compteur réel** et les **deux synthèses réelles administrateur**. Elles ne transforment pas `TestContextBrokerWorkerPipeline142` en essai de modèles réels : ce pipeline applicatif utilise toujours un courtier et des modèles simulés.

## État exact du raccordement runtime

Le raccordement applicatif existe dans `806e73d` : la commande `dubbing-worker` charge `LoadDubbingRuntimeCandidate`, construit `NewDubbingWorkerCandidate`, puis `newDubbingWorkerCandidateWithClient` sélectionne `adaptiveDubbingModels` lorsque `AdaptiveContext` est activé. Seule la phase synthèse utilise l'exécuteur adaptatif; l'alignement conserve l'exécuteur existant. Le coordinateur de pin enveloppe toujours l'ensemble.

Il ne reste donc pas un appel d'adaptateur à ajouter au code runtime. Restent à préparer et qualifier sur une nouvelle copie privée : image worker contenant ce commit, migrations 025/026, variables et répertoires durables indiqués plus bas, puis essai du véritable worker utilisant les sous-parties, l'assemblage et l'alignement. Les anciennes images privées ne contiennent pas automatiquement ces changements. Aucun worker réel n'a été activé avec cette option et aucun raccord public n'est autorisé par cette candidate (`APP_MODE=test` requis).

## Binaire applicatif pour image dérivée privée

Compilation terminée à 09:51 UTC, sans réseau, sur le banc exécutable réservé :

- Fichier `/mnt/tarjama-context-tests/codex/tarjama-context-worker`, mode 0755, 19 880 577 octets.
- SHA256 `77df31659d37834740824f2520adec3855e68b254ea63e7885007ca803fa0cc8`.
- Go 1.27.3, Linux amd64, `CGO_ENABLED=0`, `-trimpath`, ELF statiquement lié.
- Code backend exactement identique à `806e73d` : `git diff 806e73d --exit-code -- web/backend` PASS. Aucun code Go modifié après compilation.
- Métadonnées embarquées : `vcs.revision=3bcc398168a93a2cd6d84c3c420710e198aa7691`, `vcs.modified=true`. Cette révision ajoute seulement le rapport au commit applicatif; l'arbre comportait le complément documentaire et le script `prepare_exit1_admin.py` modifié, exclu de ce travail. Cela ne signifie pas que le backend diffère de `806e73d`.

Commande depuis `web/backend`, avec caches et temporaires sur le banc :

```sh
env CGO_ENABLED=0 TMPDIR=/mnt/tarjama-context-tests/codex/tmp \
  GOTMPDIR=/mnt/tarjama-context-tests/codex/tmp \
  GOCACHE=/mnt/tarjama-context-tests/codex/go-cache \
  GOPROXY=off GOSUMDB=off GOMAXPROCS=2 \
  /opt/vps-go/1.27.3/go/bin/go build -p 1 -trimpath \
  -o /mnt/tarjama-context-tests/codex/tarjama-context-worker ./cmd/tarjama
```

Reçu de surveillance `compile-context-worker.json` : sortie 0, aucun arrêt de garde, minimum libre racine 11 231 117 312 octets et annexe 17 042 276 352 octets; maximum de nouvelles données comptabilisées 1 012 876 815 octets, sous les 2 Gio autorisés. Aucune image construite/importée et aucun processus worker/Qwen lancé. L'administrateur prépare séparément l'image dérivée privée; cela ne constitue pas une activation.

### Reçu administrateur de l'image dérivée

Image construite et binaire vérifié dans son rootfs par l'administrateur, sans démarrage, import CRI ni déploiement :

- Référence Docker `tarjama-private-context-worker:806e73d`.
- Identifiant initialement rapporté Docker `sha256:8253f663b6805947320042df60017c880f63708d0210309649891b13b25f244c`. **Correction administrateur du 13 novembre : il s'agit de l'index OCI, pas du config ID.** Après import : référence `preview.local/atelier/dubbing-worker-context@sha256:961186a7eb01c626f7f130169524204f784f16774b65f43204bb3fe68f845c0d`, config CRI `sha256:a63cf23337a019204c16d718a8753e2988cdabf4aa1df809c462679b848337f4`; couches et config vérifiées. Le nouveau helper utilise ces deux identités séparément.
- Source applicative `806e73d3c53599f5bf6c175a112b501b8843aade`; binaire SHA256 `77df31659d37834740824f2520adec3855e68b254ea63e7885007ca803fa0cc8`.
- Base active conservée, préfixe communiqué `760402f...`; le reçu administrateur conserve l'identité complète.
- Reçu privé : `/srv/vps-storage/tts-release-build-20261105/worker-context-806e73d-20261111/receipt.json`.

État rapporté : production 6/6, HTTPS 200, courtier sans job actif. Ce reçu valide la construction et le contenu du binaire, pas l'exécution de cette image.

Arrêt à la fin du budget de 30 minutes : preuves et banc conservés; PostgreSQL jetable de cette session déjà supprimé après les tests. Aucune migration, reprise ou activation effectuée. La prochaine qualification est déjà autorisée dans son périmètre privé : préparer une nouvelle copie, appliquer 025/026 sur cette copie, valider le véritable worker adaptatif avec réemploi des 142 étapes, puis la conférence complète. Il reste à préparer concrètement et valider ce parcours, sans demander ni présumer une autorisation de publication publique.

## Qualification effectuée ici

Binaire Go Linux compilé hors réseau sur le banc exécutable administrateur. Tests ciblés exécutés avec PostgreSQL jetable, schémas synthétiques et courtier HTTP simulé :

- JSON strict, octets accentués/newlines/échappements, cache du compteur avant ACK, réponse ACK perdue et refus d'empreinte;
- subdivision préventive et après signal structuré, conservation des motifs, bornes, annulation, bail, refus de WAV tronqué;
- transitions PostgreSQL/CAS et refus de version/génération;
- `TestContextBrokerWorkerPipeline142` : véritable store/exécuteur de modèles/compteur/assemblage et `runDubbingUnit`, courtier simulé; 142 unités synthétiques inchangées, ACK 503 simulé, reprise sans resynthèse des feuilles terminées, une seule unité parent ajoutée, phase suivante alignement 71;
- régressions ciblées des diagnostics Qwen, runtime, runner, récupération privée 142 et attente mémoire PostgreSQL.

Commande du dernier ensemble : `studio-context.test -test.v -test.run 'TestContext|TestDubbingContext|TestAdaptiveContext|TestAdaptiveRuntime|TestDubbingRuntime|TestDubbingRunner|TestQwen|TestExit1PrivateRecovery142|TestDubbingMemoryWaitPostgres' -test.timeout 180s` avec `TEST_DATABASE_URL` de la base synthétique jetable. Résultat PASS. `TestContextCounterLiveOnly` est volontairement SKIP sans autorisation explicite dans l'environnement. Aucun test synthèse réel exécuté ici.

Preuves locales : `/mnt/tarjama-context-tests/codex/test-final-regressions.log`, `test-final-regressions.json`, `compile-final-formatted.json`. Une première version du pipeline simulé avait échoué faute d'en-tête `X-Content-SHA256` dans sa fixture HTTP; correction du serveur simulé, puis rejeu PASS. Aucun faux succès attribué à cette première tentative.

Banc neuf/cache/temp : moins de 733 Mo supplémentaires observés, sous le budget de 2 Gio. Minimum observé jusqu'à la dernière compilation : racine 11 232 382 976 octets, annexe 17 191 841 792 octets, au-dessus des seuils imposés. PostgreSQL était temporaire en tmpfs et sans volume utilisateur. Aucune image reconstruite/importée.

## Compteur mTLS seul : procédure exécutée par l'administrateur

Binaire : `/mnt/tarjama-context-tests/codex/studio-context.test`.

SHA256 : `bfd2cf1d36c73f2f80061640bda1ce01467cdcce841bb005e6789879d707dbd4`.

Le répertoire `codex` est traversable (0711), le binaire exécutable (0755), les caches/temp restent privés. L'administrateur peut lancer sous UID10002, avec son répertoire de cache privé inscriptible et son identité éphémère protégée :

```sh
env TARJAMA_CONTEXT_COUNTER_LIVE=1 \
  TARJAMA_CONTEXT_COUNTER_ADDRESS=https://10.42.0.1:40007 \
  TARJAMA_CONTEXT_COUNTER_TOKEN_FILE=/chemin/prive/token \
  TARJAMA_CONTEXT_COUNTER_CA_FILE=/chemin/prive/ca.pem \
  TARJAMA_CONTEXT_COUNTER_CERT_FILE=/chemin/prive/client.pem \
  TARJAMA_CONTEXT_COUNTER_KEY_FILE=/chemin/prive/client-key.pem \
  TARJAMA_CONTEXT_COUNTER_ROOT=/repertoire/prive/compteur \
  /mnt/tarjama-context-tests/codex/studio-context.test \
  -test.run '^TestContextCounterLiveOnly$' -test.v -test.timeout 4m
```

Les chemins sont des exemples à remplacer, jamais les valeurs des secrets dans la commande. Le test n'utilise ni DB, ni exécuteur vocal, ni worker. Il soumet un texte synthétique fixe au seul profil compteur, vérifie le reçu/hash et la répétition depuis cache, puis affiche `PASS_PRIVATE_CONTEXT_COUNTER_ONLY` et les nombres. Ne pas lancer pendant une synthèse occupant le courtier (délai interne 3 minutes).

## Suite privée, non activée

Sur une nouvelle copie seulement : appliquer les migrations existantes jusqu'à 026 (025 arbre, 026 diagnostics), conserver les 142 unités et anciens journaux, monter le répertoire de checkpoints durable existant et un répertoire dédié au cache compteur. Les migrations n'ont pas été appliquées à la base réelle.

Variables additionnelles de qualification : `APP_MODE=test`, `TARJAMA_DUBBING_CONTEXT_SPLIT=1`, `TARJAMA_DUBBING_CONTEXT_ROOT` vers le répertoire privé existant, `TARJAMA_DUBBING_CONTEXT_RUNNER_SHA256` égal au SHA qualifié ci-dessus, `TARJAMA_DUBBING_QWEN_PROFILE=tarjama-tts-qwen-4cpu-v1`. Les protections et variables de pin/retrait sûr/cancel-by-key déjà requises restent nécessaires. Aucune de ces variables n'a été activée sur un worker réel ici.

Les reçus administrateur du compteur client, de l'assemblage et de l'alignement sont maintenant PASS (ci-dessus). Avant une reprise réelle du worker restent nécessaires : revue du runner/profil toujours épinglé, marge RAM/disque et feu vert séparé. Restent non qualifiés par cette itération : reprise réelle des 142 unités avec le nouvel adaptateur, écoute des sous-parties réelles du passage 71 et de leur raccord, pipeline de conférence long avec ce découpage et qualité linguistique. Le défaut de 1536 positions n'est pas annoncé comme résolu par le seul prévol : le repli sur `generation_limit` est indispensable.
