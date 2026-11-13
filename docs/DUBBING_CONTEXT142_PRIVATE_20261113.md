# Qualification privée du vrai worker adaptatif — 13 novembre

## Livraison et périmètre

Le helper est `web/deploy/qualification/context142/execute.py`, avec son manifeste et son garde embarqué. Aucun code Go ne change : le backend est identique à `806e73d`; le rapport précédent au commit `340b8df` reste conservé. L'image existante suffit pour cette étape, sans nouvelle compilation. Le fichier `long-sirat/prepare_exit1_admin.py` déjà modifié est laissé intact et exclu du commit.

Ce nouveau banc ne réutilise **aucun ancien namespace/PVC en écriture**. Namespace fixé : `tts-long-13806e73`. Racine de copie : `/srv/vps-storage/tts-release-build-20261105/tts-long-13806e73`, avec deux volumes locaux distincts `db/` et `journal/`. Ce sont des répertoires privés administrés sur l'annexe, pas des montages loop; ne pas réutiliser `/mnt/tarjama-context-tests` en retrait. Le helper ne crée aucune ressource et ne restaure aucune base : il génère le manifeste puis vérifie les ressources préparées par l'administrateur.

Ordre prévu : copie froide cohérente à **142 unités**, prévol sans écriture DB, migrations 025/026 sur cette copie, repin séparé si nécessaire, seconde reprise transactionnelle existante, **une seule unité synthèse 71**, puis **une seule unité alignement 71**. Aucun worker permanent ni API n'est démarré. Le prochain ordinal 72 n'est pas lancé. La conférence complète constitue l'étape suivante de la qualification déjà autorisée, après examen de ces reçus; ce helper ne la démarre pas implicitement.

## Identités figées

- Job synthétique `955d0ec1fa2ba59703cd6d166046e6af`, propriétaire `b8c904f88e9ee1ae6d21bdd19a688368`, projet `9576d4fbe4eb7521b2c1f8644d79b944`, version/génération 1, voix 4482.
- Média privé `137c057111f14904aba9086d91713665.mp4`, 315 186 658 octets, SHA256 `81eb39de20e5bd422be10f984a70e620f6b59fa12a65191c8243f9f35b8d54fa`. Aucun accès à la bibliothèque atelier par le pod : le média reste accessible au seul courtier via son pin authentifié.
- Base `qualification`, schéma `test_0854aafda71fef1cbda41f5ae1221908`, un utilisateur/projet/job ordinaire/job doublage. Le premier export doit rester `succeeded`, lié au même propriétaire/projet/version/génération. Son média de preuve conservé n'est ni monté ni modifié ici; ce pilote vérifie sa ligne DB, **pas son téléchargement HTTP**.
- Image déjà construite `tarjama-private-context-worker:806e73d`, index OCI rapporté `sha256:8253f663b6805947320042df60017c880f63708d0210309649891b13b25f244c`. Binaire attendu `77df31659d37834740824f2520adec3855e68b254ea63e7885007ca803fa0cc8`.
- **Référence OCI importée et vérifiée par l'administrateur** : `preview.local/atelier/dubbing-worker-context@sha256:961186a7eb01c626f7f130169524204f784f16774b65f43204bb3fe68f845c0d`, config CRI `sha256:a63cf23337a019204c16d718a8753e2988cdabf4aa1df809c462679b848337f4`. Le helper refuse un tag et ne traite pas le config CRI comme un digest OCI. Il exige ensuite config CRI, repoDigests et identité du conteneur réellement démarré concordants, y compris en présence d'un alias K3s.
- PostgreSQL épinglé sur la référence canonique CRI : `docker.io/library/postgres@sha256:18cfe3ef5e6815560c98237d6216d1e5119702fb0f3894c8785dd58b8bbe5d73`, config CRI attendu `sha256:1bea307dfb3ee30541a7acf7de14b58bcd6948da98e5d31a04c627c4d35ec64b`. Ce config ID est contrôlé indépendamment, sans accepter automatiquement celui renvoyé par inspecti.

## Préparation administrateur en un lot

