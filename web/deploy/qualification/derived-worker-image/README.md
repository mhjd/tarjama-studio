# Qualification privée du worker dans son image complète

Candidate **non exécutée sur K3s ni avec le courtier**. Elle adapte le banc `../derived-pod` sans reconstruire les images. Le sidecar `worker-image` utilise l'image OCI candidate `preview.local/atelier/dubbing-worker@sha256:3b40127480a90c7c93a8fbc12595970d66673f81e2ec5ad55da77b811f53009e`, ses montages et son identité de **test**. Il vérifie le SHA256 de `/usr/local/bin/tarjama`, puis le lance directement avec l'argument `dubbing-worker`. Aucune activation publique.

Le test Go existant attend un processus enfant `/worker/tarjama`. Dans ce banc, un adaptateur fixe à ce chemin demande au contrôleur local du sidecar de lancer le vrai worker. Les deux conteneurs partagent le namespace de processus du pod pour que le contrôleur détecte la mort de l'adaptateur. Lorsque le test envoie SIGKILL à son enfant, le contrôleur envoie SIGKILL au vrai worker et attend sa fin ; une nouvelle instance ne peut démarrer avant cet arrêt. Le journal privé `/journal/worker-image-control.jsonl` enregistre les PID et codes de sortie, `/journal/worker-image.log` les journaux du vrai worker. Le runner exige deux PID distincts, deux sorties `-9` et le marqueur `PASS_PRIVATE_ACTUAL_WORKER_IMAGE_SIGKILL`, en plus des deux marqueurs existants de reprise et d'annulation.

Cette adaptation implique un **court délai de détection** entre la mort de l'adaptateur et le SIGKILL du worker. Le test force l'expiration du bail avant la reprise ; il ne simule pas une panne de nœud et ne prouve pas une interruption exactement simultanée à celle de l'adaptateur. Le contrôleur n'accepte ni chemin ni commande libres ; il écoute seulement sur loopback dans le pod privé. Le namespace de processus partagé augmente la visibilité entre conteneurs : usage strictement réservé à ce pod synthétique, tous UID 10001, jamais à l'atelier.

## Prérequis et commande administrateur

Reprendre les prérequis, secrets, PVC, fixture synthétique 6 s, identité mTLS et configuration PostgreSQL de `../derived-pod/README.md`. Namespace neuf `tts-derived-...` restricted, aucun pod/service/policy préexistant ; `/delivery` strictement RO du courtier **candidat 40007**, `/journal` et `/shared/storage` privés, même fixture épinglée sous le nom prévu par le test. Ne pas monter de bibliothèque utilisateur. Le certificat mTLS doit être à jour. Confirmer l'application réelle de la NetworkPolicy et l'import de l'image worker OCI immuable avec `imagePullPolicy: Never`. Le worker vérifie le chemin `/delivery` RO, l'issuer SQL loopback et le schéma `test_<32 hex>` dans le DSN ; le courtier est fixé à `https://10.42.0.1:40007`.

Le pod ajoute aux ressources du banc précédent un sidecar plafonné à 2 CPU / 1 Gio ; les limites des conteneurs s'additionnent. Qwen et le courtier ont leurs limites séparées. Aucun appel IA payant ; aucun traitement utilisateur. Le pod est borné à 35 min. L'exécuteur ne supprime pas les preuves : conserver pod, schéma, journaux et état du courtier en cas d'échec, y compris `worker-image` et le fichier JSONL, avant tout ACK ou nettoyage non effectué par le test.

Depuis la racine du dépôt, utiliser le contexte et les variables non secrètes préparées pour le banc précédent :

```sh
QUAL_POSTGRES_IMAGE='docker.io/library/postgres:17-alpine@sha256:18cfe3ef5e6815560c98237d6216d1e5119702fb0f3894c8785dd58b8bbe5d73'
python3 web/deploy/qualification/derived-worker-image/execute.py --kubectl-backend k3s --context "$KUBE_CONTEXT" --namespace "$QUAL_NAMESPACE" --schema "$QUAL_SCHEMA" --postgres-image "$QUAL_POSTGRES_IMAGE"
python3 web/deploy/qualification/derived-worker-image/execute.py --kubectl-backend k3s --context "$KUBE_CONTEXT" --namespace "$QUAL_NAMESPACE" --schema "$QUAL_SCHEMA" --postgres-image "$QUAL_POSTGRES_IMAGE" --run
```

La première commande ne crée rien ; la seconde crée le ConfigMap, la policy et le pod. Attendus : `PASS_PRIVATE_API_REAL_MODELS_WORKER_SIGKILL`, `PASS_PRIVATE_REAL_WORKER_CANCEL_AND_PIN_RETIREMENT`, `PASS_PRIVATE_ACTUAL_WORKER_IMAGE_SIGKILL`, deux PID worker distincts et deux arrêts `-9` dans le reçu, premier MP4 accessible avant/pendant/après, second MP4 vérifié et pin retiré. L'exécuteur vérifie les trois marqueurs ; relever séparément les images réellement exécutées, reçus, SHA et tailles. Le binaire `/test` n'est pas reconstruit ; le code de test initial reste au commit `dc597d2`.

## Essais effectués et limites

Les tests hors réseau `python3 -m unittest -v test_controller test_execute` vérifient le manifeste, les bornes, la création ordonnée et le contrôle de deux vrais processus locaux : le premier est tué par SIGKILL avant le démarrage du second, puis le second est lui aussi tué et acquitté. Ils utilisent `sleep` à la place de Qwen/du worker, et une réponse de courtier simulée pour les tests de l'exécuteur. Ils ne qualifient ni le namespace partagé K3s, ni les modèles ou le courtier réel. Le parcours en pod administrateur reste indispensable avant de revendiquer sa réussite.

Le test existant reste fixé à une fixture synthétique de 6 s et à un rendu original `LocalMedia`. Il ne peut pas qualifier une conférence longue ni la synchronisation de bout en bout d'une piste vocale réelle. Voir `docs/DUBBING_WORKER_IMAGE_LONG_NEXT_20261105.md` pour le travail et les besoins encore nécessaires après ce premier résultat.
