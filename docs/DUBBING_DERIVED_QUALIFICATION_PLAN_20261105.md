# Qualification des images dérivées et retour arrière

**Actualisation finale :** les images ont depuis été importées pour qualification, la migration du binaire exact répétée sur copie représentative et le parcours privé web dérivé/modèles réels/worker exact rapporté PASS. Les sections initiales restent l'historique de préparation ; la synthèse actuelle et les limitations sont dans `DUBBING_DERIVED_INACTIVE_RELEASE_20261105.md`.

Préparation hors production. Les images candidates ne sont pas encore fournies ; ne pas interpréter cette fiche comme un résultat de leur qualification. Le contexte `/srv/vps-storage/tts-release-build-20261105/derived-context-aec6a29` est en cours d'utilisation par l'administrateur et n'a pas été modifié. Son manifeste vérifié reste `801bcc8c2acf01dc919bf5e0a2304dc712226216fb45d1a8560ef425e123d3db`. Tout changement applicatif ultérieur impose un nouveau contexte, de nouvelles empreintes et un nouveau build, pas une modification de ce contexte.

## Contrôle hors réseau des images

Après réception des IDs complets des images **locales** construites, vérifier indépendamment les digests manifestes/configurations, la correspondance des archives et l'espace disque. Avec les bases importées et le contexte inchangé, lancer :

```text
python3 web/scripts/qualify-derived-images.py sha256:<ID_IMAGE_WEB> sha256:<ID_IMAGE_WORKER> /srv/vps-storage/tts-release-build-20261105/derived-context-aec6a29
```

Le script n'accepte pas de tags, ne démarre que des conteneurs jetables sans réseau, racine RO et sans capabilities, et ne lit pas de secrets. Il compare les métadonnées de configuration pertinentes avec celles des bases épinglées, les empreintes du binaire et de chaque fichier frontend/S1, refuse fichiers surnuméraires et liens dans ces répertoires, exécute S1 en utilisateur de l'image, et vérifie l'outil coranique et l'empreinte du corpus worker. Il ne modifie ni les images ni le contexte. Il ne qualifie pas le runtime K3s, le contenu d'autres chemins, ni l'absence de vulnérabilités ou de secrets dans les couches héritées. Le script est préparé et sa validation des arguments a été testée ; il n'a pas encore été exécuté sur les images candidates.

Le contrôle compare les identifiants **locaux Docker** avec `docker image inspect`, qui peuvent différer des IDs CRI ou du digest manifeste. Ne pas les confondre. Toute différence de configuration ou d'artefact est un arrêt pour diagnostic, pas une autorisation d'adapter la base automatiquement. Conserver les sorties et empreintes des tests ; ne pas imprimer les variables d'environnement complètes ni de secrets.

## OIDC et web/worker

Tests de code déjà répétés sur PostgreSQL synthétique isolé : `TestOIDCFlowPKCEStateNonceAudienceAndReplay`, `TestOIDCWorkspaceIdentityIsStableAndIssuerScoped`, `TestKeycloakBackchannelLogout`, `TestDubbingRuntimeRequiresExplicitCompleteConfiguration`, migration et disponibilité, PASS. Ces tests utilisent les fixtures locales et ne prouvent pas l'intégration d'une image ou d'un Keycloak réel. Pas d'appel IA payant.

Après vérification des images : lancer dans un environnement **privé isolé** l'API et le worker candidats, PostgreSQL et un fournisseur OIDC/Keycloak de test, avec des secrets de test montés en fichiers. Vérifier inscription/connexion, PKCE, état et nonce, refus d'un callback rejoué ou incorrect, expiration et déconnexion/backchannel, séparation de deux identités et médias ; ne pas toucher au realm, sessions ou comptes publics. Vérifier la disponibilité `readyz`, les routes, le worker normal, la conservation du corpus et les permissions. Pour le doublage, conserver les barrières de qualification et la livraison RO ; sans courtier test qualifié, ne pas activer le flag et consigner le contrôle manquant. Le parcours réel de deux MP4 qualifié précédemment ne valide pas ces images dérivées.

## Migration sur copie restaurée

