# Scénario candidat : API → worker réel → reprise en pod privé

Préparé hors courtier ; **pas encore exécuté avec les modèles ni le courtier**. Image locale du test compilé : `tarjama-dubbing-tests:api-real-worker-20261105`, ID `sha256:58157d6557919286cb64f020dd52a6ef2dd85a7238c8d8bb475e5efb5e9030c4` (ID local, pas digest de registre). Cette image de test ne doit pas être installée comme service de l'application.

Attention aux images de rendu : `sha256:641e63a33c08baed5a330f53015e0207273ed9634f7a2c4a72949fd04d9d0b4e` est l'image locale candidate de rendu ; `sha256:67147e7…` est l'image distincte rapportée par l'administrateur pour le rejeu Sirat. Ne pas présumer leur identité. Relever le digest complet du profil `tarjama-direct-stream-sync-v2` effectivement utilisé, son contenu et sa correspondance avec la candidate avant de conclure pour la release.

## Ce que teste le scénario

Dans l'image initialement qualifiée, `TestLiveAPIWorkerRealModelsSIGKILL` créait dans PostgreSQL isolé un projet synthétique, demandait le doublage via l'API HTTP et marquait **artificiellement** l'export original réussi, puis démarre un processus enfant utilisant `LoadDubbingRuntimeCandidate`, `NewDubbingWorkerCandidate` et `RunDubbingWorkerRefreshing`, comme la commande `dubbing-worker`. Les modèles et le courtier sont réels. Après un checkpoint de synthèse, le parent tue le processus entier par SIGKILL, force l'expiration du bail dans la seule base test, redémarre le worker, attend la publication et télécharge le MP4 par l'API. Le retour `PASS_PRIVATE_API_REAL_MODELS_WORKER_SIGKILL` n'est pas émis avant ces vérifications.

Ce résultat initial ne qualifiait pas la création ou le téléchargement de l'original. La nouvelle image décrite plus bas a été modifiée pour le rendre réellement, mais n'a pas encore été exécutée de bout en bout. Le test ne couvre pas encore l'annulation réelle en cours de génération ni une panne du nœud. L'expiration du bail est forcée, pas mesurée en temps réel. Le processus enfant invoque le même superviseur et la même fabrique que le binaire de production, mais n'exécute pas la commande `tarjama dubbing-worker` elle-même. Un échec est une preuve utile, pas une invitation à supprimer les traces ou relancer en boucle.

## Prérequis administrateur

- Courtier de qualification libre, identité renouvelée valide, profils Qwen, Whisper, source-window, VAD long, composition TAR et rendu v2 installés, capacités et réservations adéquates ; pas de production. Autoriser uniquement le courtier et PostgreSQL test.
- Pod restricted UID/GID 10001, racine RO, limites proposées 2 CPU / 1 Gio pour le pod test, `/tmp` borné ; le courtier et Qwen gardent leurs limites propres. PostgreSQL éphémère en sidecar loopback, avec `TEST_DATABASE_URL` par secret ; base strictement isolée. Pour reprise et diagnostic conserver la base et le journal sur échec. Ne pas partager le schéma avec atelier.
- Monter la livraison scellée du courtier en lecture seule dans le pod sur `/delivery` ; y pointer **les deux** variables de livraison. Les fichiers sont vérifiés par les adaptateurs. Le compte applicatif ne doit pas pouvoir écrire dans ce volume.
- La fixture MP4 synthétique de 6 s déjà qualifiée doit être fournie au test sur `/fixture/source.mp4`, et placée aussi dans la bibliothèque privée de pin sous le **nom fixe** `aabbccddeeff00112233445566778899.mp4`. Les deux copies doivent mesurer 228 806 octets et avoir le SHA256 `e526c9dfae9551a6d4bb9a3544d8b2b3ae10baa9e9ffdac3c9a4bcfbf2d31701`. Ne pas utiliser de projet ou média utilisateur.
- Un espace `/journal` privé durable en écriture pour UID 10001, avec les sous-répertoires précréés `checkpoints`, `source`, `compose`, `vad`, `render`. Laisser au minimum 512 Mio de marge pour ce scénario court, sous les quotas et planchers de l'administrateur ; ceci ne dimensionne pas une heure. Conserver la base test et les fichiers sur échec **et succès** jusqu'à l'inventaire et au nettoyage explicite des pins, jobs et handoffs.
- Monter les certificats et le token de test sous `/run/vps-tts-test-client` en lecture seule. Utiliser une URL HTTPS du relais dont l'hôte correspond effectivement au certificat serveur. Le scénario utilise le client de production sans désactiver la vérification TLS et ne force pas le ServerName : l'adresse de qualification `10.42.0.1:40006` déjà utilisée avec un ServerName artificiel ne peut pas être supposée valide ici. Fournir une adresse/certificat compatibles, sans modifier les protections.

