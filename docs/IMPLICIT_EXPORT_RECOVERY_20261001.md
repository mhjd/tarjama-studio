# Récupération implicite à l’export — 1er octobre 2026

La capture du propriétaire montre un bouton « Récupérer la vidéo » distinct de
« Créer la vidéo » pour une source YouTube expirée. Le serveur sait déjà
retélécharger cette source dans le job d’export ; aucune récupération manuelle
préalable n’est nécessaire.

Le panneau de lecteur indisponible est désormais absent de l’export YouTube
inactif. Le bouton principal lance directement l’export et sa récupération
implicite. La progression et les actions du job d’export restent affichées
même lorsque la source n’est pas encore disponible : les masquer avec le panneau
rendrait à nouveau le traitement invisible.

Une récupération explicitement lancée pendant la relecture peut toujours être
visible à l’export : l’export attend son terme, sans nouvelle demande concurrente.
Les imports de fichier expirés gardent la réimportation, car le serveur ne peut
pas récupérer un fichier présent seulement sur l’appareil. Le panneau de
récupération de lecture reste disponible aux étapes de correction/traduction.

Pas de modification serveur, de rétention, de regroupement ou d’identité.
Vérification : compilation TypeScript/Vite réussie et **20 tests Playwright
réussis** (1,4 min), couvrant exports, réouvertures, récupération et densité
mobile. Le nouveau scénario constate un seul POST d’export, aucun appel à
la récupération manuelle et une progression d’export visible avec source expirée.
Preuves : `web/.cache/implicit-export-recovery-20261001/tests.log`.
Aucun appel IA ni projet utilisateur relancé.

## Déploiement autorisé

Code `b7a02f6`, recette `web/deploy/preview/active-implicit-recovery-20261001.yml`.
Validation et plan réussis ; sauvegarde préalable `pv-job-backup-c44f491b` réussie.
Seule l’image web change, avec les empreintes attendues des assets. Worker,
Keycloak, réseau, rétention et volumes conservés ; aucune migration.

Révision `d3526b5cd9653ad8` : six services prêts sur
`https://tarjama.runagen.com`. Qualification configurée `preview-check`
réussie : `pv-job-preview-check-12dcd1f6`, succeeded=1, failed=0.
Les journaux étant bornés, le résultat est attesté par le statut du job.

Image : `preview.local/atelier/web@sha256:6c10eaae8915fb4eb56c5f892aa3d39331d304b2374c5236b9c8d5bb520acb0e`.
JS servi attendu : `/assets/index-DnTrbnP_.js`, SHA256
`12bc57a1f62c6f0ff382182cbf18331178c48149195247d204fb10533d7e1d04`.
Preuves dans le même dossier de cache : `backup-run.json`, `status-backup.json`,
`import.json`, `assets.sha256`, `validate.json`, `plan.json`, `deploy.json`,
`check-run.json`, `status-after.json`.

Retour applicatif sans migration : `vps-preview rollback atelier --revision
0fa38772176fd118` (non exécuté ; ne restaure pas les données).
