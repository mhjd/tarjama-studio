# Banc privé : API dérivée et worker de qualification

Ce banc est une **candidate à exécuter par l'administrateur**, pas une release ni une activation publique. `manifest.py` produit un ConfigMap, une NetworkPolicy et un pod ; `execute.py` vérifie les prérequis puis, uniquement avec `--run`, les crée. Il ne supprime aucune ressource. Aucun code ne contacte le cluster pendant le rendu du manifeste ou les tests unitaires.

## Préparer, sans toucher à atelier

- Créer un namespace **neuf**, nommé `tts-derived-` suivi de 8 à 20 caractères minuscules alphanumériques, avec label `pod-security.kubernetes.io/enforce=restricted`. Aucun pod, service ou NetworkPolicy ne doit préexister ; les policies sont additives. Vérifier que le CNI applique réellement les NetworkPolicy, notamment vers l'hôte. Le seul egress demandé est TCP `10.42.0.1:40007`, courtier candidat, jamais celui de production. Aucun ingress ni token de service account. Pas de `hostNetwork`.
- Vérifier sur le nœud ciblé et dans le runtime les images locales web `docker.io/library/tarjama-web:dubbing-candidate-aec6a29` (ID `sha256:aa72ecbf6f82f889fae06b9216c5d340fc16a6ea2565ea5769d9b7964de991d4`) et test `docker.io/library/tarjama-dubbing-tests:derived-api-worker-dc597d2` (ID `sha256:9e5f9068efe6ea73e71e00b32467a9e8300affccb9e731a92c12c1058d8ff98d`). `imagePullPolicy: Never` évite tout pull ; les tags restent mutables et le précontrôle **ne vérifie pas** leur contenu CRI. Fixer si nécessaire l'ordonnancement au nœud vérifié par les mécanismes administrés. Le pod contrôle le SHA du binaire web, du binaire worker et du test.
- Fournir aussi une image PostgreSQL locale compatible non-root, avec son **digest immuable** complet ; elle démarre avec UID/GID 10001, `PGDATA=/pg/data` sur `emptyDir`, sans port réseau autre que loopback. La base est jetable et son état disparaît à la suppression du pod : exporter une copie privée avant suppression si nécessaire aux preuves.
- Précréer dans ce namespace les PVC `derived-delivery` (seul le répertoire scellé du courtier candidat, montage RO), `derived-journal` (privé writable UID/GID 10001, au moins 512 Mio) et `derived-storage` (vide, privé writable UID/GID 10001, au moins 3 Gio libres constatés par `statfs`). Ne jamais monter la bibliothèque ni un volume applicatif réel. Les PVC doivent être `Bound`. L'administrateur vérifie leur provenance ; le précontrôle ne la déduit pas de leur nom. Les données de journal et de stockage restent conservées jusqu'à inventaire.
- Précréer les secrets *synthétiques* ci-dessous. Utiliser un secret Kubernetes privé pour le test, jamais un secret de production. Le certificat serveur mTLS doit être valide pour l'adresse 10.42.0.1 et l'identité doit être celle du courtier candidat. Les fichiers sont montés RO, mode 0440, `fsGroup=10001`.

| Secret | Clés attendues |
| --- | --- |
| `derived-app` | `postgres-password`, `database-url`, `test-database-url`, `encryption-key`, `oidc-client-secret` |
| `derived-oidc` | `tls.crt`, `tls.key` |
| `derived-mtls` | `token`, `server.crt`, `client.crt`, `client.key` |
| `derived-fixture` | `source.mp4` |

`postgres-password` est un mot de passe aléatoire réservé à cet essai ; le compte et la base sont `qualification`. Les deux URL PostgreSQL doivent viser strictement `127.0.0.1`, la même base `/qualification` et les mêmes identifiants. `database-url` ajoute `search_path=test_<32 chiffres hexadécimaux>` ; `test-database-url` est l'URL de base sans schéma prédéfini. Le runner vérifie les deux cibles sans afficher les valeurs. Le schéma doit être inédit : le test le crée et y applique ses migrations. `encryption-key` est une clé aléatoire de 32 octets encodée en base64, et `oidc-client-secret` un secret synthétique arbitraire.

