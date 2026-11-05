# Contrat manquant : retrait sûr d'une source après annulation

## Problème observé côté application

Le 5 novembre, l'annulation d'une synthèse et son acquittement ont réussi sur le courtier de test. Cet essai ne possédait pas de source épinglée. Dans le chemin direct, `SourcePinCoordinator.ReconcilePending` ne retire volontairement un pin de travail annulé ni quand un projet est supprimé : l'état `cancelled` en base n'établit pas que le courtier a arrêté tous les conteneurs qui lisent la copie, ni qu'une création réseau retardée ne pourra plus la référencer. Les opérations de fenêtres source et de rendu ont en outre des réconciliateurs spécialisés ; `retired` sur une seule opération Qwen n'établit pas l'arrêt de l'ensemble. Garder la copie est sûr pour les données, mais laisse une réservation et bloque un nettoyage automatique complet.

## Proposition pour le courtier permanent, à qualifier avant raccordement

Pour un pin appartenant à un job déterminé, fournir une décision de retrait **durable et idempotente** avec les propriétés suivantes :

1. L'intention de fermeture est persistée avant réponse et sérialisée avec l'admission de toute opération consommant ce pin. À partir de cette décision, toute création tardive ou répétée d'opération non déjà terminale référant ce pin est refusée, y compris après redémarrage, réponse perdue ou suppression du projet applicatif. Aucun chemin fourni par le client.
2. Le courtier annule ou attend explicitement tous les consommateurs déjà admis (source-window, rendu et tout autre profil utilisant le pin). Il répond `202` tant qu'une admission, un conteneur ou un montage peut encore consommer la source. Il ne retire pas la copie tant que ce point n'est pas prouvé. Les autres ressources et consommateurs d'autres pins ne sont pas affectés.
3. Une réponse terminale `200` signifie : refus durable de toute admission ultérieure avec ce pin, tous ses consommateurs effectivement terminés et montages fermés, copie privée retirée, réservation libérée et état de retrait durable. Une répétition est idempotente ; une panne entre tombe, arrêt et retrait reprend sans exposer de fichier partiel. `404` seul n'établit pas cette garantie. Si l'API actuelle ne garantit pas ces propriétés pour `POST /v1/pins/ID/retire`, ne pas lui attribuer cette signification : introduire une opération versionnée distincte documentée.
4. Le reçu doit porter l'identifiant opaque du pin et l'état ; il ne contient ni chemins, token ni contenu privé. Il est lié à l'identité et au tenant de l'opération. Durée de conservation des tombes au moins égale à la durée possible de reprise de toutes les requêtes et des preuves applicatives ; préciser la politique et éviter la réutilisation d'un identifiant.

Côté worker, persister `retire_requested` après l'annulation durable, invoquer le contrat puis ne marquer `retired` qu'après la réponse terminale ; rejouer après SIGKILL et réponses perdues. La décision doit rester accessible après suppression du projet. L'application continuera de réconcilier indépendamment handoffs et diagnostics avant ACK ; le retrait de la source ne doit pas être assimilé à un acquittement de sortie.

## Tests nécessaires, tous hors production

Avec une source synthétique privée et PostgreSQL isolé : interruption avant admission, pendant copie/fenêtre/rendu, simultanéité admission/retrait, réponse perdue, SIGKILL entre tombe et arrêt puis entre arrêt et retrait, redémarrage courtier, double retrait, remplacement/suppression projet et double appel tardif. Vérifier `202` pendant un consommateur actif, refus d'admission tardive, libération physique uniquement après arrêt, sécurité des autres pins, et remise en cohérence en base. Conserver diagnostics et reçus avant tout ACK. La vérification du courtier doit porter sur son namespace de montages et ses processus réels ; une simple lecture des états SQL applicatifs ne suffit pas.

Il s'agit d'une **proposition non installée**, pas d'une autorisation d'élargir les permissions ni d'une preuve que l'API actuelle satisfait ce contrat.

## Candidate applicative de protocole

