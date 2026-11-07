# Pod privé Sirat long : raccordement prêt pour revue

**Aucun pod n'a été créé et aucun rendu long n'a été lancé avec cette recette.** Elle est spécifique à la fixture synthétique du 6 novembre ; elle n'est ni une recette atelier ni une activation publique. Le manifeste est généré par `manifest.py`, l'orchestrateur est `execute.py`. Le premier lancement privé doit rester une qualification administrateur ; en échec conserver le pod, les journaux, le pin et les reçus avant nettoyage ciblé.

## Source, pin et fixture

Média `137c057111f14904aba9086d91713665.mp4`, 315 186 658 octets, SHA256 `81eb39de20e5bd422be10f984a70e620f6b59fa12a65191c8243f9f35b8d54fa`. Identité synthétique : owner `b8c904f88e9ee1ae6d21bdd19a688368`, projet `9576d4fbe4eb7521b2c1f8644d79b944`, génération 1, schéma `test_0854aafda71fef1cbda41f5ae1221908`. Les 966 segments et le SQL privé sont préparés dans `/srv/vps-storage/tts-release-build-20261105/voice-review-20261105/long-sirat-fixture-v2-20261106/`. La copie source administrateur et son reçu sont séparés sous `/srv/vps-storage/tts-release-build-20261105/sirat-long-20261106/` ; ne pas monter atelier.

Créer un **pin de qualification commité**, lié exactement à cette identité, et exposer **sa copie privée scellée** via le seul PVC local RO `long-source`, contenant ce fichier au nom ci-dessus. Le helper du courtier candidat doit aussi pouvoir retrouver sa source synthétique par ce nom pour le pin propre au job. Le montage RO de `/source` et le montage RO du même fichier sous `/shared/storage/<nom>` doivent désigner le même inode ; le runner contrôle taille, SHA et inode. La lecture RO du pod ne scelle pas à elle seule le fichier côté hôte : l'administrateur doit garantir l'immuabilité du fichier exposé et maintenir le pin jusqu'à la fin. Le runner vérifie deux fois le reçu, au démarrage puis juste avant lancement, par GET mTLS `https://10.42.0.1:40007/v1/pins/<id>` ; il exige le champ `stage: committed`, les IDs, taille, génération et SHA exacts, et compare au reçu privé monté. Il refuse redirection et TLS invalide.

Le worker peut créer **un second pin propre au job** ; réserver aussi cette copie et ne pas retirer le pin initial pendant l'essai. Le code ne préremplit pas artificiellement les tables de pin et ne modifie pas le helper. L'export original utilise le service `tarjama media` en mode test dans le pod, sur loopback, avec `LocalMedia` : le worker transmet la source par HTTP et le service en écrit une copie temporaire dans `/scratch`. C'est un rendu original réel, mais ce n'est pas une qualification du courtier média de production ni une absence de copie source. Cette voie limite son entrée et son résultat original à `MaxMediaBytes` (1 Gio) ; un fichier supérieur échoue, même si le rendu doublé du courtier peut aller jusqu'à 8 Gio. Les deux MP4 finaux sont ensuite contrôlés par flux sans copie complète supplémentaire sur disque.

## Ressources et volumes de qualification

Créer un namespace neuf `tts-long-<8 à 20 caractères minuscules/alphanumériques>`, label `pod-security.kubernetes.io/enforce=restricted`, sans pod, service, policy ou ConfigMap de ce banc préexistants. Pas de service public, pas de token de service account ni de réseau/IPC/PID hôte. La NetworkPolicy générée refuse l'ingress et n'autorise en egress que TCP `10.42.0.1:40007` ; l'administrateur doit vérifier son application réelle par le CNI, notamment vers l'hôte. Tous les autres échanges sont loopback dans le pod.

| PVC local privé, précréé et Bound | Capacité minimale déclarée | Usage |
| --- | ---: | --- |
| `long-source` | 315 186 658 octets | Seulement le fichier de pin, RO |
| `long-delivery` | 8 Gio | Répertoire de handoff scellé du courtier candidat, RO ; même espace que sa réservation de sortie, ne pas compter deux fois |
| `long-storage` | 4 Gio | Stockage applicatif synthétique ; fichier source superposé RO par `subPath` |
| `long-scratch` | 4 Gio | Entrée temporaire et premier rendu du service média test |
| `long-journal` | 2 Gio | Checkpoints et preuves privés ; conserver jusqu'à inventaire |
| `long-db` | 1 Gio | PostgreSQL jetable mais conservé en cas d'échec jusqu'à collecte |

