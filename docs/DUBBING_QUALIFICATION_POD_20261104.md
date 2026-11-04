# Qualification applicative isolée — 4 novembre 2026

## Candidat de test worker + publication, en attente du pod

L'essai réel hors pod a maintenant produit un MP4 synthétique de **259 683 octets** après source épinglée, extraction, VAD source, composition, VAD voix, S1 et rendu direct ; le courtier l'a vérifié et l'essai l'a téléchargé puis acquitté. Il n'a pas testé la publication sur PV ni le worker complet. Les profils compose 1, 2 et 3 sont choisis selon le nombre de prises.

Pour franchir le blocage du montage `/delivery`, image locale `tarjama-dubbing-tests:worker-chain-20261104`, **ID local** `sha256:2cf48d4c338e3db50dcc7147c437366dc8f3c5856cf134d5fc099dfdc5d32b42` (ce n'est pas un digest de manifeste de registre). Elle contient le binaire de test, le S1 et les trois WAV de tonalités synthétiques. Les tests purs S1/plan et ordre du worker passent dans cette image avec racine RO, 2 CPU et 1 Gio. Le test mTLS complet décrit ici n'a pas encore été lancé dans le pod.

Commande du conteneur : `/test -test.run=^TestSourceComposeVADLiveSynthetic$ -test.count=1 -test.v`. Variables : `TARJAMA_AUDIO_CHAIN_LIVE=1`, `TARJAMA_AUDIO_CHAIN_RENDER=1`, `TARJAMA_AUDIO_CHAIN_PUBLICATION=1`, `TARJAMA_AUDIO_CHAIN_POD=1`, `TARJAMA_AUDIO_CHAIN_FIXTURES=/fixture`, `TARJAMA_AUDIO_CHAIN_JOURNAL=/journal`, `SUBTITLE_LAYOUT_SCRIPT=/layout/main.py`. Fournir `TEST_DATABASE_URL` par secret vers PostgreSQL isolé autorisant la création de schémas ; ne pas journaliser sa valeur.

Pod restricted UID/GID 10001, sans capacités, racine en lecture seule, 2 CPU et 1 Gio au plus, `/tmp` writable borné ; montage du PV synthétique **RO** sur `/delivery`, identité mTLS test RO dans `/run/vps-tts-test-client/`, relais `10.42.0.1:40006`, volume `/journal` privé persistant writable par UID 10001. La fixture source administrateur `dubbing-audio-chain-synthetic-20261104.mp4` doit rester disponible dans la bibliothèque du pin de qualification ; aucun montage atelier. Les trois WAV sont intégrés dans l'image. Le test appelle le vrai runner avec une interruption synthétique après commit avant ACK, reprend l'ACK, télécharge par la route de qualification, vérifie la conservation de l'export original synthétique et nettoie le handoff après réussite. En cas d'échec, conserver `/journal`, le pin et les diagnostics avant tout ACK/nettoyage ; ne pas supposer leur état. Le journal ne contient ni clé ni texte utilisateur. Il faut importer et vérifier l'image dans le runtime de test sans modifier atelier.

## Sonde mTLS et PV réelle préparée, pas un parcours worker complet

Image Docker locale `tarjama-dubbing-tests:pod-handoff-20261104`, ID local `sha256:5b503013939d52ad5d5ee2a207fe2d8077d5b05b2fe47ff7236fbe8efa5d77d7` (ID d'image, pas digest de manifeste Kubernetes). Entrypoint `/dubbing-qualification.test`, UID/GID 10001. Import et identification Kubernetes à réaliser par l'administrateur sans toucher aux images ou pods atelier. Commande exacte du conteneur :

```text
/dubbing-qualification.test -test.run=^TestDubbingHandoffPodLive$ -test.count=1 -test.v
```

Variables à définir dans le pod : `TARJAMA_HANDOFF_POD_TEST=1` et `TARJAMA_HANDOFF_TEST_JOB=<identifiant-opaque-du-job-synthétique-succeeded>` ; fournir un job dédié, jamais un job utilisateur. Monter le PV de livraison synthétique en lecture seule à `/delivery`, et les quatre fichiers d'identité de test en lecture seule sous `/run/vps-tts-test-client/{token,server.crt,client.crt,client.key}`, lisibles par UID 10001. Autoriser uniquement le relais mTLS `10.42.0.1:40006` ; la sonde attend un certificat serveur valide pour `127.0.0.1`, comme le relais existant. Pod restricted, racine RO, sans privilèges ni capacités, 2 CPU et 1 Gio RAM au maximum ; prévoir `/tmp` borné. Aucun accès PostgreSQL n'est requis pour cette seule sonde.

Elle crée puis répète le handoff du job fourni, vérifie reçu, taille et SHA depuis `/delivery`, acquitte, puis répète les vérifications après ACK. Elle laisse le handoff en place pour nettoyage explicite par l'administrateur ; ne pas lancer deux tests sur le même job. Elle ne crée ni source ni rendu et n'exécute pas le worker : ce n'est pas le scénario demandé de bout en bout. Elle a été compilée et vérifiée en conteneur isolé hors réseau avec activation absente ; le chemin mTLS réel et le montage restent à tester. Le constructeur depuis checkpoints et le scénario complet restent incomplets.

Le profil administrateur `tarjama-direct-stream-large-test-v1` réserve 8 Gio de sortie, avec 2 CPU et 1 Gio de RAM ; deux travaux et 20 Gio de réservations agrégées au maximum, seuil libre 10 Gio. Le rendu court administrateur a réussi. Ces paramètres ne qualifient pas une conférence réelle ni la concurrence réelle. L'application candidate emploie encore `tarjama-direct-stream-v1` et refuse les sorties dépassant 1 Gio : **le profil 8 Gio n'est pas raccordé**, ne pas le présenter comme utilisé.

## Image disponible pour les tests applicatifs simulés

Image Docker locale `tarjama-dubbing-tests:qualification-20261104`, identifiant d'image locale `sha256:2feeab91fe09d9117d1333b352f84143daaac341e1b082df08b8197d2801bb2d`. Ce n'est pas un digest de manifeste de registre et elle n'est pas importée dans Kubernetes. Elle contient uniquement le binaire statique des tests Go ; aucun secret ou média. Elle a été exécutée en conteneur UID 10001, racine RO, capacités retirées, 1 CPU et 512 Mio, contre PostgreSQL temporaire sur boucle locale : les quatre tests ci-dessous passent. Dans un pod, prévoir `/tmp` inscriptible borné et `TEST_DATABASE_URL` fourni par un secret **de test**, pointant uniquement vers PostgreSQL isolé avec droits de création de schémas ; ne pas inscrire de mot de passe dans la commande, l'image ou les journaux.

Commande exacte, exécutable comme `args` du conteneur ; l'entrypoint est déjà `/dubbing-qualification.test` :

```text
-test.run=Test(DirectRetentionPersistsAndRetriesDeletion|DirectAbortPersistsBeforeRemoteAndRecovers|DirectHandoffReceiptAndTombstone|DirectPublicationIntentIsDurableFencedAndInvisible)$
-test.count=1
-test.v
```

Ces tests utilisent un **courtier HTTP simulé**, pas le courtier mTLS réel, et ne lancent aucun rendu. Ils ne valident donc pas le PV ni le worker de bout en bout. L'image ne doit pas être présentée comme une qualification réelle. Pour reconstruire avec Go 1.27 et modules en cache, sans réseau : `make dubbing-qualification-image` ; l'identifiant obtenu doit être recalculé, car il dépend des sources et de l'outil.

## Prochain raccord nécessaire

Le pod réel devra en plus recevoir la socket et l'identité mTLS de qualification, le PV synthétique RO et une source synthétique épinglée avec ses entrées. Ne pas utiliser les données ni les volumes atelier. Il manque encore le constructeur des pistes et du manifeste depuis tous les checkpoints synthèse/alignement/VAD, ainsi que l'adaptateur de soumission du rendu direct et le scénario mTLS de bout en bout : **aucune commande de worker réel reproductible n'est encore prête**. La conservation candidate enregistre l'expiration à sept jours puis retente la suppression à partir d'une intention durable ; elle est testée sur courtier simulé, pas encore sur le courtier réel. Si un ACK reste non résolu jusqu'à expiration, le DELETE peut être refusé et nécessitera une réconciliation dédiée : ne pas forcer sa suppression.

La sonde mTLS/PV ci-dessus a depuis été **qualifiée par l'administrateur** en pod restricted ; elle ne valide pas le parcours worker. Côté application, le chargement des checkpoints synthèse/alignement est maintenant candidat : il vérifie bail, pin, empreintes, durées et texte, et rejette un audio modifié (test PostgreSQL isolé). L'alignement des segments français est candidat également : il vérifie les mots puis appelle le S1 web sans modifier le snapshot ; test synthétique réussi dans un conteneur avec libass. Le calcul du plan temporel est testé séparément. Il reste à produire la piste FLAC et le VAD source dans le courtier isolé, à assembler ces éléments et à les éprouver ensemble.

## Dépendance technique à qualifier pour le constructeur

Le courtier actuel expose le VAD sur une entrée FLAC et le rendu direct sur une unique piste `voice.flac`, mais aucun profil qualifié ne produit ces deux entrées depuis une source épinglée et plusieurs checkpoints vocaux. Le worker applicatif n'exécute pas lui-même FFmpeg ; utiliser le profil de rendu pour fabriquer ses propres entrées n'est pas possible. L'assemblage des fenêtres vidéo et le S1 ne résolvent pas la construction de la piste audio complète. Un plan pur Go a été ajouté et testé pour l'introduction originale, les durées à la cadence et les plages d'atténuation ; il ne produit pas les fichiers audio et ne remplace pas le VAD.

Besoin proposé à l'administrateur, hors production : un contrat de qualification borné pour (1) extraire de la source épinglée une piste mono FLAC pour le VAD et (2) construire une piste française FLAC mono 48 kHz à partir des prises audio dont les SHA, durées et positions sont fournis par le worker, avec silence dans les intervalles, sans accélérer ni tronquer les prises. Les chemins et commandes restent fixes, le client ne fournit ni commande ni chemin libre. Les sorties doivent être liées aux empreintes des entrées, décodées et vérifiées, et reprises/annulées par clé durable. Le courtier actuel limite le nombre et la taille des entrées copiées ; préciser comment fournir progressivement les prises sans transfert de la source entière à chaque fois. D'abord qualifier un court extrait synthétique avec 2 CPU et 1 Gio RAM au maximum ; les bornes d'une conférence de 2 h et la consommation disque nécessitent une mesure distincte. Ne pas activer dans atelier.

Une première fonction candidate de transport `submitDirectRender` persiste la définition de soumission avant POST et refuse les entrées distantes incohérentes. Elle compile mais **n'est pas branchée ni qualifiée** : elle reçoit des fichiers déjà construits et ne démontre pas leur provenance depuis les checkpoints. L'image locale ci-dessus a été construite avant cet ajout et ne le contient pas. Ne pas l'utiliser comme preuve de parcours réel.