La candidate Go contient un chemin strict **désactivé dans la fabrique du worker** (`SourcePinCoordinator.SafeRetirement`, uniquement pour qualification). Elle propose `POST /v1/pins/{id}/retire-safe-v1`, sans corps, et n'accepte comme preuve terminale que HTTP 200 avec JSON exact `{"id":"<id du pin>","state":"retired"}`. HTTP 202, 204, 404, une réponse invalide, un autre identifiant ou une perte réseau conservent `retire_requested` pour reprise. Le worker persiste la décision avant l'appel ; la décision distante doit bloquer les créations tardives comme décrit ci-dessus. Le nom et le reçu sont une **proposition à confirmer avec l'administrateur** : si le profil candidat utilise d'autres valeurs, adapter et requalifier plutôt que supposer une compatibilité. Le chemin de production reste inchangé et n'autorise pas le retrait des pins annulés.

Tests Go/PostgreSQL isolés et courtier simulé : job actif conservé, intention persistée avant appel, 202 non terminal, reprise après délai, refus des reçus absents, malformés ou incohérents. Ces tests ne prouvent pas la terminaison des consommateurs, la tombe ou la libération physique sur le courtier réel ; le contrat de l'administrateur doit les établir avant toute activation.

L'administrateur a confirmé l'alignement du contrat : `202 {id,state:"closing"}` puis `200 {id,state:"retired"}`. La candidate applicative traite désormais 202 comme une attente normale avec reprise différée, sans bloquer le reste du worker ; elle ne marque pas le pin retiré avant le reçu 200. Des tests simulés supplémentaires couvrent la perte de réponse et la suppression du projet avant reprise. Le flag reste absent de la configuration publique.

Un scénario local explicite `TestSafeRetirementWorkerLive` est préparé mais non exécuté pendant la qualification administrateur. Il utilise un PostgreSQL isolé, le relais mTLS de test, une fixture synthétique avec nom, taille et SHA fournis par l'administrateur, et un journal privé durable. Variables : `TARJAMA_SAFE_PIN_LIVE=1`, `TARJAMA_SOURCE_PIN_LIVE=1`, `TARJAMA_SAFE_PIN_MEDIA`, `TARJAMA_SAFE_PIN_SHA256`, `TARJAMA_SAFE_PIN_SIZE`, `TARJAMA_PIN_JOURNAL_DIR`, `TEST_DATABASE_URL`. Il exécute la réconciliation par `DubbingWorker.Once` après annulation et garde son schéma et son journal. Il ne crée pas de consommateur simultané : les courses de fermeture/admission et les SIGKILL du helper restent à la charge des tests administrateur. Ne pas exécuter avant disponibilité explicite du courtier candidat et de la fixture.

## Pod de qualification du courtier candidat (5 novembre)

Le scénario `TestSafeRetirementWorkerLive` vise désormais exclusivement `https://10.42.0.1:40007`, via l'identité candidate distincte. Il ne lit plus l'identité du port 40006 et ne change pas le `ServerName` : le certificat du relais candidat doit être valide pour `10.42.0.1` et signé par la CA montée. Les contrôles TLS et mTLS restent actifs. Le port 40007 est candidat, ses services sont actuellement arrêtés et leur démarrage relève de l'administrateur.

Image locale de test `tarjama-dubbing-tests:safe-pin-candidate-20261105`, ID immuable local `sha256:94ea2ebcdcb96ddede3f45ee29805d0e026211f2ac1afe867a9ec779b862cae2` ; binaire `/test`. C'est une image de qualification, pas une image de service à déployer. Importer et vérifier cet ID dans le runtime isolé. Entrypoint de l'image : `/test` ; avec un outil qui remplace l'entrypoint, commande complète :

```text
/test -test.run '^TestSafeRetirementWorkerLive$' -test.count=1 -test.timeout=5m -test.v
```

Pod restricted UID/GID 10001, racine RO, pas de capacités, `/tmp` writable borné ; limite proposée pour le test Go 1 CPU / 512 Mio, PostgreSQL sidecar loopback avec ses propres limites. Aucun modèle, FFmpeg ni volume `/delivery` requis. Réseau limité au PostgreSQL isolé et au seul relais candidat `10.42.0.1:40007`. Ne pas monter la bibliothèque atelier ni les références vocales. Ne pas activer l'API publique ni toucher aux services existants.

Montages :