Les capacités PVC ne prouvent **pas** une réservation physique. Le responsable infrastructure doit garantir physiquement les quotas et le plancher disque configuré, les séparations d'accès, l'absence de travail concurrent et une marge pour l'overhead. En plus des espaces storage/scratch/journal/db ci-dessus, prévoir côté courtier au plus 8 Gio pour la sortie vidéo (c'est le volume de `long-delivery`, pas 8 Gio supplémentaires), 1 Gio d'archive audio, 768 Mio de FLAC, les copies de pin d'environ 315 Mo chacune et les autres temporaires/overheads du courtier. Les plafonds sont des bornes d'admission, pas une garantie qu'un résultat long tiendra. Le runner exige au lancement au moins 3 Gio libres visibles pour storage et scratch, 512 Mio pour journal, mais `statvfs` ne prouve pas une réservation ni ne remplace les garde-fous administrés.

Les images web et worker ci-dessous ont été construites depuis `75847f7` selon le reçu administrateur et leurs binaires ont été vérifiés hors réseau. Les profils du courtier compatibles doivent encore être fournis et qualifiés ; ne pas confondre la disponibilité des images avec un parcours long réussi. Pour le dimensionnement du seul pilote Sirat, utiliser le prévol et le budget par phase de `docs/DUBBING_2H_OUTPUT_BROKER_CONTRACT_20261106.md`, plutôt qu'additionner les plafonds pathologiques.

Le prévol et le lanceur exigent plus de 11 Gio libres sur le système de fichiers de `/delivery` et, pendant les traitements et contrôles, le lanceur vérifie ce seuil toutes les deux secondes. En dessous, il demande l'arrêt du processus pilote et donc l'annulation ; une sortie sans confirmation impose une réconciliation du courtier. L'administrateur doit confirmer que ce chemin mesure bien l'annexe du courtier et maintenir un contrôle indépendant de l'hôte : cette surveillance n'est pas une réservation et ne peut empêcher une écriture concurrente rapide ou la poursuite d'un travail distant après SIGKILL.

Les limites cgroup du pod sont fixes : API 1 CPU/512 Mio, worker métier 1 CPU/512 Mio, `dubbing-worker` 2 CPU/1 Gio, service média 2 CPU/1 Gio, runner/contrôles 1 CPU/512 Mio, PostgreSQL 1 CPU/512 Mio, migration 1 CPU/512 Mio, seed 0,5 CPU/256 Mio, issuer 0,25 CPU/128 Mio. La somme théorique des neuf limites est 9,75 CPU et 4 992 Mio ; chaque conteneur demande 100 millicpu et 128 Mio au scheduler, soit 900 millicpu et 1 152 Mio demandés au total. Les limites s'additionnent ; le média et le doublage sont normalement séquencés par l'application mais il ne faut pas supposer l'absence d'impact. Le courtier/Qwen/Whisper sont hors pod et gardent leurs limites et protections administrées ; les anciennes mesures Qwen 2 CPU/4 Gio et Whisper 2 CPU/2 Gio ne constituent pas une modification ni une preuve de disponibilité. Confirmer le seuil mémoire libre et suspendre si les autres services souffrent.

Les chemins cgroup exacts dépendent des IDs créés à l'exécution ; il serait faux d'en figer avant création. Après démarrage, l'administrateur relève pour chaque PID réel du worker, service média, courtier et processus Qwen/Whisper sa ligne cgroup v2 dans `/proc/<pid>/cgroup`, la résout sous `/sys/fs/cgroup`, et enregistre l'association PID/ID de conteneur/phase. Il peut exécuter `web/dubbing/long-qualification/sample_resources.py` en lecture seule avec un `--target label=/sys/fs/cgroup/<chemin-effectif>` par cgroup, `--disk <montage-annexe-qualification>`, `--interval-seconds 5` et une durée plafonnée à 43 200 s. Aucun montage hostPath de cgroups n'est demandé dans le pod. Les cgroups créés tardivement doivent être ajoutés au suivi par l'infrastructure ; un cgroup partagé avec d'autres tâches ne mesure pas exclusivement cet essai.

## Images et secrets

Le pod utilise ces références immuables avec `imagePullPolicy: Never` :

