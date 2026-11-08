# Qualification privée : reprise de la copie à 142 checkpoints

Cette procédure prépare uniquement la copie synthétique `tts-long-71a00d81`. Elle n'autorise aucun démarrage de Qwen ni aucun déploiement public. La source de l'incident, ses journaux et le banc initial restent intacts. Le pin du job a été confirmé `retired` : il faut un **nouveau pin**, sans remplacer le reçu initial ni effacer les anciennes clés. La préparation utilise le binaire déjà qualifié `a00d812`, migrations 019 à 023 incluses ; aucune image n'est reconstruite.

Images OCI exigées :

- web `docker.io/library/tarjama-web@sha256:7bb69c39c7a79e97d6e5fd4b761ec9742d93c555d96eb266e9ab75523a38f31f`, config CRI `sha256:a72cfa3881835e63e29ba3555b2641ea5e141ab36add68398bab54d9c774275f` ;
- worker `docker.io/library/tarjama-worker@sha256:5618030288cefd70b3483e18e62f91acde8df6a2e70c528706958f65ff3bf0b5`, config CRI `sha256:e3aecaf09d2c4cd1693a123342e9d91c6bf79eb484dda8786a1c34bed5542291` ;
- binaire des deux images : SHA-256 `4a77d98e557aa62f99a6e820af60e17b2827aaa4517b4091079f8a1ae3be133e`.

## Préparation par l'administrateur

Les commandes ci-dessous s'exécutent dans `web/deploy/qualification/long-sirat` sur le nœud K3s hébergeant les images, avec un contexte Kubernetes explicitement choisi. Elles n'exposent pas de clé. Vérifier au préalable l'identité des images par `k3s crictl inspecti`, les réservations physiques, le seuil mémoire existant, le verrouillage des autres workers et la provenance indépendante de la copie. `long-db` et `long-journal` doivent être les copies privées ; le second est monté en lecture seule pendant la préparation. Ne pas utiliser le PVC du banc échoué en écriture.

Créer dans ce namespace restreint un Secret **immutable** `long-exit1-recovery` avec deux fichiers `retry-token` et `pin-id`, chacun un identifiant hexadécimal aléatoire de 32 caractères distinct, générés et stockés dans un répertoire privé 0700. Conserver ces mêmes valeurs pour les répétitions, sans les afficher. Le pin choisi doit être une clé neuve, distincte des pins historiques. Exemple de création des seuls fichiers d'identité, sans affichage et sans écraser une tentative précédente :

```sh
umask 077
mkdir /srv/vps-storage/tts-release-build-20261105/exit1-71a00d81-identities
python3 -c 'import pathlib,secrets; p=pathlib.Path("/srv/vps-storage/tts-release-build-20261105/exit1-71a00d81-identities"); [(p/n).open("x").write(secrets.token_hex(16)+"\n") for n in ("retry-token","pin-id")]'
```

Créer le Secret depuis ces fichiers par le mécanisme administratif habituel, en posant `immutable: true` dès sa création ; ne pas afficher les valeurs. Les Secrets privés `long-app` et `long-mtls` restent nécessaires. Le courtier candidat doit être disponible avec son API mTLS, sans ouvrir d'autres destinations.

```sh
python3 exit1_recovery_manifest.py --namespace tts-long-71a00d81 > /tmp/tarjama-exit1-142-pod.json
k3s kubectl --context "$KUBE_CONTEXT" create -f /tmp/tarjama-exit1-142-pod.json
python3 exit1_gate.py --context "$KUBE_CONTEXT" --namespace tts-long-71a00d81 --action verify
```

Attendre que les conteneurs `postgres` et `recovery` soient `Running`. L'action `verify` doit afficher `before_retired` ; elle vérifie aussi migrations, identité de copie, 142 unités acquittées, absence de seconde tentative, image/config CRI, montages et politique réseau. `recovery` ne fait que vérifier le SHA du binaire puis attendre. Elle ne démarre aucun worker.

```sh
python3 exit1_gate.py --context "$KUBE_CONTEXT" --namespace tts-long-71a00d81 --action repin
python3 exit1_gate.py --context "$KUBE_CONTEXT" --namespace tts-long-71a00d81 --action verify
python3 exit1_gate.py --context "$KUBE_CONTEXT" --namespace tts-long-71a00d81 --action recover
python3 exit1_gate.py --context "$KUBE_CONTEXT" --namespace tts-long-71a00d81 --action verify
```

États attendus : `before_retired`, puis `before_pinned`, puis `prepared`. `repin` utilise le vrai client et revalide les checkpoints et le reçu distant de l'échec avant engagement ; sa répétition après interruption utilise la même clé. `recover` demande explicitement l'attestation `exit_code=1`, revalide le pin et crée au plus une tentative transactionnelle pour l'ordinal 71. Une réponse perdue peut être rejouée avec le même token ; un token différent ou un deuxième retry est refusé. Ces commandes n'enclenchent aucune synthèse. En cas de refus, s'arrêter et préserver les preuves ; ne pas modifier le job à la main.

