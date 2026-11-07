# Candidate intégrée et reprise privée 78 — 7 novembre

Le binaire est compilé hors réseau depuis `f18f4670cdcc5b28220786dc2fb3ac5a0ef2e13f` : il descend de `312ec48` (source 2 h, vitesse minimale 0,5×), de `c270059` (reprise mémoire/capacité et isolation), et de `5fdb316` (`cancelling`). Il inclut le raccordement explicite de la tombe par clé au worker. SHA256 du binaire : `d881931921473ba3a005a127ac5b05509940413afc29ff00f76aa525fbbabdf5`.

Deux images OCI ont été construites **sur l'annexe**, hors réseau, sans construction ni chargement de couches dans Docker. La recette `web/deploy/qualification/derived/build_integrated_oci.py` vérifie l'archive des v2 (`73aa9ad63651eaf780173ff5e45575850692620d9b622408ef4e5ca5348128fc`), les blobs et configurations de base, ajoute uniquement le binaire root:root 0755, conserve UID/GID 10001 et les commandes d'origine. Le manifeste Docker de compatibilité des anciennes images est volontairement écarté pour éviter un import de configurations périmées.

- Archive OCI : `/srv/vps-storage/tts-release-build-20261105/integrated-f18f467/images-f18f467.oci.tar`, SHA256 `22ac38559039fa6183edc1a6ece1327b8fbb9fc98cd455956c9251d765665bed`.
- Web : manifeste `sha256:a5b08f000e3f6f18a583a82ef4a23dca43f3e7d9351462c19d85f360eaeee3b8`, configuration `sha256:c54c4e7960ce21d3c5206639f0d4bd05c390f94e711d3fd43b5a57099c32cf9c`.
- Worker : manifeste `sha256:ff8be1cd728b47cd2d3467983450e443acf50674196b3938adff35669b0a8407`, configuration `sha256:8fd9e246769d6490831a7eaa68a44a1530084762c2eb756805d17bd269ad73b9`.

Les empreintes des configurations/manifests et du contenu de couche, l'UID, les commandes et le mode du binaire ont été contrôlés hors runtime. **Ces images OCI n'ont pas encore été importées ni démarrées** : le contrôle réel du runtime, des chemins, de l'UID et du binaire après import privé reste à effectuer par l'administrateur. Les images v2 restent intactes pour retour arrière. La racine était à 11 418 931 200 octets libres après création, au-dessus du seuil demandé de 10,5 Gio + 80 Mio ; aucun nettoyage d'images ou volume n'a été effectué. Une première extraction OCI incomplète a été conservée séparément après rejet du manifeste Docker de compatibilité ; elle n'est pas une candidate.

Les tests applicatifs ciblés sur PostgreSQL jetable et courtier simulé passent : worker réel `Once`, 503, annulation utilisateur, tombe, autre job, deux causes terminales, réponse ACK perdue, SIGKILL après ACK, nouvelle clé, checkpoints conservés et retrait sûr ; les tests de configuration imposent profil, `TARJAMA_DUBBING_SAFE_PIN_RETIREMENT=1` et `TARJAMA_DUBBING_CANCEL_BY_KEY=1` en production. Les 30 tests hors réseau du manifeste et des contrôles de reprise passent avec les nouveaux digests. Le mTLS du courtier candidat `474b2f9` a été qualifié par l'administrateur ; ce résultat n'est pas un essai de ces images OCI.

## Prévol privé pour la copie à 78 checkpoints

1. L'administrateur crée un namespace et des volumes de qualification neufs depuis une **copie** de l'état récupéré à 78 unités ; préserver le banc `61a3`, la source et les journaux antérieurs. Vérifier l'identité du projet et du job, le résultat original, les empreintes des checkpoints et l'absence de bail actif. Les opérations d'annulation antérieures doivent être réconciliées et documentées.
2. Vérifier par mTLS les deux reçus distincts : pin initial `retired` et pin propre au job `committed`, avec mêmes propriétaire/projet/média/génération/taille/SHA ; secrets montés séparément. Si nécessaire, renouveler la session uniquement sur cette copie avec `renew_memory_session.sql`, en conservant l'ancienne intention et le journal. Appliquer les migrations nécessaires uniquement sur la copie.
3. Importer l'archive OCI dans le runtime de qualification, en conservant les anciennes images. Vérifier les digests de manifeste et de configuration ci-dessus, UID 10001, binaire SHA et mounts RO, puis créer les références immuables attendues par `manifest.py`. Vérifier la source épinglée et l'accès au courtier candidat, sans lancer de traitement. Le manifeste de qualification fixe Qwen 4 CPU, retrait sûr et tombe par clé ; il ne change pas la production.
4. Avec le contexte et le namespace privés fournis par l'administrateur, utiliser successivement :

```sh
python3 web/deploy/qualification/long-sirat/execute.py --context "$KUBE_CONTEXT" --namespace "$QUAL_NAMESPACE" --action preflight --resume-existing-job --resume-memory-78
python3 web/deploy/qualification/long-sirat/execute.py --context "$KUBE_CONTEXT" --namespace "$QUAL_NAMESPACE" --action prepare-existing --resume-existing-job --resume-memory-78
python3 web/deploy/qualification/long-sirat/execute.py --context "$KUBE_CONTEXT" --namespace "$QUAL_NAMESPACE" --action verify-existing --resume-existing-job --resume-memory-78
```

Ne pas lancer `run` à ce stade. Vérifier notamment `PASS_PRIVATE_POD_VERIFIED`, la barrière fermée, les 78 checkpoints et l'original, les identités CRI et les journaux distincts. Les tests hors réseau ne remplacent pas ce prévol réel.

5. Avant tout run séparément autorisé : calibrer et activer **sur le seul courtier candidat privé** l'admission mémoire. Le reçu mTLS existant correspond à un seuil 0/0 : l'admission n'est pas active. Mesurer la marge hôte/cgroup, préserver le garde 3,5 Gio et la réactivité des autres services. Vérifier les réservations et phases réelles, le plancher courtier annexe de 10 Gio, le watchdog 11 Gio et le seuil racine convenu ; prévoir arrêt propre et réconciliation. La source reste limitée explicitement à 1 Gio, ce qui ne garantit pas toutes les vidéos 1080p de 2 h.

La reprise longue, la qualité complète et la publication finale restent non qualifiées avec ces images. Aucun déploiement ni activation publique n'est autorisé par ce document.
