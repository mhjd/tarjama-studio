> Historique de qualification du14novembre (v6/40002/admission7,5GiB). Pour la candidate R2 du16novembre, utiliser `docs/RELEASE_CONTINUE_20261116.md` et son reçu, sans réutiliser ces anciennes valeurs.

# Campagne fraîche autonome Sirat — 14 novembre2026

## Ce qui est livré, et ce qui reste à lancer

Entrée native unique : `tarjama fresh-pipeline-qualification`. Code de production réutilisé : API.Routes/Auth.Protect, Store.User/Auth.session pour la seule identité synthétique, Worker.Once/IsolatedMedia/HTTPProviders, NewDubbingWorkerCandidate/DubbingWorker.Once, files persistantes, pin, context split qualifié, composition/TAR/VAD/S1/rendu/publication et réconciliation ordinaires. Aucune migration ni commande de récupération spéciale. Aucun job métier, segment, cache, traduction, voix ou export témoin n'est injecté en SQL.

Cette livraison est préparée/testée sans appel réseau réel aux fournisseurs, sans Qwen, sans migration du banc, sans image/importCRI/déploiement. Le propriétaire autorise ensuite le démarrage via le helper fermé start/status préparé par l'administrateur. Aucun agent ne doit rester attaché pour surveiller.

Le précédent succès Sirat (183 unités,1080p,50min56,492405137octets, dernière phase27min15) est une preuve depuis d'anciens textes29septembre, **pas** le succès frais demandé. Ce banc et ses preuves restent intacts.

## Parcours et verdicts

1. DB `qualification`, schéma neuf `test_RUNID`, zéro utilisateur/projet/job/chunk/opération/pin; racines source/stockage/checkpoints/contexte/compose/VAD/rendu entièrement vides. Un seul run/projet depuis `https://www.youtube.com/watch?v=YuV8IY-Bgoc`.
2. Identité/session synthétiques via les méthodes natives, puis vrai HTTP loopback avec cookie/CSRF/origin et handlers API. Aucun login/OIDC/browser/SSO/proxy/UI qualifié.
3. POST projects URL → vrais profils download vidéo+audio/mux/probe/normalisation du courtier média → vraie transcription Groq → correctioncleanup-v3 réelle → arabe obtenu. Le scénario valide structurellement IDs/timestamps/non-vide/durée55–65min et bornes; il approuve explicitement l'arabe par POST advance. **Ce n'est pas une relecture linguistique humaine.**
4. Traduction réelle avec `translation-v6-familiar-formulas`, prompt embarqué SHA enregistré, sans instructions personnalisées. Le scénario valide structurellement le français et approuve review par API, sans modifier formules/parenthèses/texte religieux. Maximum4000segments,400000octets arabe+français,250paragraphes de voix; dépassement => arrêt, pas découpage métier improvisé.
5. POST exports high/fr/dub=true : vrai premier MP4 et queue de doublage. Le vrai worker ordinaire termine le premier avant que le worker vocal puisse avancer. Taille/SHA et téléchargement HTTP complet vérifiés sans copie; Range64KiB avant/pendant(toutes30s ou entre unités)/après le doublage. Qwen4CPU réel, Whisper réel, adaptatif, tous profils qualifiés, second MP4 publié durablement. Le premier est de nouveau téléchargé/hashé intégralement après publication du second.
6. Le worker portant les secrets **n'exécute aucun FFprobe/FFmpeg sur les médias**. Il produit `READY_FOR_EXTERNAL_VERIFICATION`, report.json/report.md et verification-request.json : noms32hex.mp4 seulement, rôles, SHA/taille, dimensions et durées attendues. Ce statut n'est pas PASS.
7. Driver administrateur décode chaque MP4 dans Docker isolé, image épinglée, fichier unique RO, networknone, UID10001, capdropALL/no-new-privileges,2CPU/768MiB/pids128, rootfsRO/tmpfs32MiB, sans secrets et sans socket Docker dans le worker. SHA avant/après, FFprobe(durée±200ms/dimensions/deux pistes), décodage intégral audio+vidéo. Pas de copie intégrale supplémentaire.
8. Vérificateur root écrit l'attestation sans secret0444 dans le répertoire root0755 `/usr/local/libexec/vps-fresh-pipeline-20261114/verification/`, monté RO sur `/verification` dès création. La commande native `attest` tourne **UID10001**, vérifie chemin exact `/verification/attestation.json`, montageRO, propriétaire0 du fichier/répertoire/ancêtres, absence d'écriture, schéma/runid et les deux empreintes/tailles/durées/dimensions/décodages. Seulement ensuite `PASS_FRESH_PIPELINE_EXTERNALLY_VERIFIED` et report.status=passed.

