# Qualification privée de la vraie commande `dubbing-worker`

Préparation applicative au commit `787ef53`. Le scénario est compilé et son contrôle de DSN isolé passe ; **aucun parcours réel n'a encore été exécuté**. Il ne déploie ni n'active l'application publique.

## Image à construire sur l'annexe

La préparation initiale utilisait un contexte privé contenant uniquement deux binaires et un Dockerfile. L'image a depuis été construite avec l'espace annexe fourni, et son ID et son archive figurent en fin de document ; Docker conserve néanmoins ses couches sur `/`. Le contexte initial était :

`/home/codex/projects/tarjama-studio/web/.cache/tts-final-qualification/results/real-worker-image-787ef53/`

- `worker` : SHA256 `022068b9f768141448d8132ddd5a8e7959966e83e91ef825cb9d69fc9397cb80` ; vrai binaire Go `tarjama` compilé depuis `787ef53`, `-trimpath`, CGO désactivé.
- `test` : SHA256 `f3e2f83ccaed865ce7dfbecec49a7abc28e23a1b235c4c152f6968be5d6c33b4` ; binaire de qualification compilé depuis le même commit.
- `Dockerfile` : SHA256 `055897e18403e1c51eefeca29dac024ae002ccc63c588b3077783132518d3c46`, identique à `web/deploy/qualification/Dockerfile.real-worker`.

Le Dockerfile utilise le contexte nommé `base` : image de test locale déjà qualifiée `tarjama-dubbing-tests:two-real-exports-20261105`, ID local `sha256:16eb038d152e29d4ddb5a2493ea728210730052d921a48d21d6bdd1c9a960426`. Elle apporte FFmpeg, la disposition S1 et leurs dépendances. Construire le dérivé uniquement avec un constructeur et des couches sur l'annexe, sans accès réseau, après vérification des trois SHA et de l'identité de base ; enregistrer le digest exact et le vérifier après import dans le runtime du pod. Les images de rendu `641e…` et `67147e7…` sont distinctes et ne sont pas cette image de test. Cette recette est dédiée à la qualification et ne constitue pas une image finale de production.

## Scénario borné

`TestLiveAPIWorkerRealModelsSIGKILL` crée un projet synthétique en base isolée, demande l'export via l'API de test, rend le premier MP4 avec `LocalMedia` dans le pod, puis lance `/worker/tarjama dubbing-worker` dans un processus séparé. Après un checkpoint de synthèse réelle il tue ce processus avec SIGKILL, force l'expiration du bail dans la seule base isolée, relance la vraie commande, vérifie le deuxième MP4 publié et que le premier est accessible avant, pendant et après. Avec l'option d'annulation ci-dessous, il crée ensuite un second projet synthétique, démarre un nouveau rendu original, attend explicitement une synthèse Qwen en cours, l'annule par l'API et attend à la fois l'acquittement/retrait de l'opération distante et le retrait sûr du pin. Le résultat annulé doit rester inaccessible.

Le test est borné à 25 minutes côté scénario et 30 minutes côté binaire de test ; sources de 6 s, une courte phrase pour la reprise et une phrase courte pour l'annulation. Le worker test utilise les vraies phases Qwen/Whisper, ce qui consomme du CPU mais n'appelle pas d'IA payante distante. Les quotas et limites du courtier candidat restent ceux de l'administrateur. Aucun essai d'une heure, aucun média utilisateur. Les mesures sur deux prises Sirat précédentes sont environ 6 secondes de calcul par seconde vocale, hors autres étapes ; elles ne garantissent pas le coût de cet essai.

## Montage et identité

Reprendre les dispositions de `DUBBING_API_REAL_WORKER_POD_20261105.md` : pod restricted UID/GID 10001, racine RO, 2 CPU/1 Gio proposés pour le pod, `/tmp` borné présentant au moins 3 Gio disponibles à statfs (par exemple tmpfs limité à 4 Gio, sans préallocation RAM), PostgreSQL sidecar loopback isolé et ses propres limites, `/delivery` RO, `/fixture/source.mp4` RO, `/journal` privé durable et sous-répertoires writable `checkpoints`, `source`, `compose`, `vad`, `render`. Les deux variables de livraison pointent vers `/delivery`. La bibliothèque de qualification du helper contient la fixture sous `aabbccddeeff00112233445566778899.mp4` ; les deux copies font 228806 octets, SHA256 `e526c9dfae9551a6d4bb9a3544d8b2b3ae10baa9e9ffdac3c9a4bcfbf2d31701`.

Monter exclusivement l'identité mTLS du **courtier candidat** en lecture seule à `/run/vps-tts-test-client/{token,server.crt,client.crt,client.key}`. Son certificat serveur doit être valide pour l'hôte de l'URL utilisée ; TLS/mTLS restent obligatoires. Autoriser seulement le relais candidat et PostgreSQL sidecar. Le courtier doit exposer tous les profils nécessaires au parcours, les deux handoffs, `retire-safe-v1` et leur nettoyage, sous quotas existants ; ne pas utiliser un profil de production. La fixture, le PV et les secrets sont fournis par l'administrateur sans les rendre accessibles au compte applicatif hôte.

Variables, en plus du `TEST_DATABASE_URL` fourni par secret vers `127.0.0.1` :

