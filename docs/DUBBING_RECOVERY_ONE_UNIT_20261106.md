# Qualification privée : reprise d'une unité

Statut : **préparé, pas encore exécuté contre le courtier**. Ne vise pas atelier, ne lance pas le pilote long et ne laisse pas tourner un worker concurrent. Il prépare la reprise dans une **copie** de la base synthétique puis appelle une seule fois le worker compilé dans le binaire de test, pour synthétiser uniquement l'ordinal 34 ; les 68 checkpoints précédents ne sont pas recalculés. Il ne constitue pas encore une qualification de la vraie commande `dubbing-worker` de l'image finale ni du doublage complet.

## Images et provenance

- Web e3cd987 : Docker ID `sha256:76376cbf8cd348b4634d7628ec13fa61dc77bbf507d1640c63330d26933bc997`.
- Worker e3cd987 : Docker ID `sha256:9da9ca9cb067991c1cf8aa15be18084f1a46c14acb073ce0caca99b4f191f5f3`.
- Archive des deux : `/srv/vps-storage/tts-release-build-20261105/recovery-images-e3cd987.tar`, SHA256 `4ca614f882445ab47497295172101d52ccfefb2a656407c6cb24dbdcf4d0c86c`.
- Banc v3 (seule version à importer) : Docker ID `sha256:cecfe38c63bf19631be5f5dff4e20f97aef882ba80ae50dfa0a377fdea418f95`, archive `/srv/vps-storage/tts-release-build-20261105/recovery-one-test-v3-e3cd987.tar`, SHA256 `d9a0b01242f521ca570f74e7d78784ee0d21ace4e39c792e99d5fbec2fa53ca5`, binaire de test SHA256 `0d133e7b7553d951e9d5443ac15f8669553b7ca12ebc7101d0438a10d1eb748a`. Les anciennes archives `recovery-one-test-e3cd987.tar` et `recovery-one-test-v2-e3cd987.tar` sont remplacées ; ne pas l'utiliser.
- Binaire commun des deux images applicatives SHA256 `a423d3f8c2fd7ce277ec777dbfd48dee84208c787d08bb6db7a69a42c422f546`. Images dérivées hors réseau des deux images 610a407 auditées, remplacement du seul binaire ; frontend, S1, corpus et outil Quran contrôlés hors réseau. Docker IDs ne sont pas nécessairement des références OCI CRI : administrateur importe et fournit index OCI et config CRI, puis vérifie leur correspondance sur le nœud.

## Prérequis administrateur

1. Namespace nouveau et privé, politiques réseau limitées, aucun worker/pilote concurrent. PostgreSQL jetable restauré de `db-paused.dump`, base `qualification`, schéma `test_0854aafda71fef1cbda41f5ae1221908`, sans accès à la base active. Conserver l'original du dump et le journal. La migration 018 sera appliquée par le test **sur cette seule copie**.
2. Copie source synthétique et helper autorisés pour le courtier candidat mTLS `https://10.42.0.1:40007`. L'ancien pin `retired` et le job distant `91eef9208ec9d3bcff1bd011f49694c1` `acknowledged` restent inchangés. Les 34 prises et alignements du snapshot doivent être clonés dans un PVC privé **inscriptible** `/journal/checkpoints`; vérifier l'inventaire avant montage, garder une seconde copie d'audit et les originaux RO. Précréer les répertoires `/journal/source`, `/journal/compose`, `/journal/vad`, `/journal/render`. Monter le volume de remise scellé en lecture seule à `/delivery`.
3. Réserver une seule opération 4 CPU au courtier, sans autre charge concurrente, avec les plafonds CPU/RAM administrés et son garde `MemAvailable >= 3670016 kB` inchangé. Vérifier plus de 11 Gio libres sur l'annexe observée par `/delivery` pour conserver une marge avant le plancher de 10 Gio. Le test refuse si `MemAvailable < 3932160 kB` (3,75 Gio) au départ. L'administrateur surveille de façon indépendante mémoire hôte, cgroups, réservations, disque et le seul job ; les contrôles initiaux ne garantissent pas qu'une autre charge ne fera pas franchir le seuil ensuite.
4. Préparer une identité mTLS et un jeton de **qualification**, non ceux de production ; fournir un jeton aléatoire de reprise de 32 caractères hexadécimaux et le conserver pour reprise idempotente. Ne pas enregistrer secrets ou DSN dans les journaux. Les jobs récents, rétentions, garde et quotas du courtier restent administrés.

