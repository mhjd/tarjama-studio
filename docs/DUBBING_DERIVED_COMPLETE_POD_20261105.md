# Proposition de parcours complet privé avec l'image web dérivée

Cette fiche prépare une qualification administrateur ; **elle n'a pas été exécutée** et n'autorise ni déploiement ni activation publics. Le compte applicatif local n'a pas accès à la bibliothèque du pin ni au PV `/delivery`, et ne doit pas contourner ces restrictions. Le courtier candidat et ses identités sont administrés séparément.

## Images et montage

- Sidecar API : image web dérivée localement identifiée `sha256:aa72ecbf6f82f889fae06b9216c5d340fc16a6ea2565ea5769d9b7964de991d4`. Utiliser son équivalent OCI/CRI vérifié, sans supposer que l'ID Docker local est son digest manifeste Kubernetes.
- Lanceur de test : image locale `tarjama-dubbing-tests:derived-api-worker-dc597d2`, ID `sha256:9e5f9068efe6ea73e71e00b32467a9e8300affccb9e731a92c12c1058d8ff98d`. Archive privée annexe `/srv/vps-storage/tts-release-build-20261105/derived-api-worker-dc597d2.tar.gz`, 436 518 673 octets, SHA256 `0bf3ddbd2678b11815b235313f882841a855efd012c6178f6661b4525b97b8ed`, mode 0600. Vérifier avant/après import. Elle contient `/worker/tarjama` SHA256 `ee58819e2b2eff175d43fdae07d63704e9e38e71df1e864a84e9e21b6b50a1dc`, identique au binaire inspecté dans les deux images dérivées ; `/test` SHA256 `3f5bbd951a54e73d6b16c3e8909ba33e0b6f207e12bdd5446e2126c64cd6e23f`, code de test `dc597d2`.
- Le binaire worker est exécuté dans l'image de qualification, **pas dans le système de fichiers de l'image worker dérivée**. Le contrôle préalable des chemins, configuration, corpus et binaire de cette dernière a passé séparément ; cet essai ne remplace pas un parcours dans son environnement exact.
- PostgreSQL jetable en sidecar loopback, réseau privé uniquement, source MP4 synthétique de 6 s et courtier candidat mTLS 40007 avec tous les profils réels. Les mêmes contraintes UID/GID 10001, racine RO, capabilities retirées, PV `/delivery` RO et identité de test que `DUBBING_REAL_COMMAND_POD_20261105.md` s'appliquent. Aucun lien avec la bibliothèque utilisateur ni le realm public.

## Point de démarrage API

L'image candidate courante n'expose pas les commutateurs internes de qualification en mode `test`. Pour permettre à la **seule API isolée** d'accepter le doublage durant cet essai, le sidecar doit fonctionner en mode `production` avec `TARJAMA_DUBBING_RELEASE_ENABLED=1`, tout en restant exclusivement sur le réseau privé du pod : ceci ne doit jamais être appliqué à l'API publique. Il faut un fournisseur de découverte OIDC **synthétique HTTPS** sur loopback avec certificat de test validé par la CA montée ; il n'est utilisé qu'au démarrage, car les sessions de l'essai sont créées directement dans PostgreSQL jetable. Ne pas rediriger vers Keycloak public ni désactiver TLS. Ce parcours ne qualifie ni la connexion ni l'inscription Keycloak.

Réglages du sidecar web : `APP_MODE=production`, `LISTEN_ADDR=127.0.0.1:18100`, `PUBLIC_ORIGIN=https://tarjama.test`, `OIDC_ISSUER=<issuer HTTPS synthétique sur loopback>`, `OIDC_CLIENT_ID=<client synthétique>`, `OIDC_CLIENT_SECRET_FILE=<secret synthétique RO>`, `DATABASE_URL_FILE=<secret PostgreSQL isolé RO>`, `ENCRYPTION_KEY_FILE=<clé synthétique RO>`, `STORAGE_DIR=/shared/storage`, `TARJAMA_DUBBING_RELEASE_ENABLED=1` et `TARJAMA_DUBBING_VIDEO_DELIVERY_ROOT=/delivery`. Le certificat d'issuer doit être reconnu par l'image sans altérer ses protections. Ne pas configurer de clé IA ou connexion vers des fournisseurs réels.