`derived-oidc` contient un certificat autosigné de qualification avec SAN IP `127.0.0.1` et sa clé privée. Il est utilisé uniquement sur `127.0.0.1:18443` et vérifié comme CA par l'image web. L'issuer implémente **uniquement la découverte** ; il ne sait connecter aucun utilisateur. Les sessions sont créées directement en base de test. Aucun TLS n'est désactivé.

`source.mp4` est la fixture synthétique de 6 s, 228806 octets, SHA256 `e526c9dfae9551a6d4bb9a3544d8b2b3ae10baa9e9ffdac3c9a4bcfbf2d31701` ; la même fixture doit être préalablement copiée dans la bibliothèque privée du pin candidat sous le nom `aabbccddeeff00112233445566778899.mp4`. Le runner vérifie taille et SHA avant le test. Le courtier candidat doit proposer les profils réels, handoffs et `retire-safe-v1` qualifiés ; aucun appel IA payant n'est nécessaire.

## Commande exacte

Depuis la racine du dépôt au commit indiqué dans la passation, définir `KUBE_CONTEXT`, `QUAL_NAMESPACE` et `QUAL_SCHEMA` selon les prérequis ci-dessus. Aucun de ces paramètres ne contient de secret ; ne pas fournir d'URL ou de mot de passe dans la ligne de commande. L'administrateur indique avoir importé l'image PostgreSQL suivante ; vérifier sa référence effective dans le runtime du nœud avant usage :

```sh
QUAL_POSTGRES_IMAGE='docker.io/library/postgres:17-alpine@sha256:18cfe3ef5e6815560c98237d6216d1e5119702fb0f3894c8785dd58b8bbe5d73'
```

```sh
python3 web/deploy/qualification/derived-pod/execute.py --kubectl-backend k3s --context "$KUBE_CONTEXT" --namespace "$QUAL_NAMESPACE" --schema "$QUAL_SCHEMA" --postgres-image "$QUAL_POSTGRES_IMAGE"
python3 web/deploy/qualification/derived-pod/execute.py --kubectl-backend k3s --context "$KUBE_CONTEXT" --namespace "$QUAL_NAMESPACE" --schema "$QUAL_SCHEMA" --postgres-image "$QUAL_POSTGRES_IMAGE" --run
```

Sur ce VPS, `--kubectl-backend k3s` utilise `k3s kubectl` sans shell. L'option `--kubectl-backend kubectl` (par défaut) reste disponible sur une machine disposant de `kubectl` autonome. La première commande est un précontrôle en lecture seule. La seconde le répète puis crée, dans cet ordre, le ConfigMap, la policy et le pod. Elle attend le conteneur `runner`, montre son journal et retourne son code. En cas d'échec, de refus ou de timeout, conserver le namespace, la base éphémère, les volumes, les journaux et l'état du courtier pour diagnostic avant toute suppression. Inspecter aussi les journaux `web`, `postgres`, `issuer` et les événements du pod. La durée du pod est bornée à 35 min, celle du test à 30 min. Les limites sont 2 CPU / 1 Gio pour le runner, 1 CPU / 512 Mio pour chacun de web et PostgreSQL et 250 millicpu / 128 Mio pour l'issuer ; le courtier et Qwen gardent leurs propres quotas. La mémoire totale du pod n'est donc pas limitée à 1 Gio.

Attendus : `PASS_PRIVATE_API_REAL_MODELS_WORKER_SIGKILL` et `PASS_PRIVATE_REAL_WORKER_CANCEL_AND_PIN_RETIREMENT`, empreintes et taille du second MP4, premier MP4 disponible avant/pendant/après, pin et handoffs inventoriés. Le premier rendu est effectué par `LocalMedia` dans l'image de test ; le binaire worker est celui des images candidates, exécuté dans l'image de test, pas dans l'image worker finale. Le bail est expiré artificiellement. Le proxy de test réécrit l'Origin, les sessions sont injectées en base. Aucun de ces points ne qualifie Keycloak, les protections navigateur, une panne de nœud ou une conférence longue. Aucune preuve de réussite ne doit être revendiquée avant exécution.

Tests hors cluster : `python3 -m unittest -v test_manifest` dans ce dossier ; `python3 manifest.py --namespace ... --schema ... --postgres-image ...` émet le manifeste JSON sans l'appliquer. Le serveur OIDC HTTPS a été testé localement avec une CA synthétique et validation TLS. La création Kubernetes et le parcours modèle restent à qualifier par l'administrateur.