1. Préserver les anciens bancs et preuves. Restaurer une **nouvelle copie** cohérente de la base à 142 unités, avec fichiers/journaux associés; garder un snapshot source non inscriptible. Ne pas copier un répertoire PostgreSQL vivant. La copie doit déjà avoir 001..023; 024 peut manquer. Un inventaire SQL séparé vérifie noms et tables présentes avant de construire la requête complète. Si 024 manque, cette requête ne référence aucune relation 024 absente. Toute autre migration manquante ou table partielle est refusée. Les 142 étapes sont 71 paires ordonnées, toutes acquittées.
2. Créer namespace restricted et PVC `context142-db`, `context142-journal` liés respectivement à `COPY_ROOT/db`, `COPY_ROOT/journal`, avec droits UID/GID10001. Le volume `context142-delivery` expose **uniquement le chemin exact qualifié** `/srv/vps-storage/tts-dubbing/delivery`, monté RO à `/delivery`. Le helper refuse tout autre chemin, y compris l'ancien `/var/lib/vps-tts/...`, les sous-dossiers et le voisin `state`. Ne pas monter toute la bibliothèque ni tout l'état du courtier.
3. Dans la nouvelle copie `journal`, conserver `checkpoints/` et les anciens journaux sans modification. Préparer les répertoires vides `context-counter/`, `source/`, `compose/`, `vad/`, `render/`. Le garde crée son seul dossier `context142-control/` pour les baselines, intentions et logs privés. Les 142 fichiers sont rehashés à chaque prévol/postcondition avec contrôle O_NOFOLLOW et stabilité inode/taille/mtime/ctime.
4. Trois Secrets **distincts, immuables**, dans ce seul namespace :
   - `context142-app` : `postgres-password`, `database-url`, `encryption-key`. DSN loopback `postgres://qualification:…@127.0.0.1:5432/qualification?sslmode=disable&search_path=test_0854aafda71fef1cbda41f5ae1221908`, mot de passe concordant et clé 32 octets encodée base64. Aucun cookie, CSRF, OIDC ou clé de fournisseur IA nécessaire.
   - `context142-mtls` : `token`, `server.crt`, `client.crt`, `client.key`, identité de qualification pour `https://10.42.0.1:40007`. Les données restent protégées et ne sont jamais imprimées par le helper. En cas de rotation, préparer un nouveau banc/Secret, ne pas remplacer silencieusement l'identité immuable.
   - `context142-intent` : `retry-token`, `pin-id`, deux identifiants hexadécimaux 32 caractères distincts, **propres à cette nouvelle reprise**. S'il s'agit d'une copie déjà préparée par la seconde reprise, conserver les identifiants exactement associés à cette ligne au lieu d'en régénérer. Le contrôle SQL confirme le lien sans les exporter au journal opérateur.
5. Importer l'image existante seulement lorsque le stockage l'autorise, obtenir sa référence OCI et confirmer config/binaire. Rendre puis appliquer administrativement la liste JSON. Elle ne contient que ConfigMap immutable, NetworkPolicy et pod **idle** : PostgreSQL démarre sur loopback avec socket writable `/tmp` et `PGHOST=/tmp`; le conteneur applicatif vérifie son binaire puis dort. Aucun job n'est créé par ce démarrage.

### Raccordement au banc réellement préparé

L'import ci-dessus est déjà confirmé, sans démarrage worker. La copie DB/journal/storage sous `tts-long-13806e73` est vérifiée offline par l'administrateur depuis `72c2ad0b`, avec SHA/UID/modes; ancienne copie intacte. Le pod actuel `context-db-preflight` contient seulement PostgreSQL et sa politique est deny-all. **Ne pas lancer le manifeste complet en parallèle contre le même PGDATA.** Après contrôle DB et conservation du reçu, l'administrateur arrête proprement ce pod de prévol, puis démarre le pod complet `context142` sur la même nouvelle copie. Le helper complet refusera tant qu'un autre pod ou la politique temporaire reste dans ce namespace; aucune de ces ressources n'est supprimée automatiquement.

