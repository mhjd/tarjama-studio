# Export français et conservation des vidéos une semaine

Décision du propriétaire du 30 septembre 2026, suivie d'une autorisation de
mise en service après tests.

## Parcours

Le téléchargement SRT est proposé uniquement à l'étape Exporter, dans la carte
explicite « Exporter les sous-titres », et uniquement en français. Les étapes
Corriger et Traduire n'affichent plus de téléchargement SRT ni de rubrique
« À propos de la traduction ». Les consignes du modèle et les références
coraniques ne changent pas. L'API historique des SRT arabes reste compatible,
mais n'est plus proposée dans l'interface.

La validation avant export conserve le flush des derniers changements. Le
regroupement S1 français reste commun aux SRT et à la vidéo. Les textes de
relecture ne sont pas regroupés ni réécrits.

## Textes d’accueil et d’authentification

Les slogans et les explications sur l’absence de récupération par email sont
retirés à la demande du propriétaire. L’accueil décrit directement la
transcription, correction, traduction et export ; le formulaire affiche
« Connexion ». Le thème versionné `tarjama-v1` conserve ses formulaires natifs,
son lien de retour et les messages d’erreur. Aucun paramètre OIDC, MFA,
d’inscription ou de récupération de compte ne change.

## Conservation

Sources YouTube, sources importées et rendus exportés : sept jours. Les sources
suivent leur échéance persistée, renouvelée aux points existants de publication
et d'utilisation média ; les exports expirent sept jours après leur succès.
La règle précédente de 24 heures est remplacée. Aucun changement de la rétention
des textes, des sauvegardes ou du corpus. Les traitements actifs restent protégés.
Les imports expirés nécessitent toujours une réimportation ; les vidéos YouTube
restent récupérables pour la lecture ou l'export.

Le champ interne `media_retention_days=7` distingue les nouvelles échéances.
Au premier passage du nettoyage, sous verrou du projet, une échéance historique
de source YouTube est prolongée de six jours puis marquée, une seule fois.
Les imports déjà conservés une semaine ne sont pas prolongés. Une source sans
échéance reçoit la période de grâce habituelle, désormais sept jours pour tous.
Les fichiers déjà supprimés ne sont pas recréés ; aucune IA n'est relancée.
Un fichier encore présent mais âgé de plus d'une semaine reste éligible au
nettoyage. Pas de migration SQL ni d'arrêt particulier pour conversion des dates.

## Vérifications et déploiement

Les tests couvrent la conservation des deux origines et des exports après
25 heures, l'expiration à une semaine, la protection des travaux actifs et des
textes/sauvegardes, la conversion unique des anciennes échéances et la reprise
sans IA. Les tests UI vérifient l'absence des anciennes rubriques dans les deux
étapes de relecture, l'export français seul sur trois largeurs et l'enregistrement
avant téléchargement.

Livraison publique du 30 septembre, révision `c657ab0187c67e07`, six services prêts.
Code de rétention : `b7d1bb3`. Interface publiée : `425c16d` ; les commits suivants
`b7923fc` et `9854073` corrigent uniquement les fixtures/synchronisations des tests.

- Suite Go avec race detector, vet, build TypeScript/Vite : PASS.
- Suite UI initiale : 83/83. Après les retouches de texte : 21 tests ciblés
  passent, trois captures ont nécessité un sélecteur actualisé et un test de
  récupération attend désormais ses requêtes avant fermeture ; recontrôle des
  cinq scénarios concernés : 5/5. Aucun échec restant.
- Keycloak réel isolé : 4/4 (identités, inscription, erreurs, connexion,
  déconnexion, trois formats) et sauvegarde/restauration de la base d’identité.
- Sauvegarde préalable : `pv-job-backup-06b7ddcc`, Succeeded.
- Qualification déployée : `pv-job-preview-check-df022922`, six tests PASS,
  dont empreintes des assets effectivement servis, regroupement S1 et outils.
- Worker : corpus chargé avec un outil, modèle Luna ; pas de nouvel appel IA.

Images effectives, toutes importées et référencées par digest :

| Composant | Image |
|---|---|
| web | `preview.local/atelier/web@sha256:aba39f664a25b5ddf3b1f3262ecdb511181fd507e133ef8b5fe640757601ef92` |
| worker | `preview.local/atelier/web@sha256:c69c5adc4da2de702dadc1ea6165b7c091efc714b80e8151032b13c481045701` |
| Keycloak | `preview.local/atelier/web@sha256:b47507ae79feb7fae25381b8268c5e0f8bccc145a88e2713e34037927eb97d22` |
| qualification | `preview.local/atelier/web@sha256:5f4367fbf2a1ceb790b02fb3f8ae33e7e4ec58d1d15dd2373f57b928f9d8e93e` |

Recette : `web/deploy/preview/active-week-retention-20260930.yml`. Egress,
stockage annexe, budgets de recette et réglages d’identité conservés. Le thème
`tarjama-v1` reste sélectionné ; seules ses chaînes et son pied de page changent.

Limites : tests navigateur effectués sur environnement isolé, pas une nouvelle
connexion publique depuis le Mac. La qualification déployée vérifie le service
web et ses assets depuis le mécanisme administré. Aucun parcours IA facturé ni
export d’un projet utilisateur relancé. Les anciennes vidéos supprimées ne
réapparaissent pas.

Retour arrière applicatif possible vers `4105dbd09a487ec3` avec le mécanisme
administré. Les échéances déjà prolongées restent persistées ; le rollback
ne restaure ni les fichiers expirés ni la base. L’ancienne règle d’expiration
des exports reprendrait à 24 h : ne pas présenter ce retour comme neutre pour
leur conservation.

Les preuves sont dans `web/.cache/week-retention-release-20260930/` ; captures
Keycloak dans `web/.cache/keycloak-test/preview/`.