- Secret mTLS **candidat distinct**, RO sur `/run/tarjama-pin-candidate`, contenant `token`, `server.crt` (CA), `client.crt`, `client.key`, lisibles par UID/GID 10001. Ne pas monter l'identité 40006 ou une identité de production. Les secrets restent hors arguments et journaux.
- Volume privé writable sur `/journal`, UID/GID 10001, conservé en succès comme en échec. PostgreSQL de test isolé doit lui aussi être conservé jusqu'à l'inventaire, car le scénario garde volontairement son schéma, notamment en cas de panne.
- Fixture MP4 synthétique nommée dans la bibliothèque **privée du helper candidat** seulement. Il n'y a aucun montage du fichier dans le pod : le helper candidat l'ouvre et vérifie l'empreinte. L'administrateur fournit au test le nom simple `.mp4`, la taille et le SHA256 préalablement vérifiés ; aucun fichier réel utilisateur.

Variables à fournir : `TARJAMA_SAFE_PIN_LIVE=1`, `TARJAMA_SAFE_PIN_MEDIA=<nom synthétique>`, `TARJAMA_SAFE_PIN_SHA256=<sha256>`, `TARJAMA_SAFE_PIN_SIZE=<taille en octets>`, `TARJAMA_PIN_JOURNAL_DIR=/journal` et `TEST_DATABASE_URL` par secret vers PostgreSQL sidecar. `TARJAMA_SOURCE_PIN_LIVE` n'est plus nécessaire. Le test crée un utilisateur/projet/job synthétiques dans un schéma isolé, obtient et valide le pin, annule le job puis appelle la réconciliation du vrai `DubbingWorker.Once` jusqu'au reçu terminal. Il conserve `/journal/safe-retirement-<pin>.txt` avec les identifiants opaques du schéma, pin, job et média ; conserver logs et état du courtier avant tout nettoyage.

Le test ne démarre pas de consommateur de source concurrent, ne tue ni le helper ni le worker et ne qualifie pas les courses admission/retrait. Les validations de tombes, redémarrage et consommateurs rapportées par l'administrateur restent donc des preuves distinctes. Après succès, relever reçu final et état de réservation ; après échec conserver schéma, journal et diagnostic avant de décider d'un nettoyage ciblé.

### Résultat administrateur et raccordement du flag

L'administrateur rapporte `PASS_RESTRICTED_SAFE_PIN_WORKER_POD` avec `tts-dubbing-safe-pin-worker-qualify.yml` (`ok=19`, `failed=0`) : pin `4f8a60ec0417cf212dbab16cb6729730` retiré, copie supprimée, namespace et PV nettoyés, candidat arrêté. Journal privé et base de test conservés. Ce test valide le chemin worker avec le helper candidat sans consommateur concurrent ; il ne valide pas à lui seul l'activation dans l'infrastructure permanente ni la totalité des courses.

La fabrique du worker candidat sait désormais transmettre `SafeRetirement` par le réglage explicite `TARJAMA_DUBBING_SAFE_PIN_RETIREMENT=1`. Absent ou `0`, il est désactivé ; toute autre valeur est refusée au démarrage. Ce réglage ne figure dans aucune recette active et ne doit être fourni qu'à un worker raccordé à un courtier offrant le contrat `retire-safe-v1` qualifié. Les tests de configuration et de câblage passent hors réseau ; aucune activation n'a été effectuée.

### Consommateur actif : preuve administrateur

L'administrateur rapporte `tts-dubbing-active-close-real-qualify.yml -e resume=true`, `ok=15`, `failed=0` : source synthétique de 10 min, fenêtre audio de 60 s, conteneur réel observé en cours, réponse 202 à `retire-safe-v1`, annulation du job, retrait de la copie, puis 200 et refus 409 d'une admission tardive. Pin `0000000000000000000000000000000b` retiré ; fixture et copie supprimées après contrôle SHA ; services candidats arrêtés. Deux premières tentatives de mise au point avaient échoué sur une assertion de reçu puis sur une fenêtre supérieure à 60 s. Ceci apporte une preuve réelle du contrat sur ce cas, sans démontrer à lui seul tous les profils, pannes et usages applicatifs.