Reçu administrateur DB désormais READY : job `955d0ec1fa2ba59703cd6d166046e6af` failed, 142 unités, dernière migration `023_dubbing_exit1_private_retry.sql`. Dump **pré-migration** conservé à `COPY_ROOT/before-adaptive-migrations.dump`, 376 630 octets, SHA256 `4e24200cfb19e6b6b501fe754b3674468f37c6489f33e663d22d818b585ed70d`. Ce reçu est fourni par l'administrateur; le helper n'a pas encore été exécuté contre cette copie. Les étapes 024/025/026 restent à exécuter explicitement. Le State du courtier est `/srv/vps-storage/tts-dubbing/state` : il n'est pas monté dans ce pod.

Manifeste complet livré, déjà rendu avec le vrai OCI961 : `web/deploy/qualification/context142/context142-13806e73.json`. Il attend les PVC `context142-db` → `COPY_ROOT/db`, `context142-journal` → `COPY_ROOT/journal`, `context142-delivery` → seul répertoire delivery candidat RO; et les trois Secrets décrits plus haut. Si le prévol administrateur utilise un autre nom de PVC, préparer le raccord contrôlé avant application; ne pas remplacer un nom ou chemin silencieusement dans le JSON figé. La copie `storage/` reste préservée et n'est pas montée pour ces deux unités : ni API, ni export original n'est réécrit.

SHA256 du JSON rendu : `ff9f01f241edb82311a2b06ffd0036841b111e4c6bb7df57b596c46b6b535848`. Le test compare ce fichier au rendu des sources et refusera un ConfigMap obsolète.

Valeur non secrète exacte :

```sh
PRIVATE_WORKER_REF=preview.local/atelier/dubbing-worker-context@sha256:961186a7eb01c626f7f130169524204f784f16774b65f43204bb3fe68f845c0d
```

La référence a63 est vérifiée dans le config CRI et le conteneur; l'index8253 n'est jamais utilisé pour ce contrôle. Le nouveau budget ~13,2 Gio annexe rapporté par l'administrateur n'entraîne aucun lancement automatique; contrôle physique/watchdog toujours requis avant repin ou synthèse.

```sh
make context142-manifest ARGS="--namespace tts-long-13806e73 --worker-ref $PRIVATE_WORKER_REF"
```

Si `make` n'est pas installé (cas constaté dans ce shell), équivalent exact :

```sh
python3 -B web/deploy/qualification/context142/manifest.py \
  --namespace tts-long-13806e73 --worker-ref "$PRIVATE_WORKER_REF"
```

Le manifeste fixe `APP_MODE=test`, `TARJAMA_DUBBING_CONTEXT_SPLIT=1`, profil Qwen CPU4, SHA du runner qualifié `5cb8ecab6cea1e3c849868de4108629739da81693721a0d4d322d8f93c3ffea5`, racine compteur durable, retrait sûr et cancel-by-key activés. Le flag de release publique vaut 0. Réseau : aucune entrée et seule sortie node:40007; pas de DNS/Internet/OpenRouter/Groq. ServiceAccount non monté, UID10001, racine RO, aucune capacité, seccomp RuntimeDefault. Le helper vérifie specs, volumes, Secrets, image et code avant toute action DB ou worker.

## Commandes graduelles

Depuis ce worktree, définir `PRIVATE_CONTEXT` et `PRIVATE_WORKER_REF` avec des valeurs **non secrètes**. Ne pas utiliser le contexte public comme destination de namespace; le helper n'accepte que le namespace fixé ci-dessus.

```sh
make context142-qualification ARGS="--context $PRIVATE_CONTEXT --namespace tts-long-13806e73 --worker-ref $PRIVATE_WORKER_REF --action preflight"
make context142-qualification ARGS="--context $PRIVATE_CONTEXT --namespace tts-long-13806e73 --worker-ref $PRIVATE_WORKER_REF --action migrate"
make context142-qualification ARGS="--context $PRIVATE_CONTEXT --namespace tts-long-13806e73 --worker-ref $PRIVATE_WORKER_REF --action verify"
```

Sans make : remplacer `make context142-qualification ARGS="…"` par `python3 -B web/deploy/qualification/context142/execute.py …`. `k3s kubectl` est utilisé, pas un kubectl standalone supposé installé.