- Web `preview.local/atelier/dubbing-web-recovery-75847f7@sha256:17887f6158f6105643b8f3da2cc0eb69a0601106d1c5186e06f9548e9b6d1470`, config CRI attendue `sha256:c3b877ba5a1cc63e75736c717f93c32c1d5e155c40741aa2956441c9b1b6db59`.
- Worker métier et doublage `preview.local/atelier/dubbing-worker-recovery-75847f7@sha256:c9e1fadcff29e9c4847347fb212cbca9bdbe6e895ad7efe49b59f55816ebdf9d`, config CRI attendue `sha256:c90a40d5d471b661b9c0b035e1cd4d4a5f877b9c0fd92bc12001b25010c7904a`.
- Les quatre rôles web, migration et workers contrôlent le binaire applicatif SHA256 `0c2e425aace459d88ca6683c42d8de57133a57832648d122017a30836bac7c2c`.
- Qualificateur/média `preview.local/atelier/dubbing-qualifier@sha256:9e5f9068efe6ea73e71e00b32467a9e8300affccb9e731a92c12c1058d8ff98d` : l'administrateur rapporte avoir créé et vérifié cet alias dans K3s sans lancer de pod ; confirmer sa présence sur le nœud cible. Son binaire média distinct `/worker/tarjama` reste contrôlé à SHA256 `ee58819e2b2eff175d43fdae07d63704e9e38e71df1e864a84e9e21b6b50a1dc` ; l'image contient ffmpeg et `/layout/main.py`.
- PostgreSQL `docker.io/library/postgres:17-alpine@sha256:18cfe3ef5e6815560c98237d6216d1e5119702fb0f3894c8785dd58b8bbe5d73`, déjà rapporté importé.

Créer dans le namespace les secrets **de qualification exclusivement**, montés RO mode 0440/`fsGroup=10001` :

| Secret | Clés |
| --- | --- |
| `long-app` | `postgres-password`, `database-url`, `encryption-key`, `oidc-client-secret` |
| `long-oidc` | `tls.crt`, `tls.key` |
| `long-mtls` | `token`, `server.crt`, `client.crt`, `client.key` |
| `long-media-token` | `token` : aléatoire synthétique, au moins 32 caractères |
| `long-pin-receipt` | `receipt.json` : reçu GET du pin `committed` vérifié |
| `long-fixture` | `fixture.sql`, `identity.json`, `cookie.txt`, `csrf.txt` provenant exclusivement de la fixture v2 privée |

Tous ces secrets doivent porter `immutable: true`, sauf `long-mtls` qui peut rester mutable pour la rotation administrée de l'identité de test ; le précontrôle refuse les autres cas. Le ConfigMap de code est également immuable. Une rotation mTLS doit rester coordonnée ; la validité de l'identité est vérifiée à nouveau auprès du courtier juste avant le lancement.

Pour la seule variante `--resume-existing-job`, `long-pin-receipt` contient le reçu du pin initial **retired**, conservé comme provenance, et un secret immuable supplémentaire `long-job-pin-receipt` contient le reçu du pin du job **committed**. Leurs clés sont distinctes ; owner, projet, média, génération, taille et SHA doivent correspondre. Le prévol compare les deux reçus et les vérifie chacun par GET mTLS ; la DB lie uniquement le pin du job au travail. Le pin historique référencé par les anciens checkpoints est lui aussi vérifié comme `retired` en DB ; il peut être distinct des deux autres. La source exposée dans `long-source` et `/shared/storage` doit provenir de la copie scellée **du pin du job**, montée RO, pas du pin initial retiré. L'administrateur doit confirmer cette provenance du montage : le hash et la comparaison des inodes entre les deux montages applicatifs ne prouvent pas à eux seuls l'origine courtier de l'inode. Si ce montage ciblé n'est pas disponible, arrêter avant création ou lancement.

`database-url` vise le PostgreSQL **loopback du pod**, utilisateur/base `qualification`, avec `search_path=test_0854aafda71fef1cbda41f5ae1221908` ; son mot de passe correspond à `postgres-password`. `encryption-key` est une clé synthétique de 32 octets en base64. Le TLS synthétique OIDC contient SAN IP 127.0.0.1 ; l'issuer local ne fait que la découverte, les sessions viennent du SQL de fixture. Les secrets ne doivent pas être affichés, passés par arguments ou publiés dans des logs.

