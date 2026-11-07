# Qualification privée admission et tombe par clé

Candidat uniquement. Pas de Qwen, de média utilisateur ni de service public. Le nouveau client de tombe est préparé et le réconciliateur a une variante explicitement opt-in pour qualification ; le worker public ne l'active pas.

## Contrat de tombe

`POST /v1/jobs/cancel-by-key`, mTLS et token tenant, JSON `{"key":"dub-<64 chiffres hexadécimaux>"}`. Réponse JSON `{"fence":"closed"}` avec, si une opération a été acceptée, `job_id` et `job_state` (un éventuel `key` est contrôlé). `fence=closed` signifie tombe déjà persistée ; une création ultérieure de même clé renvoie 409 avant réservation. Un job déjà accepté doit rester retrouvable par `job_id` au rejeu, y compris après redémarrage et ACK. La réponse qui ne mentionne aucun job doit garantir qu'aucune création déjà en vol ne peut matérialiser un job après la fermeture du fence. Les autres tenants ne voient ni ne modifient cette tombe.

Une tombe ne prouve pas la fin d'un job existant. L'application persiste alors son ID, effectue GET puis annulation/réconciliation et ACK séparément ; elle ne retire l'intention locale qu'après terminal/ACK. S'il n'y a pas de job et que le fence est fermé, elle retire l'intention locale. Une réponse perdue est rejouée avec la même clé. L'ancien mode, qui conserve les intentions à ID inconnu sans les recréer, reste le mode par défaut tant que cette variante n'a pas été qualifiée avec le vrai courtier.

## Profils privés requis

Aucun hook synthétique ne doit être ajouté au binaire du courtier. L'administrateur configure temporairement un seuil d'admission assez haut sur le **courtier candidat privé** pour que `tarjama-tts-qwen-4cpu-v1` renvoie 503 avant création ; le test ne fournit aucun texte et n'appelle jamais `start` pour ce profil. Si la création est acceptée par erreur, le test demande immédiatement une tombe et échoue sans démarrer Qwen.

Pour l'idempotence et la tombe, l'administrateur indique via `TARJAMA_ADMISSION_SYNTHETIC_PROFILE` le nom d'un profil privé sans modèle, sans média utilisateur et sans paramètres obligatoires. Son nom doit commencer par `tarjama-` et se terminer par `-test-v1`. Deux POST de même clé et définition doivent renvoyer le même ID en staging ; l'annulation doit rendre ce job terminal et acquittable. Aucun `start` n'est lancé pour ce profil non plus.

Le cas terminal `failed / capacity_wait_timeout` est qualifié avec le courtier simulé et PostgreSQL jetable (`TestDubbingMemoryWaitPostgres` et `TestDubbingExecutorRecognizesCapacityTimeout`). Il n'est pas présenté comme un essai mTLS réel du timeout. Aucune attente de 12 h ni modification du binaire courtier n'est nécessaire.

## Exécution administrateur après revue

Dans un pod privé restricted, sans worker public, PostgreSQL jetable en sidecar loopback et identité mTLS dédiée : compiler le binaire Go de tests à partir du commit candidat, puis exécuter uniquement `TestDubbingAdmissionPrivateMTLS`. Le test refuse si `APP_MODE` n'est pas `test`, si la base n'est pas `qualification` sur `127.0.0.1`/`localhost`, ou si l'adresse n'est pas `https://10.42.0.1:40007`. Monter les fichiers de certificat, CA, clé et token privés en lecture seule ; ne pas les afficher.

Variables nécessaires : `TARJAMA_ADMISSION_LIVE=private-synthetic-broker-and-db`, `APP_MODE=test`, `TEST_DATABASE_URL` pointant sur le sidecar jetable, `TARJAMA_ADMISSION_BROKER_URL=https://10.42.0.1:40007`, `TARJAMA_ADMISSION_SYNTHETIC_PROFILE` (nom fourni par l’administrateur), et les chemins montés `TARJAMA_ADMISSION_TOKEN_FILE`, `TARJAMA_ADMISSION_CA_FILE`, `TARJAMA_ADMISSION_CERT_FILE`, `TARJAMA_ADMISSION_KEY_FILE`. Commande du binaire compilé :

```sh
./dubbing-admission-nohooks-cancelling.test -test.run '^TestDubbingAdmissionPrivateMTLS$' -test.v -test.timeout 120s
```

Le test crée uniquement un schéma `test_<identifiant>` dans la base jetable, le supprime à la fin, et vérifie 503, même clé/même ID, tombe rejouée, 409 tardif, fin/ACK du job staging, ainsi que la présence des migrations en base jetable. Le timeout de capacité, l’ACK, la nouvelle clé et la conservation des checkpoints sont testés séparément en Go sur courtier simulé et PostgreSQL jetable. Il ferme ses clés de courtier en fin de test ; conserver le journal et réconcilier les clés si le test est tué ou si le nettoyage échoue. Pas de création de job Tarjama utilisateur, pas de montage de la bibliothèque atelier.

`TestAdmissionMigrationsOnPrivateCopy`, avec `TARJAMA_MIGRATION_COPY_TEST=loopback-qualification`, vérifie séparément les migrations 019, 020 et 021 dans l'ordre du système de fichiers embarqué, leur présence unique et une seconde exécution idempotente, dans un schéma jetable sur cette base loopback. Il ne faut pas utiliser ce test sur la base active. Les migrations ont déjà été exercées ensemble sur PostgreSQL jetable dans les tests locaux ; aucune migration de production n'a été lancée. Une restauration représentative privée reste nécessaire avant release pour le nouveau binaire.


Binaire prêt sur l'annexe : `/srv/vps-storage/tts-release-build-20261105/dubbing-admission-nohooks.test`, mode 0755, SHA256 `37e673e08a429c752984ceb4e38e0d332339d0ffe9e0b191e45319e2a56862e6`. Le binaire précédent est conservé pour les preuves, mais correspond au protocole abandonné des trois profils et ne doit pas servir à cet essai. Le test réel est préparé, pas encore exécuté.

Le seuil forcé doit s'appliquer au profil Qwen de qualification sans refuser le profil synthétique utilisé ensuite ; sinon prévoir deux phases administrateur séparées. Le chemin annexe est monté `noexec` : le binaire ne peut pas y être lancé directement et doit être incorporé à l'image de test privée ou placé dans un montage exécutable autorisé.

Après le retour du courtier réel, `job_state=cancelling` est reconnu comme transitoire : la tombe n'est pas confondue avec la fin du job, qui doit toujours être suivie et acquittée. Tests ciblés PostgreSQL/courtier simulé réussis. Binaire corrigé pour le rejeu : `/srv/vps-storage/tts-release-build-20261105/dubbing-admission-nohooks-cancelling.test`, mode 0755, SHA256 `e88fb0f9e3c85fe5d91c49623b99887e52ed4091b35ea5af6295a810e0fdf2a2`. Il remplace pour le rejeu le binaire nohooks précédent, conservé comme preuve. Annexe `noexec` : incorporer à l'image privée ou utiliser un montage exécutable autorisé.