`preflight` autorise exactement 001..023, 001..024, 001..025 ou 001..026 et ne fait que lire la DB. Il écrit une baseline/audit **sur la nouvelle copie de journal**; ce n'est pas une opération sans écriture filesystem. `migrate` invoque le vrai binaire `tarjama migrate` sous verrou local, sans worker : comme 001..023 (éventuellement 024/025/026) et l'identité du binaire sont vérifiées, seules les migrations manquantes parmi 024/025/026 peuvent être ajoutées. Le prévol suivant exige les 26 noms exacts. Toute divergence de version/génération, count, source, lease, attente mémoire, annulation utilisateur ou job supplémentaire refuse la suite. Aucune modification SQL manuelle des états de job n'est proposée.

Après préparation physique/marge par l'administrateur, les commandes explicites sont :

```sh
# Si le job failed n'a plus de pin engagé : étape séparée de repin.
make context142-qualification ARGS="--context $PRIVATE_CONTEXT --namespace tts-long-13806e73 --worker-ref $PRIVATE_WORKER_REF --action repin --confirmed-resource-window"
# Reprise transactionnelle déjà implémentée dans le vrai binaire.
make context142-qualification ARGS="--context $PRIVATE_CONTEXT --namespace tts-long-13806e73 --worker-ref $PRIVATE_WORKER_REF --action recover --confirmed-resource-window"
make context142-qualification ARGS="--context $PRIVATE_CONTEXT --namespace tts-long-13806e73 --worker-ref $PRIVATE_WORKER_REF --action verify"
# Étapes séparées : il n'existe pas d'action « tout lancer ».
make context142-qualification ARGS="--context $PRIVATE_CONTEXT --namespace tts-long-13806e73 --worker-ref $PRIVATE_WORKER_REF --action synth --confirmed-resource-window"
make context142-qualification ARGS="--context $PRIVATE_CONTEXT --namespace tts-long-13806e73 --worker-ref $PRIVATE_WORKER_REF --action align --confirmed-resource-window"
```

La reprise/repin utilise les commandes existantes `dubbing-second-{repin,recovery}-qualification --confirmed-private-copy --reviewed-diagnostic-preserved …`, identifiants lus dans le Secret, jamais dans stdout du helper. Elles contrôlent les 142 prises, l'ancien échec distant non acquitté, le bail, le plan et la nouvelle identité de pin. L'ancien échec **inconnu** doit toujours répondre `failed`, `operation failed`, sans sortie et sans ACK; le helper fait uniquement GET pour cette preuve. Il ne fabrique ni `memory_below_threshold`, ni catégorie de contexte rétroactive. Après recovery, la ligne `dubbing_second_private_retries` protège l'ancienne opération contre le reconciler générique; le prévol confirme cette protection avant le worker. Si la seconde reprise a déjà été consommée puis a échoué, la commande existante refusera une troisième reprise : conserver les preuves et traiter ce cas séparément.

Un pin engagé unique est contrôlé par GET mTLS, avec owner/projet/média/génération/taille/SHA exacts; `stage=committed` côté reçu est distinct de `state=committed` côté DB. Un pin retired n'est pas accepté comme source active. Le repin vérifie la même source à partir de la copie protégée du courtier; il ne télécharge pas YouTube.

## Postconditions, interruption et ressources