Le pod refuse une base jetable qui contient déjà des tables hors système, crée uniquement ce schéma, contrôle le DSN loopback, applique les migrations candidates, vérifie la SHA du SQL et de l'identité de fixture puis les insère. L'API et les workers ne touchent qu'à cette base. Les fichiers SQL, texte et session ne doivent jamais être appliqués à une base réelle. `TARJAMA_DUBBING_RELEASE_ENABLED=1` existe **uniquement dans l'API privée** afin de pouvoir tester ; aucun flag ni service public n'est modifié.

## Procédure exécutable et point d'arrêt

Depuis la racine du dépôt, sur une session administrateur dans `tmux`, définir le contexte et le namespace dédiés dans `KUBE_CONTEXT` et `QUAL_NAMESPACE`. Après revue des volumes, réservations et secrets :

```sh
python3 web/deploy/qualification/long-sirat/execute.py --context "$KUBE_CONTEXT" --namespace "$QUAL_NAMESPACE" --action preflight
python3 web/deploy/qualification/long-sirat/execute.py --context "$KUBE_CONTEXT" --namespace "$QUAL_NAMESPACE" --action create
```

`preflight` est en lecture seule. `create` crée le ConfigMap, la policy et ce seul pod privé, migre et initialise la base synthétique, vérifie le pin, la source, les espaces et l'API ; il **ne crée aucun job**. Les conteneurs worker attendent une barrière distincte `/coord/workers-enabled` : ils ne lancent pas leurs processus applicatifs tant qu'un opérateur n'a pas explicitement ouvert le créneau, y compris après recréation du pod avec des jobs déjà présents. Attendre dans les logs du conteneur `runner` `PASS_LONG_PREPARED_NO_JOB` ; relever aussi l'état des conteneurs, les imageIDs, le pin et le nombre de jobs synthétiques. Si échec, ne pas supprimer les preuves ni lancer le scénario. La préparation calcule la SHA de la source mais ne lance ni Qwen ni rendu FFmpeg.

**Après coordination explicite du créneau seulement**, démarrer la collecte cgroup puis :

```sh
python3 web/deploy/qualification/long-sirat/execute.py --context "$KUBE_CONTEXT" --namespace "$QUAL_NAMESPACE" --action run --confirmed-window
```

Le lancement revérifie namespace, policy, ConfigMap et images du pod, puis les identifiants de configuration avec `k3s crictl inspecti` sur le nœud local ; exécuter le prévol sur le nœud hébergeant le pod. Un alias OCI observé n'est accepté que s'il figure dans `repoDigests` du candidat et si `crictl inspect` du conteneur confirme son ID, la configuration épinglée et la référence demandée. Le contrôle couvre aussi le conteneur de migration terminé. `--action verify-existing --resume-existing-job` effectue ces contrôles sur le pod préparé sans ouvrir de barrière ni lancer de job. Il faut vérifier séparément le pin live et la provenance de la source. Une barrière persistante `/journal/long-launch.once` et un verrou `flock` empêchent le lancement concurrent ou une répétition silencieuse ; le verrou est hérité par les processus de contrôle. Après le précontrôle du projet, il ouvre la barrière des workers ; avant le POST, le pilote persiste une intention et une échéance absolue. Il vérifie la fixture et la file vide, lance original + doublage, exige que l'original soit disponible avant et pendant le doublage, puis contrôle les deux exports par flux. Délai du pilote 10 h, contrôle de chacun des deux fichiers au plus 4 h, vie totale du pod 20 h ; interruption, quotas ou délais peuvent faire échouer un essai légitime. L'exécuteur `kubectl exec` doit rester attaché ; une perte de session ou SIGKILL ne prouve pas l'annulation. L'administrateur doit vérifier/réconcilier les jobs, consommateurs, pins et handoffs, et conserver les preuves. Le flag `--confirmed-window` n'est pas une validation automatique des ressources.

### Reprise après interruption

#### Copie restaurée à 70 checkpoints, sans marqueurs historiques