Pas de promesse2h, d'écoute, d'évaluation linguistique indépendante ou de validation humaine dans cette campagne1h. Les workers réels tournent leurs méthodes de production dans le lanceur natif, un traitement à la fois, plutôt que deux processus/services publics distincts. La boucle d'entretien IsolatedMedia.Reconcile est appelée entre unités; la rétention7jours n'a pas d'effet dans cette campagne<24h. Ces différences de topologie sont déclarées dans le rapport.

## Bornes externes imposées AVANT les requêtes

Le transport HTTP des vrais providers compte aussi les continuations internes du runner et réserve durablement avant envoi; une réponse perdue consomme son créneau. Redirections et hôtes autres qu'OpenRouter/Groq refusés.

- OpenRouter :48requêtes HTTP au maximum,256KiB par requête,8MiB cumulés de corps; modèle actuel `openai/gpt-6-luna`, max_tokens<=32768. Borne de sortie demandée **1572864tokens** au total, raisonnement inclus selon la sémantique fournisseur; le corps d'entrée est borné en octets, **pas présenté comme un comptage exact de tokens**. Aucun autre modèle ni fallback.
- Groq whisper-large-v3 :12requêtes maximum,600s maximum par morceau attesté par l'extraction native,7200s audio cumulés, multipart<=24MiB. Durée et requêtes de retries incluses.
- Aucun compteur monétaire complet partagé n'est actuellement disponible : **10USD n'est pas garanti par le harness**. Ces bornes concrètes remplacent le débit libre demandé; l'administrateur doit confronter ces plafonds au tarif effectif et peut utiliser une clé OpenRouter avec limite financière dédiée<=10USD en plus. Ne pas lancer si le prévol financier de ces bornes ne tient pas le budget propriétaire. L'audit production text_attempts conserve les usages/coûts rapportés, avec indication si facturation incomplète.
-24reprises ordinaires comptées (attempts jobs + memory_retries),256échecs contextuels adaptatifs maximum,4096tours worker. Pas de POST retry manuel, repin opéré par une commande de qualification, reset ou réparation pendant la campagne. Première erreur permanente/unknown ou épuisement => échec autonomie et preuves, sans prétendre qu'un rejeu réparé serait le même succès.

## Configurations et fichiers protégés

Exemple `/identity/fresh.json` (mode0600 lisible seulement UID10001) :

```json
{"version":1,"run_id":"REMPLACER_PAR_32_HEX","journal":"/fresh/journal","metrics_file":"/metrics/current.json","quota_receipt_file":"/identity/media-qualification.json","wall_seconds":82800,"resource_wait_seconds":1800,"regular_reserve_bytes":5368709120,"voice_reserve_bytes":2147483648,"assembly_reserve_bytes":3221225472}
```

82800s=23h natif + au plus1h de vérification externe, driver global24h. Pod activeDeadlineSeconds>=86400, aucune augmentation de délai pendant essai. Attente ressources<=30min entre unités; mesures host âgées<=10s, mémoire>=3,5GiB, racine>=10GiB, annexe>=10GiB+256MiB pendant phase, DiskPressureFalse. Avant phase : annexe10GiB+réservation(5GiB média,2GiB voix,3GiB assemble minimum), mémoire admission7,5GiB pour voix/4,5GiB média. Ces budgets ne relèvent aucun quota : Qwen4CPU4096MiB/900s; direct2CPU1024MiB/14400s/sortie1GiB inchangés. Si le chevauchement physique réel est supérieur, augmenter **le budget d'admission dans la config**, pas les quotas ni le garde. Arrêt/attente claire si marge insuffisante.

Variables du seul conteneur de qualification :