Variables :

```text
TARJAMA_INTEGRATED_LIVE=1
TARJAMA_INTEGRATED_JOURNAL=/journal
TARJAMA_INTEGRATED_FIXTURE=/fixture/source.mp4
TARJAMA_DUBBING_WORKER_EXPLICIT=1
TARJAMA_DUBBING_BROKER_URL=<URL HTTPS privée correspondant au certificat>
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

`TEST_DATABASE_URL` est fourni séparément par secret ; ne pas l'écrire dans le journal. Ne pas définir `TARJAMA_DUBBING_BROKER_SOCKET` avec l'URL. La commande du pod est :

```text
/test -test.run '^TestLiveAPIWorkerRealModelsSIGKILL$' -test.count=1 -test.timeout=30m -test.v
```

Le test conserve `/journal/integrated-identities.txt`, les deux journaux worker, `result.mp4`, `result.sha256`, les checkpoints et le schéma test. Relever également les reçus et états du courtier, empreintes, durées, ressources et diagnostics avant ACK ou nettoyage en cas d'échec. Vérifier indépendamment décodage et durée du MP4. Aucun secret ne doit être recopié dans les preuves. Le nettoyage ciblé du schéma, des handoffs et du pin vient après inventaire et accord administrateur, et ne doit pas affecter les projets réels.

## Résultat administrateur reçu

L'administrateur rapporte `PASS_RESTRICTED_API_REAL_WORKER_POD` sur la candidate du commit `48051ce`, playbook `tts-api-real-worker-qualification.yml` : API → modèles réels → SIGKILL worker → reprise → publication privée. Le MP4 rapporté mesure 206 151 octets, SHA256 `6c4c74538a732a48e0eac324e52405c3c3b5466ad181f05f8632b484549fbe39`, 3,521403 s, 320×180, H.264/AAC, pistes initialisées à zéro ; décodage intégral et crédit vocal PASS. Namespace/pod/PV retirés, identité renouvelée et courtier libre ; journal et base de test conservés sur l'espace privé administrateur.

Ce reçu est rapporté par l'administrateur : le répertoire privé de preuve n'est pas lisible par l'agent applicatif. Comme prévu, la réussite de l'export original est simulée ; l'annulation réelle et le crash du nœud ne sont pas testés. Ce scénario emploie le même superviseur et la même fabrique que la commande finale, sans exécuter son binaire de production ni reproduire l'infrastructure définitive. Il ne remplace ni l'écoute du résultat ni la qualification d'une longue conférence doublée.

## Suite : premier export réel et annulation distante

Le 5 novembre, `TestDubbingCancelRunningLive` a réussi en 7,37 s avec PostgreSQL isolé et le vrai courtier mTLS : synthèse Qwen effectivement en cours, annulation demandée, opération distante terminée, acquittée et marquée retirée, aucun checkpoint ajouté. Cet essai couvre l'exécuteur modèle et le réconciliateur ; il n'utilisait pas un pin ni le parcours de rendu final. La conservation et la libération des pins après annulation restent donc à qualifier. Le test a été corrigé pour conserver schéma et diagnostics à l'échec.

`TestAPIOriginalExportBeforeDubbingReal` a réussi sur PostgreSQL isolé et FFmpeg : demande API, vrai rendu original synthétique, téléchargement, puis prise en charge du doublage ; le premier téléchargement reste accessible. Ce test n'exécute pas le doublage complet. Le scénario `TestLiveAPIWorkerRealModelsSIGKILL` est désormais modifié pour rendre le premier MP4 avec FFmpeg dans le worker média local de qualification et vérifier sa disponibilité avant, pendant et après le doublage réel. Il n'a **pas encore été exécuté** avec le courtier et n'utilise pas le worker média isolé de production.

Nouvelle image de test locale `tarjama-dubbing-tests:real-original-20261105`, ID `sha256:8d96ff92c3bbc03e368736b9244d0fb4368f0c385b27bb1b6a81a9b3e563e073` ; la commande et les variables du scénario intégré restent celles ci-dessus. Le stockage temporaire du test original doit montrer au moins 3 Gio libres à `statfs` (limite applicative 1 Gio + réserve 2 Gio), même si le fichier synthétique ne consomme que quelques Mo : prévoir un `/tmp` tmpfs borné à 4 Gio ou un volume test approprié, sans changer les protections. Le premier MP4 est désormais produit réellement ; le résultat d'un éventuel rejeu doit être confirmé avant d'être rapporté comme une réussite intégrée. L'image de rendu `641e…` reste distincte de l'image administrateur `67147e7…` et de cette image de **test**.

## Image actualisée avec retrait sûr optionnel

Image locale de qualification `tarjama-dubbing-tests:two-real-exports-20261105`, ID `sha256:16eb038d152e29d4ddb5a2493ea728210730052d921a48d21d6bdd1c9a960426`, basée sur le code après raccordement optionnel de `TARJAMA_DUBBING_SAFE_PIN_RETIREMENT`. Elle conserve le scénario de premier export réel et la commande de test indiquée ci-dessus. Lors d'un essai sur le courtier de test précédent, laisser cette variable absente ; ne l'activer que si le **même courtier** possède le contrat `retire-safe-v1` qualifié. Le profil source pin testé sur le candidat `40007` ne suffit pas à démontrer que ce dernier fournit aussi tous les profils et le handoff nécessaires au doublage complet.

Avec cette image et PostgreSQL isolé, les tests de rendu original réel, SIGKILL/annulation applicatifs simulés, publication protégée et retrait sûr simulé ont réussi. L'exécution complète `TestLiveAPIWorkerRealModelsSIGKILL` avec les deux fichiers réels reste à faire dans un pod administrateur avec PV `/delivery` RO, fixture et mTLS tels que décrits ci-dessus ; aucun accès direct à ce PV n'est accordé au compte applicatif local. Le test emploie `LocalMedia` dans le pod isolé pour produire l'original, sans certifier le courtier média de production.

### Résultat des deux exports réels, reçu administrateur

L'administrateur rapporte `PASS` pour `TestLiveAPIWorkerRealModelsSIGKILL`, playbook `tts-two-real-exports-qualification.yml` (`ok=18`, `failed=0`), pod restricted et image locale `sha256:16eb038d152e29d4ddb5a2493ea728210730052d921a48d21d6bdd1c9a960426` : 99,02 s, premier MP4 réellement rendu et vérifié accessible avant, pendant et après le doublage ; vrais modèles, SIGKILL worker et reprise jusqu'à la publication du second MP4. Celui-ci mesure 206 151 octets, SHA256 `6c4c74538a732a48e0eac324e52405c3c3b5466ad181f05f8632b484549fbe39`. Namespace et PV temporaires retirés, identité de test renouvelée ; preuves et journal conservés par l'administrateur en espace privé. Le répertoire n'est pas accessible au compte applicatif ; résultats rapportés sans revérification indépendante ici.

L'original est rendu avec `LocalMedia` dans le pod isolé, non par le courtier média de production. L'expiration du bail est forcée dans la base test après SIGKILL. La commande `tarjama dubbing-worker` elle-même, l'annulation distante pendant l'intégralité de ce parcours, la panne du nœud, un vrai doublage long et la qualité perceptive ne sont pas démontrés par cet essai.

### Courtier candidat 40007 : deux exports et retrait sûr

L'administrateur rapporte la réussite de `tts-dubbing-candidate-two-exports-v2-qualify.yml` (`ok=18`, `failed=0`) : premier MP4 réel disponible avant, pendant et après le doublage ; Qwen, Whisper, composition et rendu ; SIGKILL puis reprise du worker ; second MP4 206 151 octets, SHA256 `6c4c74538a732a48e0eac324e52405c3c3b5466ad181f05f8632b484549fbe39`. Le pin a été retiré, sa copie et la fixture jetable supprimées, namespace et PV nettoyés, services candidats arrêtés. Les preuves sont privées et n'ont pas été relues par l'agent applicatif.

Un premier essai avait échoué avec `EXDEV` sur un lien dur audio entre deux montages systemd `ReadWritePaths` distincts. L'administrateur indique avoir corrigé la topologie avec un parent commun sous les mêmes droits Unix, puis rejoué et qualifié le parcours complet. Cette correction de topologie doit être préservée et vérifiée dans toute recette future ; un même système de fichiers ne suffit pas si les chemins appartiennent à des montages distincts.

Limites : média synthétique de 6 s, original rendu par `LocalMedia` de test et bail forcé après SIGKILL ; pas de conférence réelle longue avec voix générée ni de panne de nœud, et aucune conclusion perceptive sur les voix. Le courtier candidat n'est pas une activation publique.