La variante explicite `--resume-existing-job` concerne exclusivement la copie privée du snapshot Sirat à 70 checkpoints et sa progression ultérieure. L'administrateur restaure d'abord le dump et les 181 fichiers dans des volumes isolés neufs ; ce programme ne lit ni n'écrit les originaux. Contrairement au bootstrap historique, `resume_seed.sh` refuse une base vide, ne crée ni schéma, ni lignes, ni migration, ni marqueur historique : il vérifie en lecture seule le projet, les segments par rapport à la fixture immuable, la session non expirée, l'export original réussi, l'unique job de doublage `955d0ec1fa2ba59703cd6d166046e6af` en file sans bail ou avec bail expiré, sa reprise préparée, le reçu du pin engagé et au moins les 70 phases acquittées. Une preuve JSON éphémère sous `/coord` permet au runner de vérifier les checkpoints par leurs clés et SHA avant d'ouvrir la barrière ; des fichiers altérés ou des liens symboliques sont refusés. Les fichiers éphémères `/coord/schema`, `/coord/migrated` et `/coord/seeded` restent des synchronisations de conteneurs, pas des marqueurs historiques recréés.

**Session de la copie :** l'ancienne session a une durée insuffisante pour le budget de 10 h. Avant `prepare-existing`, générer des identifiants synthétiques nouveaux avec `python3 web/deploy/qualification/long-sirat/create_resume_session.py --output-dir <nouveau-repertoire-prive-absolu>`. Le programme ne les affiche pas et refuse un répertoire existant. Créer avec ces deux fichiers un Secret Kubernetes privé **immuable** `long-resume-session` (`cookie.txt`, `csrf.txt`) et conserver les fichiers en 0600. Ne pas modifier `long-fixture`, le dump source ou la session d'origine.