```text
APP_MODE=test
QUALIFICATION_NAMESPACE=tts-fresh-<8premiershexRUNID>
PUBLIC_ORIGIN=http://127.0.0.1:8090
MEDIA_ENGINE=isolated-jobs
VPS_JOBS_URL=https://172.31.250.1:40002
STORAGE_DIR=/fresh/library
DATABASE_URL_FILE=/identity/db-url
ENCRYPTION_KEY_FILE=/identity/encryption-key
GROQ_API_KEY_FILE=/identity/groq-api-key
OPENROUTER_API_KEY_FILE=/identity/openrouter-api-key
VPS_JOBS_TOKEN_FILE=/identity/media-token
VPS_JOBS_CA_FILE=/identity/media-ca.crt
REFERENCE_CORPUS_DIR=<corpus réel de l'image worker qualifiée>
TARJAMA_DUBBING_WORKER_EXPLICIT=1
TARJAMA_DUBBING_CONTEXT_SPLIT=1
TARJAMA_DUBBING_QWEN_PROFILE=tarjama-tts-qwen-4cpu-v1
TARJAMA_DUBBING_CONTEXT_RUNNER_SHA256=5cb8ecab6cea1e3c849868de4108629739da81693721a0d4d322d8f93c3ffea5
TARJAMA_DUBBING_SAFE_PIN_RETIREMENT=1
TARJAMA_DUBBING_CANCEL_BY_KEY=1
TARJAMA_DUBBING_BROKER_URL=https://10.42.0.1:40007
TARJAMA_DUBBING_TOKEN_FILE=/identity/dubbing-token
TARJAMA_DUBBING_CA_FILE=/identity/dubbing-ca.crt
TARJAMA_DUBBING_CERT_FILE=/identity/dubbing-client.crt
TARJAMA_DUBBING_KEY_FILE=/identity/dubbing-client.key
TARJAMA_DUBBING_CHECKPOINT_ROOT=/fresh/checkpoints
TARJAMA_DUBBING_CONTEXT_ROOT=/fresh/context
TARJAMA_DUBBING_SOURCE_ROOT=/fresh/source
TARJAMA_DUBBING_COMPOSE_ROOT=/fresh/compose
TARJAMA_DUBBING_VAD_ROOT=/fresh/vad
TARJAMA_DUBBING_RENDER_ROOT=/fresh/render
TARJAMA_DUBBING_VIDEO_DELIVERY_ROOT=/delivery
TARJAMA_DUBBING_AUDIO_DELIVERY_ROOT=/audio-delivery
PYTHONDONTWRITEBYTECODE=1
TMPDIR=/fresh/tmp
```

Chaque secret fourni par fichier regular/no-symlink0600/0400 (0440root:10001 viafsGroup accepté; aucun bit écriture groupe ni accès monde), aucun fallback par valeur environnement accepté. Copies admin uniquement depuis références `pv-secret-tarjama-groq(api_key)`, `pv-secret-openrouter(api_key)`, `pv-secret-isolated-jobs(token,ca.crt)`. DB/chiffrement propres au banc, jamais secrets DB publics. PostgreSQL17 canonique digest18cfe3ef5e6815560c98237d6216d1e5119702fb0f3894c8785dd58b8bbe5d73, PGHOST=/tmp et unix_socket_directories=/tmp writable, données sur PVC neuf. Création DB/schema (DDL uniquement) puis **migrateur natif standard**; aucune SQL métier.

Reçu `/identity/media-qualification.json` protégé, préparé par admin après contrôle réel des quotas et de la bibliothèque :
```json
{"broker":"https://172.31.250.1:40002","export_profile":"tarjama-export-v1","export_output_bytes":1073741824,"private_library":"/fresh/library","public_library_mounted":false,"admin_reviewed":true}
```
L'ancien profil transport8MiB n'est pas acceptable pour le premier MP4 (~500MiB précédemment). Le premier export utilise réellement le courtier média40002 et son profil export; le harness refuse l'attestation de quota<1GiB. Pas de hausse de quota par ce code.

## Préparation/lancement administrateur exacts

Fichiers exécutables source : `web/deploy/qualification/fresh-pipeline/{runner.sh,driver.py,observe.py,verify_external.py}`. Ne rien exécuter ici en root pour construire le banc; ces commandes sont pour l'administrateur/helper fermé.

