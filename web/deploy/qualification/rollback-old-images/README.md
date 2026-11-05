# Qualification privée des anciennes images après migration

Scénario Docker synthétique, sans accès à l'atelier ni réseau externe. Il ne déploie rien sur Kubernetes. Le script utilise uniquement les images locales exactes indiquées ci-dessous, sans pull ; aucune clé utilisateur, aucun fournisseur distant, aucun média utilisateur et aucun appel IA payant.

## Démarche et limite de la copie

Le script crée un PostgreSQL 17 jetable et **vide**, applique la migration du binaire candidat, y insère un compte et un projet synthétiques avec un segment, puis crée une seconde base par copie PostgreSQL de cette première base déjà migrée. Les anciennes images web et worker sont démarrées sur **cette copie synthétique**. Aucun dump réel n'est lu, aucune tâche existante d'utilisateur n'est chargée ou exécutée. Ce n'est donc pas un essai sur la restauration représentative privée conservée par l'administrateur ; il complète le test de migration de cette restauration sans le remplacer.

Le test vérifie `readyz`, une connexion via un fournisseur OIDC **synthétique**, le refus d'état incorrect et de callback rejoué, la lecture du projet et de son segment préexistants, la création puis lecture d'un nouveau projet, l'isolation d'un second compte et la déconnexion. Le worker réel de l'ancienne image prend le job ordinaire de téléchargement et appelle un service média simulé qui renvoie volontairement 503 ; le job passe en `waiting_provider`. Il n'y a ni téléchargement YouTube, ni transcription, ni traduction, ni export réel. Le `503` et la mise en attente sont le résultat attendu, pas un téléchargement réussi.

Tous les conteneurs rejoignent le seul namespace réseau d'un conteneur PostgreSQL créé avec `--network=none`, qui ne possède que loopback. Les URLs app, OIDC, média et PostgreSQL sont des constantes loopback ; le lien YouTube synthétique est une donnée de projet et ne peut pas être contacté. Les bases sont en tmpfs, les identifiants et la clé sont synthétiques et publiés dans le script. Chaque conteneur a ses limites CPU/mémoire ; le stockage applicatif utilise un tmpfs plafonné à 4 Gio pour satisfaire le contrôle `statfs`, sans préallocation, et les conteneurs restent chacun limités à 512 Mio ou moins. Le délai de test réseau local est borné et le driver à 120 s. Le pic total de ressources n'est pas une limite globale de 512 Mio ; vérifier la marge disponible avant l'essai.

## Images et exécution

Vérifier que le daemon Docker local dispose déjà des images ; `--pull=never` est imposé. Les images anciennes sont utilisées par leurs digests OCI exacts :

- Web : `preview.local/atelier/web@sha256:6c10eaae8915fb4eb56c5f892aa3d39331d304b2374c5236b9c8d5bb520acb0e` ; binaire SHA256 `64b9a64f8db04fa44639dfabfe89bb05f3c256350167ea844caa2a7e367c51d4`.
- Worker : `preview.local/atelier/web@sha256:04ebb99ade53f09d3c11ad190707fb4bb2a1ac49d8133bc2235516d72ba5d88a` ; binaire SHA256 `202141bb96cbc09d0c111fe76fc90a751800d908be0f3f46b1d5f27a876ee718`.
- Migration candidate : image locale `sha256:aa72ecbf6f82f889fae06b9216c5d340fc16a6ea2565ea5769d9b7964de991d4`, binaire SHA256 `ee58819e2b2eff175d43fdae07d63704e9e38e71df1e864a84e9e21b6b50a1dc`.
- Banc Node : `sha256:9e5f9068efe6ea73e71e00b32467a9e8300affccb9e731a92c12c1058d8ff98d`. PostgreSQL : `sha256:18cfe3ef5e6815560c98237d6216d1e5119702fb0f3894c8785dd58b8bbe5d73`.

Depuis la racine du dépôt :

```sh
python3 web/deploy/qualification/rollback-old-images/qualify.py
python3 web/deploy/qualification/rollback-old-images/qualify.py --execute --keep-on-failure
```

La première commande vérifie les images et empreintes des trois binaires par conteneurs jetables sans réseau ; elle ne démarre pas le parcours. La seconde répète ces vérifications puis lance le banc. Marqueur de réussite : `PASS_OLD_IMAGES_MIGRATED_COPY_SYNTHETIC_WORKER`. Les conteneurs synthétiques sont retirés après succès. Avec `--keep-on-failure`, ils sont arrêtés et conservés après échec pour inspection des journaux ; l'arrêt efface leur base en tmpfs, donc il ne conserve pas la base comme preuve. Sans cette option, ils sont retirés en échec aussi. Le script ne supprime jamais d'autres conteneurs ni volumes.

## Résultat local et limites

Le scénario final a été lancé localement avec ces images le 5 novembre 2026 et a émis `PASS_OLD_IMAGES_MIGRATED_COPY_SYNTHETIC_WORKER`. Les conteneurs synthétiques ont été retirés. Cela démontre le comportement de ces images Docker sur cette copie synthétique, pas leur comportement complet dans K3s ni sur la copie représentative administrateur. L'authentification réelle Keycloak, les cookies HTTPS, les médias, les projets et jobs réels, les états actifs de doublage, le comportement d'un fournisseur réussi, les migrations supplémentaires, les pannes et le retour arrière opérationnel restent non qualifiés. Aucune publication ni migration de production n'est autorisée par cette fiche.

## Variante images candidates

Le script distinct `qualify-candidate.py` réutilise le même banc, mais lance réellement l'image web Docker `sha256:aa72ecbf6f82f889fae06b9216c5d340fc16a6ea2565ea5769d9b7964de991d4` et l'image worker Docker `sha256:3b40127480a90c7c93a8fbc12595970d66673f81e2ec5ad55da77b811f53009e`, chacune vérifiée pour le binaire SHA256 `ee58819e2b2eff175d43fdae07d63704e9e38e71df1e864a84e9e21b6b50a1dc`. L'alias OCI du worker `preview.local/atelier/dubbing-worker@sha256:3b40127480a90c7c93a8fbc12595970d66673f81e2ec5ad55da77b811f53009e` a été qualifié séparément dans K3s par l'administrateur ; il n'est pas résolu par le démon Docker local, qui utilise donc l'ID d'image Docker correspondant. L'équivalence de l'alias OCI est une information rapportée par l'administrateur, non revérifiée par ce script Docker.

```sh
python3 web/deploy/qualification/rollback-old-images/qualify-candidate.py
python3 web/deploy/qualification/rollback-old-images/qualify-candidate.py --execute
```

Marqueur : `PASS_CANDIDATE_WEB_WORKER_SYNTHETIC_503`. Le scénario a réussi localement le 5 novembre 2026 ; le worker candidat a appelé le média simulé et le job a atteint `waiting_provider`. Les conteneurs nommés sont supprimés après succès et échec ; leurs données synthétiques en tmpfs sont éphémères. Aucun travail de doublage n'est lancé. Ce résultat teste le worker métier ordinaire dans son image réelle, pas `dubbing-worker`, le courtier permanent, Keycloak réel, une vidéo réelle ou un traitement IA.