```text
TARJAMA_INTEGRATED_LIVE=1
TARJAMA_INTEGRATED_REAL_COMMAND=1
TARJAMA_INTEGRATED_WORKER_BIN=/worker/tarjama
TARJAMA_INTEGRATED_CANCEL=1
TARJAMA_INTEGRATED_JOURNAL=/journal
TARJAMA_INTEGRATED_FIXTURE=/fixture/source.mp4
TARJAMA_DUBBING_WORKER_EXPLICIT=1
TARJAMA_DUBBING_SAFE_PIN_RETIREMENT=1
TARJAMA_DUBBING_BROKER_URL=https://10.42.0.1:40007
TARJAMA_DUBBING_TOKEN_FILE=/run/vps-tts-test-client/token
TARJAMA_DUBBING_CA_FILE=/run/vps-tts-test-client/server.crt
TARJAMA_DUBBING_CERT_FILE=/run/vps-tts-test-client/client.crt
TARJAMA_DUBBING_KEY_FILE=/run/vps-tts-test-client/client.key
TARJAMA_DUBBING_CHECKPOINT_ROOT=/journal/checkpoints
TARJAMA_DUBBING_SOURCE_ROOT=/journal/source
TARJAMA_DUBBING_COMPOSE_ROOT=/journal/compose
TARJAMA_DUBBING_VAD_ROOT=/journal/vad
TARJAMA_DUBBING_RENDER_ROOT=/journal/render
TARJAMA_DUBBING_VIDEO_DELIVERY_ROOT=/delivery
TARJAMA_DUBBING_AUDIO_DELIVERY_ROOT=/delivery
SUBTITLE_LAYOUT_SCRIPT=/layout/main.py
```

Ne pas définir simultanément `TARJAMA_DUBBING_BROKER_SOCKET`. La commande est :

```text
/test -test.run '^TestLiveAPIWorkerRealModelsSIGKILL$' -test.count=1 -test.timeout=30m -test.v
```

Le test dérive une URL de base limitée à l'hôte `127.0.0.1` et au schéma `test_<id>` créé par lui, transmise à l'enfant par environnement, jamais par argument ni journal. Le mot de passe synthétique de chiffrement est réservé à ce processus de test ; aucun secret réel n'est introduit. Conserver `/journal`, le schéma PostgreSQL isolé, les reçus, les diagnostics et l'état distant avant ACK ou nettoyage en cas d'échec. Relever aussi ressources, temps, digest du MP4 et la sortie du vrai binaire. Le test conserve volontairement le schéma même après succès pour inspection et nettoyage ciblé administrateur.

Attendus distincts : `PASS_PRIVATE_API_REAL_MODELS_WORKER_SIGKILL` pour reprise/publication ; `PASS_PRIVATE_REAL_WORKER_CANCEL_AND_PIN_RETIREMENT` pour annulation et retrait. En cas d'échec, ne pas déclarer l'étape valide. Ce scénario ne qualifie ni le worker média de production, ni panne du nœud, ni une conférence longue, ni qualité perceptive. Ne pas activer en public.

## Image construite et archive sur annexe

À la suite de la mise à disposition de `/srv/vps-storage/tts-release-build-20261105`, l'image de qualification a été construite depuis le contexte et la base ci-dessus. Image locale `tarjama-dubbing-tests:real-worker-787ef53`, ID `sha256:51122bc73da262820b74caac95c043ccf278e7a29c218180769ffdf966eff251`. Archive privée `/srv/vps-storage/tts-release-build-20261105/real-worker-787ef53-image.tar.gz`, 436 453 379 octets, mode 0600, SHA256 `e8cef7201935996114fed55f7dfae8f5fddfabac901f42145fb9956788e52937`. Le contexte vérifié se trouve dans `real-worker-787ef53/` à côté de l'archive.

Les binaires `/worker/tarjama` et `/test` dans l'image ont les SHA indiqués plus haut ; le contrôle de DSN isolé passe dans l'image sans réseau. Le démon Docker a stocké ses couches sur `/`, comme signalé par l'administrateur ; `/` conservait 12 998 287 360 octets libres après construction et archive. L'annexe était montée `noexec` au contrôle, ce qui n'a pas empêché l'utilisation du contexte et du stockage de l'archive. L'import dans le runtime et le parcours réel du pod restent à faire par l'administrateur ; l'image ne prouve pas le succès de l'annulation ou de la reprise.

## Résultat administrateur : commande réelle

L'administrateur rapporte la réussite du pod restricted avec le courtier candidat mTLS et l'image de test **dérivée** `sha256:7b3c927b516ec10af62b1d2a281286a8ef5db8fbb5871bd79dc8c6b2f21c55b4` : `TestLiveAPIWorkerRealModelsSIGKILL` PASS en 116 s, avec `PASS_PRIVATE_API_REAL_MODELS_WORKER_SIGKILL` et `PASS_PRIVATE_REAL_WORKER_CANCEL_AND_PIN_RETIREMENT`. Le second MP4 mesure 206 151 octets, SHA256 `6c4c74538a732a48e0eac324e52405c3c3b5466ad181f05f8632b484549fbe39`. Namespace et PV retirés ; pin, fixture et lien synthétiques nettoyés après comparaison ; courtier candidat inactif et site public HTTP 200. Les preuves sont privées sous `/srv/vps-storage/tts-release-build-20261105/real-worker-qualification-787ef53/journal`, non relues par l'agent applicatif.

Cette preuve concerne le binaire issu de `787ef53`, un média synthétique de 6 s, l'original rendu par `LocalMedia` de test et une expiration de bail forcée. Elle ne qualifie pas une panne du nœud, le worker média public, une conférence longue doublée, les voix à l'écoute ou les images finales de release. L'image administrateur `7b3c…` est distincte de l'image préparée `5112…` : ne pas les présenter comme identiques sans comparaison des contenus et montages.