- `synth` invoque **le vrai** `/usr/local/bin/tarjama dubbing-worker --qualification-one-unit`. Il doit passer de 142 à 143 unités; `align`, de 143 à 144. Les 142 anciennes lignes et leurs fichiers doivent garder les mêmes empreintes. Les nouveaux fichiers sont également vérifiés à partir de leurs checkpoints. Aucun champ de session n'est renouvelé : le worker n'utilise pas de session HTTP.
- Le contrôle garde une baseline durable, une intention par unité avant le lancement et des logs d'essai distincts, trois invocations maximum. Un replay après commit à 143/144 constate l'unité et **ne relance pas** le worker. Un crash avant commit peut reprendre les sous-parties durables du code `806e73d` seulement si le job est redevenu queued, sans lease. Un job encore running/leased ou failed est refusé : ne pas effacer son bail au hasard. Un flock empêche deux commandes concurrentes; en cas de coupure de connexion avec processus toujours vivant, la nouvelle commande est refusée.
- Les logs et intentions sont conservés sous `journal/context142-control/`. Le wrapper attend au maximum 1800 s par commande, et 1900 s pour son transport kubectl. Une erreur/timeout n'entraîne ni retry automatique, ni ACK, ni nettoyage. Refaire un prévol; conserver DB/journal/reçus avant décision. Aucun `DELETE handoff` n'est nécessaire pour ces deux unités sans rendu.
- Les sous-parties déjà synthétisées séparément par l'administrateur le 11 novembre sont des **preuves**, pas des checkpoints importés automatiquement : le helper ne leur invente pas des clés d'opération. Le worker réel peut donc produire un refus generation_limit du parent puis générer ses sous-parties idempotentes. Les 142 anciennes étapes, elles, sont réutilisées.
- Pod : applicatif 1 CPU/768 Mio, PostgreSQL 1 CPU/384 Mio; tmp 128 Mio et socket 16 Mio. Qwen reste exécuté par le courtier isolé CPU4/4 Gio, garde mémoire 3,5 Gio intacte. Ces limites ne constituent pas une admission mémoire hôte suffisante : l'administrateur doit réserver le créneau et surveiller le cgroup/host, sans autre Qwen/FFmpeg concurrent.
- Prévoir **512 Mio de scratch/journal supplémentaires** pour cet essai de deux unités, hors copies DB/142 déjà restaurées et hors réservations propres au courtier. Justification : au plus 64 feuilles, WAV Qwen sous ~64 s mono24k/16bit (~3,1 Mo chacune), WAV parent <=60 s (~2,9 Mo), métadonnées/alignement/cache/logs. Le garde-fou du parent peut refuser au-delà de 60 s, jamais tronquer. Les éventuels diagnostics ratés restent privés au courtier, sous son quota.
- Pour `repin`, compter en plus 315 186 658 octets de copie privée source sous réservation administrateur. Le helper refuse l'exécution si racine <10 Gio ou annexe <11 Gio +512 Mio (+source pour repin). Le seuil 11 Gio conserve 1 Gio avant la réserve 10 Gio; il ne suffit pas à garantir un plafond physique des écritures. **Watchdog administrateur requis pendant le run**, avec arrêt propre avant 11 Gio, garde mémoire intacte et mesure des réservations du courtier. Ne pas lancer à la marge actuelle ~10,1 Gio initialement annoncée. Pas de réservation pathologique 2 h/34 Gio pour ce pilote court.

## Tests réellement effectués le 13 novembre

`PYTHONDONTWRITEBYTECODE=1 python3 -B -m unittest discover -s web/deploy/qualification/context142 -p 'test_context142.py' -v` : **14 tests PASS** hors réseau, sans PostgreSQL, Kubernetes ni courtier réel. Fixtures de 142 fichiers minuscules, contrôles hash/altération et replay de baseline; namespace/tag refusés, config CRI et alias prouvés, mauvais flags/montages/processus refusés, migrations exactes/manquantes, chemin 023 sans référence à la relation 024 absente, refus de comparer l'index8253 au config ID a63, chemin delivery exact et refus de ses voisins/ancien préfixe, queued/cancelled/lease/source refusés, pin et ancien échec non ACK simulés, ordre 142→143→144 et orchestration simulée. `make` n'étant pas installé dans ce shell, les mêmes tests ont été exécutés directement par Python; aucune installation faite.

Non exécutés : import CRI, création de la nouvelle copie, restauration/migration PostgreSQL, prévol mTLS réel, repin/recovery réels, synthèse et alignement par ce nouveau helper, benchmark mémoire et conférence complète. Le helper est **testable**, pas encore qualifié sur le banc réel. Le précédent PASS administrateur des deux synthèses/assemblage/alignement et du client compteur reste distinct de cette qualification du vrai worker adaptatif.

## Dépendances administrateur restantes

Un seul lot : marge/réservation annexe et watchdog mémoire, nouveau namespace/PVC et copie cohérente à 142, Secrets mTLS/app/intent propres à cette copie, volume delivery RO, source du courtier encore disponible et autorisation tenant/profils qualifiés toujours concordants. L'import est maintenant confirmé (référence961/configa63), et la nouvelle copie offline est préparée par l'administrateur depuis `72c2ad0b`. Le helper et le protocole sont prêts à être revus/exécutés par l'administrateur; aucune nouvelle autorisation propriétaire n'est demandée pour cette qualification privée déjà couverte. La production reste hors périmètre.