L'administrateur a déjà répété avec succès `migrate` du binaire `bd8b7a6` sur une restauration cohérente, deux fois et sans changement des empreintes users/projects/jobs. Le binaire candidat `aec6a29` comprend des modifications postérieures ; la répétition avec ce binaire reste distincte. Seule une **nouvelle copie isolée** de la restauration, jamais la source de sauvegarde ni la base active, peut être migrée. L'administrateur doit fournir PostgreSQL jetable, connexion/secret en fichier RO et assurance d'isolement réseau ; ne pas exposer identités ou données dans les journaux.

Comparer avant/après les migrations enregistrées, empreintes et comptes `users`, `projects`, `jobs`, ainsi que tout autre état métier pertinent ; mesurer durée et verrous. Exécuter la commande `migrate` de l'image web candidate deux fois, puis `readyz` via l'API candidate et vérifier que la deuxième exécution est sans effet. Préserver les valeurs et le résultat d'une restauration test ; une comparaison de ces trois tables ne certifie pas toute la base. Ne pas lancer `migrate` sur la production avant instruction distincte.

## Retour arrière : revue avant activation

- Archiver les manifestes, configurations, couches et recette **actuellement actives**, les valeurs de configuration/limites et les dépendances Keycloak, proxy, egress et courtier, ainsi que l'ordre de redémarrage. Protéger les secrets ; ne pas remplacer l'état administrateur par une recette historique.
- Tester sur une copie isolée la compatibilité des anciens binaires avec le schéma migré et les nouveaux états de jobs, y compris reprise ou arrêt des workers et nettoyage des intentions. Les migrations ne sont pas considérées réversibles simplement parce qu'elles sont additives ; ne pas supprimer leurs tables comme « rollback ».
- En cas d'échec pendant une future mise en service, empêcher d'abord les nouvelles demandes de doublage et préserver les intentions, liens, pins, checkpoints et preuves ; arrêter proprement le worker candidat. Revenir aux images et paramètres précédents seulement après confirmation de compatibilité et synchronisation des traitements. Vérifier ensuite santé, connexion, isolement et exports déjà disponibles.
- Une restauration complète de base pourrait écraser les écritures intervenues depuis la sauvegarde ; elle nécessite une procédure de récupération revue avec l'administrateur et ne doit jamais être automatique. Le retour arrière ne doit pas supprimer des projets ni des médias des utilisateurs.

L'activation, l'application de migration sur l'atelier et toute publication publique exigent toujours une instruction distincte. Le plan ne les autorise pas.

## Résultat des candidates `aec6a29`

L'administrateur rapporte un premier build échoué avant toute couche : BuildKit a tenté un `HEAD` vers `preview.local` malgré `--pull=false` et un digest chargé. Le rejeu a utilisé des tags locaux dont les IDs ont été vérifiés et un contexte nommé hors réseau, sans activation. Les images disponibles sont : web `sha256:aa72ecbf6f82f889fae06b9216c5d340fc16a6ea2565ea5769d9b7964de991d4`, worker `sha256:3b40127480a90c7c93a8fbc12595970d66673f81e2ec5ad55da77b811f53009e`.

Le contrôle `qualify-derived-images.py` a réussi sur les deux IDs : configuration héritée, tous les fichiers frontend et S1 attendus sans ancien fichier ni symlink, empreinte du binaire, S1 dans les deux images et corpus/outillage coranique worker inchangés. La commande `migrate` de l'image web a réussi deux fois sur PostgreSQL **synthétique** jetable (17 migrations enregistrées). La commande `dubbing-worker` de l'image worker refuse de démarrer sans opt-in explicite. Ces résultats ne testent ni Keycloak réel, ni export réel, ni migration sur la copie représentative avec ce binaire, ni sécurité complète des couches.

La comparaison `git diff aec6a29 HEAD -- web/backend web/frontend web/dubbing web/deploy/keycloak` est vide au moment de cette qualification. `154de6c` (confirmation terminale des handoffs), `68237e7` (réconciliation VAD) et les correctifs précédents sont des ancêtres de `aec6a29` ; ils sont donc inclus dans le code du contexte, et le binaire dans les deux images a le SHA256 attendu `ee58819e2b2eff175d43fdae07d63704e9e38e71df1e864a84e9e21b6b50a1dc`. Les commits ultérieurs à `aec6a29` ajoutaient uniquement des recettes, tests ou documents, pas de changement applicatif à reconstruire. Cette conclusion doit être recontrôlée sur le commit final choisi ; elle ne remplace pas la qualification de l'image et ne couvre pas d'éventuels changements d'infrastructure.

