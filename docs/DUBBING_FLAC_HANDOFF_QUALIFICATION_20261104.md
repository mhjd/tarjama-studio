# Remise FLAC privée — qualification applicative préparée

L'administrateur a qualifié hors production la remise réelle : lien dur
`ID.flac` depuis le courtier vers le répertoire de livraison sur l'annexe ;
reçu taille, SHA, SHA manifeste et échantillons ; GET après ACK et DELETE.
Les médias utilisateur et atelier restent hors périmètre.

Le candidat applicatif accepte un montage RO dédié `AudioDeliveryRoot`, jamais
un chemin fourni par un utilisateur. Il crée d'abord une intention PostgreSQL
`pending` liée au job, pin, version, génération, manifeste, taille, SHA et
nombre d'échantillons. Il demande ensuite la remise, vérifie le reçu et l'inode
`ID.flac` en lecture seule, puis passe à `committed` sous verrou du job et
contrôle du bail, de la version et du pin. Aucun ACK ne part sans cet état.
Après réponse ACK perdue, le worker relit le reçu et le fichier puis réconcilie
l'acquittement. Le broker doit assurer l'immutabilité effective du fichier ;
un montage RO et une comparaison SHA ne suffisent pas à eux seuls.

L'annulation ou une version obsolète programme une intention persistante :
`pending` devient `abort_requested`, `committed` devient `delete_requested`.
Les suppressions commises et acquittées sont répétées après perte de réponse.
Les tests simulés avec PostgreSQL isolé couvrent une réponse POST perdue, un
ACK perdu, une suppression perdue, l'annulation, les refus version/bail, les
liens symboliques et l'interdiction d'ACK d'une intention non commise. La
réconciliation distante de `abort_requested` n'est **pas implémentée** tant que
le contrat d'annulation préventive FLAC et son idempotence ne sont pas confirmés.

## Essai en pod à réaliser par l'administrateur

Image Docker locale `tarjama-dubbing-tests:flac-handoff-20261104`, ID local
`sha256:881988aed8ad2e68af62e4361069d71f8dcc756d8debcfb81fa68ddc2c01a0f8`
(pas un digest de registre). Le test hors réseau de démarrage et les contrôles
de reçu passent dans cette image. Le compte applicatif ne peut pas lire
`/var/lib/vps-tts/test-qualification/delivery` directement ; le test ci-dessous
nécessite le PV RO de qualification dans un pod `restricted`, pas un montage
atelier ni un changement d'accès au répertoire hôte.

Commande :

```text
/test -test.run=^TestSourceComposeVADLiveSynthetic$ -test.count=1 -test.timeout=9m -test.v
```

Reprendre le pod administrateur déjà qualifié, avec PostgreSQL sidecar isolé,
PV de livraison synthétique RO sur `/delivery`, identité mTLS de test RO,
relais `10.42.0.1:40006`, source synthétique
`dubbing-audio-chain-synthetic-20261104.mp4`, `/fixture` inclus et `/journal`
privé writable. Restreindre le conteneur à UID 10001, racine RO, 2 CPU et
1 Gio, sans capacités, et fournir `TEST_DATABASE_URL` comme secret de test.
Ne pas enregistrer les secrets dans les journaux.

Variables fixes :

```text
TARJAMA_AUDIO_CHAIN_LIVE=1
TARJAMA_AUDIO_CHAIN_POD=1
TARJAMA_AUDIO_CHAIN_BATCHES=1
TARJAMA_AUDIO_CHAIN_TAR=1
TARJAMA_AUDIO_CHAIN_TAR_DELIVERY=1
TARJAMA_AUDIO_CHAIN_TAR_WORKER_CRASH=1
TARJAMA_AUDIO_CHAIN_FIXTURES=/fixture
TARJAMA_AUDIO_CHAIN_JOURNAL=/journal
SUBTITLE_LAYOUT_SCRIPT=/layout/main.py
```

Le test emploie des tonalités synthétiques, pas les modèles ; il vérifie les
lots, le silence, le flux TAR, perte de réponse à la remise, perte de réponse
ACK et reprise, puis SIGKILL du processus worker complet après l'ACK distant,
reprise sans nouveau job et nettoyage des handoffs acquittés. Il ne qualifie
pas l'annulation pré-commit, la perte de nœud, une piste vocale réelle ou une
conférence entière. Garder journal, namespace et diagnostics en cas d'échec,
avant ACK ou suppression de toute ressource incertaine.

Aucune migration réelle, aucun déploiement ni activation publique. Le VAD long
et la capacité mémoire/disque de données représentatives restent à qualifier.

## Rotation lors d'une panne du courtier test

L'administrateur indique que `vps-tts-test.service` exécute
`provision-test.py` à chaque redémarrage : certificat et token de test sont
renouvelés. `NewIsolatedMTLSClient` charge actuellement certificat, CA et token
en mémoire à la construction ; un objet conservé avant redémarrage ne recharge
pas automatiquement ces fichiers. Après redémarrage, construire un **nouveau**
client en relisant les quatre fichiers actualisés, fermer les anciennes
connexions inutilisées, puis reprendre à partir des identifiants et intentions
durables. Ne jamais journaliser ces fichiers ou leur contenu.

Le SIGKILL du worker testé auparavant ne redémarrait pas le courtier et ne
qualifie donc pas cette rotation. L'administrateur prévoit le test uniquement
sur le courtier privé après l'essai de remise FLAC. Le rechargement automatique
d'un client vivant n'est pas encore raccordé ; ne pas l'annoncer comme acquis.