## Variables et commande du conteneur de test

Toutes les valeurs sensibles proviennent de Secrets privés ou de fichiers montés RO ; aucun secret en clair dans un manifeste versionné. Le DSN doit viser uniquement PostgreSQL loopback et le schéma susmentionné. Le runner doit être en pod restricted UID/GID 10001, racine RO, sans capabilities, 1 CPU / 512 Mio, avec un réseau limité au relais et PostgreSQL du banc. La limite du pod de test ne remplace pas les 4 CPU du profil administré.

```text
APP_MODE=test
TARJAMA_RECOVERY_ONE_UNIT=confirmed-private-qualification
TARJAMA_RECOVERY_COPY_DSN=<secret DSN qualification, search_path=test_0854aafda71fef1cbda41f5ae1221908>
TARJAMA_RECOVERY_TOKEN=<secret/identifiant hexadécimal stable de 32 caractères>
TARJAMA_DUBBING_WORKER_EXPLICIT=1
TARJAMA_DUBBING_SAFE_PIN_RETIREMENT=1
TARJAMA_DUBBING_QWEN_PROFILE=tarjama-tts-qwen-4cpu-v1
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
```

Ne pas définir `TARJAMA_DUBBING_BROKER_SOCKET`. Commande à lancer **une seule fois après validation du prévol** :

```text
/recovery-test -test.run=^TestPrivateRecoveryOneRealUnit$ -test.v -test.timeout=22m
```

Le test vérifie base/schéma, URL du courtier, montages et pin historique, puis appelle la préparation idempotente, démarre exactement **une** unité par `worker.Once`, et vérifie le nouveau pin, le checkpoint synthèse 34 acquitté et les 68 anciens checkpoints inchangés en base et fichiers après leur réaudit. Il contrôle un délai interne de 20 minutes. Marqueur attendu : `PASS_PRIVATE_RECOVERY_ONE_UNIT`. Le test est ignoré en absence du signal d'activation ; ce `SKIP` n'est pas une réussite du test réel.

Si le test échoue, que la mémoire/le disque approchent le seuil, ou que son délai expire : arrêter proprement le processus, demander l'annulation de **son seul** job distant si nécessaire et confirmer l'état réel ; la perte du client ou de son contexte ne garantit pas l'arrêt courtier. Conserver base, journal, nouvelles prises, pin, reçus et diagnostics avant toute réconciliation ; ne pas effacer une preuve. Si succès, le job applicatif reste en attente de l'alignement ordinal 34 ; aucun worker ne doit le reprendre avant revue. L'administrateur relève la quantité de jobs Qwen créés et confirme qu'aucune des 34 prises historiques n'a été renvoyée, l'état de l'ancien et du nouveau pin, ACK, bail, quotas et ressources.

## Validation déjà faite

Les deux images applicatives ont passé hors réseau identité binaire, configuration, frontend, S1, outil et corpus. La migration de l'image web a été exécutée deux fois sur une restauration jetable du dump : migration 018 présente, 68 unités et job annulé conservés. Le banc v3 a été démarré hors réseau sans drapeau et s'est correctement **ignoré** ; aucun test mTLS réel d'une unité ni nouveau job n'a encore été lancé. Les preuves de la copie restaurée et les tests de reprise avec courtier simulé sont décrits dans `DUBBING_CANCELLED_CHECKPOINT_RECOVERY_20261106.md`.