1. Banque **neuve** `tts-fresh-<run8>`/RUNID32hex, PVC DB/journal/library/cache/tmp neufs, same workers image complète dérivée inactive embarquant le binaire livré (pas une vieille image au même tag). imagePullPolicyNever et refOCI immutable, binaire vérifié par SHA dans le conteneur avant ouverture de gate. Ni anciens snapshots142/182/183, ni bibliothèque publique, ni secrets DB publics. Les volumes delivery/audio sont les seules remises RO administrées, pas des copies de médias.
2. Changer temporairement uniquement `--library` du helper source-pin candidat au repos vers **la bibliothèque privée**, même programme/protections/socket/state/pins. Conserver les26pins dont2committed existants; aucun retrait global. L'admin conserve un hook root-owned de restauration exacte du helper et le branche sur **ExecStopPost du service de campagne**, succès/échec/timeout. Aucun besoin de copier dans library publique ou redessiner les pins. Le hook doit rester actif même si driver échoue; ne restaurer ni effacer les preuves par ce hook.
3. Monter `/control`RO (hostdirneuf, gateabsente), `/verification`RO (root0755,attestationabsente), `/metrics`RO (fichier dynamique). Worker UID10001, capdropALL, no-new-privileges, rootfsRO, ressources<=2CPU/1GiB. PostgreSQL distinct<=1CPU/384MiB. Pas de socket Docker ni accèsKube/SSH dans worker.
4. Observer root read-only séparé :
```sh
python3 observe.py --node "$NODE" --output "$HOST_METRICS/current.json"
```
Il échantillonne/proc+statvfs et DiskPressure via `k3s kubectl get node`, toutes2s; toute erreur est fail-closed. Aucun agent de chat. Le fichier JSON ne contient aucun secret.
5. Migrateur natif sur DB neuve, puis conteneur `runner` avec `/bin/sh /code/runner.sh`. Il attend gate, exécutera une seule campagne, puis reste disponible pendant vérification externe. Aucun modèle avant ouverture gate.
6. Le driver root est lancé **une seule fois** par le helper start/status limité, dans un service RuntimeMaxSec24h, Restart=no. Il prend un flockglobal, fige UIDpod/image/binaire, appelle le prévol natif (aucun job), ouvre gate et attend le rapport, sans réparation :
```sh
python3 driver.py \
 --namespace "$NS" --pod "$POD" --run-id "$RUNID" \
 --journal "$HOST_JOURNAL" --library "$HOST_PRIVATE_LIBRARY" \
 --delivery /srv/vps-storage/tts-dubbing/delivery \
 --control "$HOST_CONTROL" --config "$HOST_FRESH_CONFIG" \
 --binary "$DELIVERED_NATIVE_BINARY" --binary-sha "$NATIVE_SHA256" \
 --worker-image "$IMMUTABLE_WORKER_OCI_REF" \
 --decoder-image "$PINNED_LOCAL_DOCKER_IMAGE_ID"
```
Le driver utilise `k3s kubectl` (paramètre --kubectl si nécessaire), pas kubectlstandalone. Le helper administrateur décide du nom de pod; aucune valeur secrète n'apparaît en argument. Il ne modifie ni images/services/routes publics.
7. Après READY, vérification Docker puis écriture root0444 de l'attestation et `kubectl exec runner -- tarjama fresh-pipeline-qualification attest --config-file /identity/fresh.json --verification-file /verification/attestation.json`. Aucun processus root requis dans worker. Le résultat lisible est `admin-result.json`, `report.json`, `report.md`, plus reçu attestation. En cas d'échec driver, finalize marque une campagne non achevée failed; aucun PASS par défaut. Le service admin ferme les seuls pod/observer de cette campagne et restaure son helper via hook; conserve PVC, journaux, DB et résultats. Ne pas supprimer les anciennes campagnes.

## Diagnostic et limites de préparation

`events.jsonl` et rapport expurgés, sans texte/secrets. `private/native.log`<=4MiB conserve causes natives/codeHTTP/IDs expurgés des clés connues et cookies; `private/failure.json` conserve classe/cause, messages natifs et GET status/diagnostic bornés des derniers remotes **avant toute demande d'annulation**, jamais d'ACK d'échec unknown. Le driver conserve classe/cause dans admin-result privé. Les échecs brokers originaux restent sur les brokers; une réponse absente/ancienne déjàACK est signalée, pas inventée. En cas de garde/deadline, annulation API ordinaire des jobs encore actifs et POST cancel uniquement des remotes pending, sans ACK; cancellation.json distingue demande et terminal non confirmé. Aucun recyclage d'une campagne échouée pour la déclarer réussie.

Tests livrés : transport HTTP simulé (réservation avant réseau/réponse perdue,48appels,ASR12/7200s, hôte/modèle/tokens refusés), diagnostics utiles expurgés, métriques périmées/DiskPressure, attestation absente ou empreinte non conforme, refus production. PostgreSQL jetable : authentification/session et parcours API/Worker ordinaires natifs avec **fournisseurs/média simulés**, jusqu'au refus au gate du vrai worker dubbing sans mTLS; vérification du prompt-version traduit, pas un essai réel complet ni une écoute. Vérificateur externe : tests hors réseau des noms/tailles/absence de faux décodage; Docker réel reste à exécuter par admin.

Le reçu binaire/source/tests est livré séparément dans le banc exécutable `/mnt/tarjama-context-recovery/codex/bin`. Le fichier préexistant prepare_exit1_admin.py est conservé. Aucun changement des instructions religieuses, modèles/prix/protections/quotas ou des autres applications.