Obtenir par mTLS le reçu authentifié du **nouveau** pin committed et le vérifier : owner `b8c904f88e9ee1ae6d21bdd19a688368`, projet `9576d4fbe4eb7521b2c1f8644d79b944`, média `137c057111f14904aba9086d91713665.mp4`, génération 1, 315186658 octets, SHA-256 `81eb39de20e5bd422be10f984a70e620f6b59fa12a65191c8243f9f35b8d54fa`. Le placer dans un Secret distinct immutable `long-exit1-job-pin-receipt`, clé `receipt.json` ; garder `long-pin-receipt` et les anciens reçus inchangés.

Créer de nouveaux fichiers de session dans un répertoire privé inexistant avec `python3 create_resume_session.py --output-dir /chemin/prive/nouveau-session`, puis le Secret immutable `long-exit1-session`, clés `cookie.txt` et `csrf.txt`, sans afficher les valeurs. Arrêter proprement **uniquement** le pod `long-exit1-recovery` et retirer son ConfigMap et sa politique privée après vérification du résultat ; conserver PVC et Secrets. Aucun autre pod ne doit utiliser la base. Créer ensuite le pod PostgreSQL seul, réseau deny-all :

```sh
python3 exit1_session_manifest.py --namespace tts-long-71a00d81 > /tmp/tarjama-exit1-session.json
k3s kubectl --context "$KUBE_CONTEXT" create -f /tmp/tarjama-exit1-session.json
k3s kubectl --context "$KUBE_CONTEXT" -n tts-long-71a00d81 exec long-exit1-session-db -c postgres -- /bin/sh -c 'export PGPASSWORD="$POSTGRES_PASSWORD"; export PGOPTIONS="-c search_path=test_0854aafda71fef1cbda41f5ae1221908"; exec psql -X -v ON_ERROR_STOP=1 -h 127.0.0.1 -U qualification -d qualification -f /session-code/renew_exit1_session.sql'
```

La transaction crée uniquement la nouvelle session synthétique et son audit, liée aux deux reçus et aux 142 checkpoints ; elle est idempotente pour les mêmes credentials et refuse une autre identité. Elle ne modifie pas les sessions précédentes. Retirer ensuite uniquement ce pod PostgreSQL, son ConfigMap et sa politique ; ne supprimer ni données ni Secrets. Créer le pod d'inspection deny-all `long-db-preflight` depuis `migration_preflight_manifest.py`, puis :

```sh
python3 execute.py --context "$KUBE_CONTEXT" --namespace tts-long-71a00d81 --action preflight --resume-existing-job --resume-exit1-142 --migration-db-pod long-db-preflight
```

Exiger `PASS_PRIVATE_MIGRATIONS_019_020_021_022_023_READ_ONLY` et `PASS_ADMIN_PRECHECK`. Après retrait du seul pod/politique d'inspection, préparer le pod long et vérifier ses barrières sans lancer de traitement :

```sh
python3 execute.py --context "$KUBE_CONTEXT" --namespace tts-long-71a00d81 --action prepare-existing --resume-existing-job --resume-exit1-142
python3 execute.py --context "$KUBE_CONTEXT" --namespace tts-long-71a00d81 --action verify-existing --resume-existing-job --resume-exit1-142
```

Attendre les marqueurs `PASS_EXIT1_142_DB_SESSION_PIN`, `PASS_EXIT1_142_CHECKPOINT_FILES`, `PASS_LONG_PREPARED_NO_JOB` et `PASS_PRIVATE_POD_VERIFIED`. Vérifier séparément CNI, quotas et disponibilité du premier MP4. Les anciens journaux `scenario.jsonl`, `resume-existing-v2.jsonl` et `resume-memory-v1.jsonl` sont vérifiés et conservés ; une nouvelle intention durable utilise `resume-exit1-v1.jsonl`. Le pod ne lance ni job ni worker avant une commande explicite.

**Ne pas exécuter maintenant :** une future fenêtre autorisée utiliserait `python3 execute.py --context "$KUBE_CONTEXT" --namespace tts-long-71a00d81 --action run --confirmed-window --resume-existing-job --resume-exit1-142`, sous watchdog mémoire/disque administrateur. Elle ouvre la barrière worker et peut lancer Qwen. Les arrêts et les annulations devront être réconciliés avant toute nouvelle tentative.

## Limites de la qualification

Les tests locaux automatisés utilisent PostgreSQL jetable et courtier/HTTP simulés pour les refus ; ils ne prouvent pas que ce namespace, ses reçus, l'identité mTLS ou le broker réels sont prêts. La validation des 142 fichiers réels, du reçu d'échec et du nouveau pin reste à effectuer par l'administrateur sur la copie privée. La reprise effective, la qualité finale et le traitement de deux heures ne sont pas testés ici.
