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
Aucun appel IA ni projet utilisateur relancé. Correctif non déployé.