## Recette BuildKit hors réseau

`web/deploy/qualification/derived/Dockerfile.offline` versionne la recette à contexte nommé `base`, identique aux deux recettes épinglées après leur ligne `FROM`. Ce fichier seul **n'épingle pas la base**. Avant et après un build, vérifier les tags locaux fournis au contexte nommé contre le manifeste/config de l'archive OCI auditée et leur rôle web/worker, ainsi que les SHA du contexte. Un tag est mutable : contrôler également qu'il n'a pas changé durant la construction, sinon écarter la sortie. Conserver en preuves la résolution du contexte, les commandes et digests résultants.

`--network none` contraint les étapes `RUN`, mais ne suffit pas à prouver qu'un résolveur de métadonnées BuildKit n'accède pas au réseau. Utiliser le constructeur réellement isolé et la méthode de contexte nommé qualifiée par l'administrateur ; ne pas supposer qu'un digest local ou `--pull=false` empêche un `HEAD`. La résolution par registre doit être bloquée par les protections du constructeur, sans les élargir. Aucun build ni changement de production n'est autorisé par cette fiche.

## Reçu de migration du binaire candidat

L'administrateur rapporte `tts-dubbing-derived-db-rehearsal.yml ok=3` : sur une nouvelle restauration privée du dump cohérent, le binaire extrait de l'image web `aa72ecbf…`, SHA256 `ee58819e2b2eff175d43fdae07d63704e9e38e71df1e864a84e9e21b6b50a1dc`, a exécuté deux migrations avec succès. Les comptes et empreintes des lignes sont restés inchangés : 10 users, 11 projects, 55 jobs. Base active non modifiée. Rapport privé administrateur non lisible par le compte applicatif ; preuve rapportée, non revérifiée ici. Cela ne démontre pas la compatibilité de retour arrière ni la qualité des autres tables.

## Essai des images candidates avec OIDC et média synthétiques

Les images locales `sha256:aa72ecbf6f82f889fae06b9216c5d340fc16a6ea2565ea5769d9b7964de991d4` et `sha256:3b40127480a90c7c93a8fbc12595970d66673f81e2ec5ad55da77b811f53009e` ont été exécutées dans un réseau Docker interne jetable, même namespace réseau que PostgreSQL jetable, sans accès aux services publics. Récit et scripts synthétiques en espace privé `/srv/vps-storage/tts-release-build-20261105/derived-e2e-aec6a29/`, `result.json` SHA256 `9d93e1f507468cdfc66213b3a0c368c21b66ffba7ec4159c6d0e099f180397c7`. Le réseau, les conteneurs et la base de test ont été retirés après succès ; aucune modification de production.

- API web réelle de l'image candidate : index et JS chargés en HTTP ; avec fournisseur OIDC **synthétique** RSA/RS256 local, redirection d'inscription, PKCE S256 et nonce vérifiés, état invalide et callback rejoué refusés, deux sujets séparés, déconnexion et invalidation de session. Le formulaire d'inscription réel et Keycloak ne sont pas testés ; l'API est en mode test HTTP, donc aucune conclusion sur les cookies HTTPS de production.
- Création d'un projet de test par l'API réelle, puis prise en charge par le vrai worker de l'image candidate. Le service média isolé renvoyait volontairement 503 ; le job `download` est passé en `waiting_provider`. Aucun accès à YouTube, Groq ou OpenRouter ; pas de transcription ni traduction réelles.
- Un segment français synthétique a ensuite été **inséré directement dans la base jetable**, après arrêt du worker. Le SRT français servi par l'image web contient le texte attendu ; une version périmée et un téléchargement depuis l'autre compte sont refusés. Cela ne prouve pas la génération de traduction ni un rendu vidéo de bout en bout par ces images. Le doublage était désactivé et l'API le signalait indisponible.

La recette de revue inactive `web/deploy/qualification/derived/release-candidate-inactive.json` associe les IDs locaux candidats et les manifestes K3s précédents, sans prétendre que les IDs locaux sont des digests CRI/manifeste. Elle n'est pas déployable ; la recette administrateur effective, les références OCI après import, le retour arrière sur copie et les tests Keycloak réel, fournisseur/média et vidéo restent à qualifier. Toute activation ou migration de la production exige une instruction séparée.
