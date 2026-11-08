# Préparation administrative de la copie 142, sans worker

Le script `web/deploy/qualification/long-sirat/prepare_exit1_admin.py` est borné au namespace `tts-long-71a00d81` et à la copie `/srv/vps-storage/tts-release-build-20261105/tts-long-71a00d81`. Il crée ou vérifie le Secret immutable de reprise, le ConfigMap, la politique réseau et le pod PostgreSQL/recovery. Le conteneur recovery attend ; il n'exécute aucun worker.

Prérequis : namespace existant en mode `restricted` ; PVC `long-db` et `long-journal` déjà liés aux répertoires **distincts de cette copie** sous cette racine ; Secrets `long-app` immutable et `long-mtls` de qualification déjà présents ; images épinglées a00d812 dans CRI ; courtier candidat disponible via mTLS sur `10.42.0.1:40007` ; quotas et réserve de disque/mémoire vérifiés par l'administrateur. Le script exige au moins 11 Gio libres sur l'annexe après prise en compte de 315 186 658 octets supplémentaires pour le pin ; le courtier conserve ses propres limites. La source et les données du banc initial ne doivent pas être montées en écriture dans ces PVC. Le script refuse les chemins PV hors de la racine, un autre namespace, un pod supplémentaire, un DSN non loopback ou une image différente ; si la copie a été provisionnée ailleurs, il faut revoir sa provenance et le contrat de chemin, pas désactiver ces contrôles.

Depuis `web/deploy/qualification/long-sirat`, avec un contexte K3s explicitement choisi :

```sh
python3 -B prepare_exit1_admin.py --context "$KUBE_CONTEXT" --namespace tts-long-71a00d81 --copy-root /srv/vps-storage/tts-release-build-20261105/tts-long-71a00d81
```

Le script préserve les ressources existantes et refuse de les remplacer si elles diffèrent. Il vérifie le pod et son image avant toute écriture SQL. Une transaction sous le verrou de migration applicatif vérifie identité du projet, source, bail, premier export, 142 checkpoints et migrations 001–021, puis applique uniquement 022 et 023 si nécessaire. Les empreintes des fichiers SQL sont épinglées. Un second passage ne les réapplique pas.

Ensuite, le garde existant contrôle la copie et fait successivement `repin`, `recover` et `verify`, selon l'état déjà atteint. Le même Secret immutable conserve la clé de pin et le jeton de reprise entre les passages. Les commandes de reprise vérifient les checkpoints réels et les reçus mTLS, puis préparent au plus une tentative ordinal 71. Le résultat attendu est `PASS_PRIVATE_EXIT1_PREPARED_NO_WORKER`. En cas d'échec ou réponse perdue, conserver le pod, la base, le Secret et les reçus ; relancer la même commande après analyse. Ne pas générer une autre clé ou supprimer une ressource pour forcer le passage.

Ce résultat signifie que le job est en file **sur la copie privée**, avec les workers toujours absents. Il ne valide pas un doublage. La session synthétique, le reçu du nouveau pin dans son Secret séparé et le futur pod long restent à préparer selon `DUBBING_EXIT1_142_PRIVATE_QUALIFICATION_20261108.md`. Aucune commande `run` ne figure dans ce script.

Tests : orchestration simulée (relance, réponse perdue, refus d'un volume ou DSN incorrect, pod inattendu) ; migrations sur PostgreSQL jetable, dont refus à 78 checkpoints, application sur 142, répétition et comparaison des checkpoints. Aucun appel au courtier réel, aucune exécution privilégiée du script, aucun Qwen et aucun changement de production ne sont couverts par ces essais.