Sur la **seule base restaurée**, dans un pod PostgreSQL temporaire isolé, avec les secrets `long-fixture` monté RO à `/fixture`, `long-pin-receipt` monté RO à `/pin-receipt`, `long-job-pin-receipt` monté RO à `/job-pin-receipt` et `long-resume-session` monté RO à `/resume-session` **dans le conteneur PostgreSQL lui-même**, exécuter une fois la transaction statique suivante depuis la racine du dépôt (le mot de passe reste dans l'environnement du conteneur) :

```sh
k3s kubectl --context "$KUBE_CONTEXT" -n "$QUAL_NAMESPACE" exec -i "$RESTORE_POD" -c postgres -- sh -c 'export PGPASSWORD="$POSTGRES_PASSWORD"; export PGOPTIONS="-c search_path=test_0854aafda71fef1cbda41f5ae1221908"; exec psql -X -v ON_ERROR_STOP=1 -h 127.0.0.1 -U qualification -d qualification' < web/deploy/qualification/long-sirat/renew_private_session.sql
```

La transaction refuse une autre base ou identité, vérifie projet/job/deux reçus distincts/reprise/70 phases et la liaison de l'ancienne session à l'utilisateur, puis crée une nouvelle session de 24 h et une ligne d'audit `qualification_session_renewals` avec identifiants des deux pins, empreintes des deux sessions et du CSRF, identité et dates. Elle ne renouvelle pas la session originale ni ne modifie les jobs ; une répétition avec les mêmes fichiers est idempotente, des identifiants différents ou une durée restante insuffisante sont refusés. La ligne est durable dans la **copie** ; ne pas afficher les cookies, CSRF, DSN ou empreintes de session dans un rapport public. Après vérification, arrêter proprement le pod PostgreSQL temporaire et libérer son volume avant de créer le pod pilote ; ne jamais monter la même base en écriture par deux serveurs. Conserver la copie et son audit. `resume_seed.sh` exige ensuite la nouvelle session et sa ligne d'audit ; le runner utilise les nouveaux fichiers. Le montage de `/fixture`, `/pin-receipt`, `/job-pin-receipt` et `/resume-session` dans PostgreSQL est nécessaire car `pg_read_file` s'exécute dans ce conteneur.

Après restauration administrateur et vérification des volumes, secrets synthétiques, reçu du pin, SHA des 181 fichiers et du premier MP4, dans un namespace privé neuf, utiliser depuis la racine du dépôt :

```sh
python3 web/deploy/qualification/long-sirat/execute.py --context "$KUBE_CONTEXT" --namespace "$QUAL_NAMESPACE" --action preflight --resume-existing-job
python3 web/deploy/qualification/long-sirat/execute.py --context "$KUBE_CONTEXT" --namespace "$QUAL_NAMESPACE" --action prepare-existing --resume-existing-job
```

`prepare-existing` crée seulement le ConfigMap, la policy et le pod Kubernetes privés ; il ne lance pas l'API de création de projet ou d'export, ne met pas de job en file et ne démarre pas le worker. Attendre `PASS_EXISTING_70_DB_SESSION_PIN`, `PASS_EXISTING_70_CHECKPOINT_FILES` et `PASS_LONG_PREPARED_NO_JOB`, vérifier les images OCI/configs CRI et les limites. La session de la copie doit encore être valide au moins 11 h, pour couvrir le délai pilote par défaut de 10 h avec une marge ; un autre délai nécessite une revue conjointe de la session et de la durée de vie du pod. Si la session est trop courte, si le reçu ne correspond pas, si l'original est absent ou si le snapshot ne contient pas 70 phases acquittées, conserver les preuves et arrêter : aucune réparation silencieuse.

Pendant un créneau administrateur coordonné uniquement, après vérification de la disponibilité du premier MP4, des réserves, du profil Qwen 4 CPU et de l'absence de travail concurrent :

```sh
python3 web/deploy/qualification/long-sirat/execute.py --context "$KUBE_CONTEXT" --namespace "$QUAL_NAMESPACE" --action run --confirmed-window --resume-existing-job
```

Le suivi vérifie par API l'identité/version/génération, l'état du job et le premier MP4. Il lit sans le modifier le `scenario.jsonl` conservé : échéance initiale exacte `1794025546` expirée, identité des deux jobs, segments et événements `stopped`, `dubbing_cancel_requested`, `original_cancel_unconfirmed`. Il refuse toute divergence ou absence. La base restaurée doit être une copie indépendante exclusivement accessible à l'API loopback du pod : les requêtes en vol du banc précédent ne doivent pas pouvoir y accéder. L'annulation de l'original reste **non confirmée** ; sur la copie on constate seulement que son job est réussi et que son fichier est lisible. La DB doit attester que l'ancienne opération vocale `91eef9208ec9d3bcff1bd011f49694c1` a été réconciliée et que la reprise est liée à l'ordinal 34 ; son GET mTLS doit répondre `acknowledged` avant la nouvelle intention et à nouveau avant la barrière. Une absence, un état inconnu ou non terminal bloque la reprise.

Le suivi crée alors un **nouveau journal de preuve** `/journal/resume-existing-v2.jsonl`, contenant une intention, une nouvelle échéance et le SHA du journal antérieur, avant d'ouvrir la barrière ; il ne recrée pas `/journal/long-launch.once` ni `scenario.jsonl` et ne poste pas de demande de nouvel export. L'intention conserve explicitement que l'ancienne annulation de l'original était non confirmée ; elle ne prétend pas en connaître l'issue. Il recontrôle les fichiers et l'ancien job distant avant la barrière. Sur reprise après coupure, le même journal impose la même échéance et le même hash historique ; une demande d'arrêt déjà inscrite impose une revue, pas une reprise automatique. Les volumes privés doivent exclure tout autre écrivain : les hashes vérifiés avant lancement ne constituent pas une protection contre une écriture concurrente ultérieure.

Qualification hors réseau : restauration d'un dump PostgreSQL **synthétique** à 70 phases, vérification sans écriture ni marqueur, refus d'un ACK absent et d'un pin différent ; test de 70 fichiers synthétiques, refus de modification et de lien symbolique ; API simulée montrant absence de POST de création et liaison immuable au journal expiré ; tests d'ordre intention/barrière et d'état distant factice. Ce n'est pas encore une lecture du snapshot administrateur root, un essai du courtier réel ou le pilote long. Les images restent celles de `75847f7`.

Après diagnostic et vérification que le précédent pilote n'est plus actif, un pilote interrompu brutalement peut être réattaché aux **mêmes** deux jobs sans nouveau POST :

```sh
python3 web/deploy/qualification/long-sirat/execute.py --context "$KUBE_CONTEXT" --namespace "$QUAL_NAMESPACE" --action run --confirmed-window --resume
```

Le fichier d'intention, le journal et les IDs doivent être cohérents ; l'échéance initiale de dix heures n'est pas prolongée pour la génération. Deux jobs déjà réussis et enregistrés comme disponibles peuvent néanmoins être revérifiés après cette échéance, sans nouveau POST, afin de reprendre le contrôle des fichiers. Un job annulé, un journal portant déjà une demande d'arrêt, une version/génération ou des segments changés, ou une identité ambiguë est refusé. Si l'interruption est survenue entre création du marqueur et enregistrement de l'intention, ou avant la création certaine des jobs, la reprise automatique refuse de deviner : conserver les preuves et auditer l'état avant toute décision. Une erreur ou SIGTERM du pilote demande les annulations ; SIGKILL et une API inaccessible ne prouvent aucune annulation. Les limites de temps du pilote utilisent l'horloge du système ; surveiller tout changement d'horloge et conserver une borne externe administrateur.

Si le pod privé lui-même doit être recréé, après inventaire et retrait **du seul pod éphémère**, garder tous les PVC, le ConfigMap immuable, la policy, les secrets et le pin. L'action suivante vérifie ces objets et ne recrée que le pod ; elle ne démarre pas de job :

```sh
python3 web/deploy/qualification/long-sirat/execute.py --context "$KUBE_CONTEXT" --namespace "$QUAL_NAMESPACE" --action recreate
```

Le bootstrap reconnaît seulement la base de qualification portant son marqueur durable, vérifie les IDs, version, génération et SHA des 966 segments, puis répète les migrations candidates. Une base non vide sans marqueur, un marqueur altéré ou des textes/projets modifiés sont refusés. Une panne entre transaction de fixture et écriture du marqueur demande donc un audit manuel ; ne pas fabriquer ou effacer silencieusement le marqueur. Après `PASS_LONG_PREPARED_NO_JOB`, les workers demeurent en attente : contrôler le courtier et utiliser la commande `--resume` ci-dessus pour ouvrir leur barrière. La recréation remet à zéro le délai Kubernetes du pod, mais ne change pas l'échéance persistée du job ; le contrôle des MP4 peut devoir être recommencé si son rapport n'était pas terminé. Un rapport complet déjà valide est réutilisé sans relecture ; un rapport incomplet est conservé et bloque la reprise. Le premier rendu média n'est pas découpé en checkpoints ; des répertoires temporaires orphelins peuvent rester dans `long-scratch` après panne. Les inventorier et ne les retirer qu'après confirmation qu'aucun processus ne les utilise ; le seuil d'espace au lancement peut refuser une reprise tant qu'ils occupent le volume.

Pour un job annulé, `--resume` seul reste refusé. Un candidat de reprise **sur copie privée uniquement**, avec nouvelle tentative et nouveau pin, est décrit dans `docs/DUBBING_CANCELLED_CHECKPOINT_RECOVERY_20261106.md`. Après sa préparation explicite, avec images reconstruites et qualifiées et seulement durant un créneau séparé, le suivi utilise `--resume --resume-recovered` ; cette option ne crée pas de nouveau job. Le candidat actuel ne prépare qu'une seule reprise d'annulation par job ; une deuxième annulation impose une nouvelle revue, elle ne doit pas être contournée par une remise en file manuelle.

Attendus : `PASS_LONG_AVAILABILITY`, `PASS_STREAM_AFTER`, `PASS_PRIVATE_LONG_STREAMS`, `/journal/scenario.jsonl`, `/journal/streams-after.json`, checkpoints, compteurs cgroups et reçus. Comparer manuellement la SHA du MP4 doublé au reçu de handoff vérifié : l'API ne fournit pas cette empreinte au pilote. Relever les deux durées, codecs, nombre d'images, écarts et ressources ; contrôler début/milieu/fin et plusieurs raccords par écoute et lecture des sous-titres. Les sorties ne sont pas recopiées sur disque par le vérificateur, mais celui-ci effectue plusieurs lectures HTTP et un décodage CPU potentiellement long. Un PASS de décodage ne qualifie pas l'intelligibilité ni la qualité perceptive.

## Validation de cette recette

Tests hors cluster : `python3 -m unittest -v test_manifest test_execute test_launch` dans ce dossier. Ils vérifient les images immuables, mounts RO, restrictions, reçu, ordre/précontrôles, verrou et reprise avec Kubernetes simulé. `python3 test_db_bootstrap.py` vérifie en plus sur PostgreSQL synthétique les initialisations fraîches et reprises, et les refus de base non marquée, version ou segments modifiés ; le service média test a exporté une vidéo synthétique d'une seconde hors réseau avec ffmpeg/S1. Dans `web/dubbing/long-qualification/`, `test_scenario` tue réellement le pilote par SIGKILL sur une API simulée et vérifie qu'il reprend sans nouveau job. Aucun de ces tests ne prouve que ce pod, le pin vivant, le réseau, les volumes ni les modèles sont qualifiés ensemble. Le raccordement réel reste un essai administrateur à conduire sur les seules ressources privées.
