# Qualification des images dérivées et retour arrière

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