L'API et le test doivent partager `/shared/storage` writable, séparé de tout volume atelier, avec au moins 3 Gio disponibles à statfs pour la réserve applicative, et `/delivery` strictement RO. Une seule base PostgreSQL jetable ; le schéma fixe doit être inédit, de forme `test_` suivi de 32 chiffres hexadécimaux minuscules. Le sidecar utilise ce schéma comme `search_path` dans son DSN secret ; le test crée ensuite le schéma et y applique ses migrations. L'API peut attendre sa création pour les premières requêtes. Le test refuse un schéma non conforme ou préexistant. Une empreinte des binaires du sidecar et du lanceur doit être vérifiée avant toute exécution.

## Variables du test et comportement

Reprendre toutes les variables, fixture, mTLS, `/journal` privé, limites CPU/mémoire/temps et commande de `DUBBING_REAL_COMMAND_POD_20261105.md`, avec en plus :

```text
TARJAMA_INTEGRATED_EXTERNAL_API=http://127.0.0.1:18100
TARJAMA_INTEGRATED_FIXED_SCHEMA=test_<32 chiffres hexadécimaux minuscules>
TARJAMA_INTEGRATED_SHARED_STORAGE=/shared/storage
TARJAMA_INTEGRATED_REAL_COMMAND=1
TARJAMA_INTEGRATED_WORKER_BIN=/worker/tarjama
TARJAMA_INTEGRATED_CANCEL=1
TARJAMA_DUBBING_SAFE_PIN_RETIREMENT=1
```

Le `TEST_DATABASE_URL` doit viser PostgreSQL sidecar via `127.0.0.1` et être injecté par secret. Le test impose cette adresse et ce schéma pour son enfant ; il ne journalise pas le DSN. Le proxy de test remplace l'en-tête Origin par `https://tarjama.test` pour l'API en mode production : il ne valide donc pas les protections Origin du navigateur. Les sessions proviennent de la base jetable, pas d'une connexion OIDC. Le flag doublage ne doit exister **que dans l'API privée de cet essai**.

Le test vérifie le premier MP4 réel via l'image web dérivée avant, pendant et après le doublage ; l'original est encodé par `LocalMedia` dans le lanceur de qualification, pas par le worker média de production. Il démarre la vraie commande Go, synthèse Qwen et alignement Whisper réels, SIGKILL puis reprise après expiration de bail forcée, vérifie la publication et le téléchargement du second fichier, puis lance une courte synthèse séparée, l'annule et attend le retrait du job et du pin. Temps maximal test 30 minutes ; pas de conférence longue ni d'appel IA distant. Le test journalise les identifiants opaques, conserve le schéma et les sorties privées, y compris en échec.

Conserver diagnostics et état du courtier avant tout ACK/nettoyage si une phase échoue. Le test exerce un chemin court uniquement ; il ne qualifie pas tous les points de panne, l'expérience Keycloak ou la qualité perceptive. Les images locales de production ne sont ni remplacées ni activées.

## Etat réel de préparation de release

Le manifeste `web/deploy/qualification/derived/release-candidate-inactive.json` est un inventaire pour revue, pas une recette K3s déployable. Les IDs candidats disponibles sont des IDs Docker locaux et n'établissent pas leur digest manifeste/CRI après import. La recette administrateur actuelle, les montages de livraison et de checkpoints, les services/politiques et secrets nécessaires à une mise en service réelle ne sont pas tous accessibles dans ce périmètre. Une recette vraiment déployable et un retour arrière vérifié doivent être composés avec l'administrateur à partir de cet état effectif, puis répétés sur copie ; il serait dangereux de présenter une recette historique comme prête. Les étapes de retour arrière sont dans `DUBBING_DERIVED_QUALIFICATION_PLAN_20261105.md` et ne constituent pas une validation opérationnelle.
