# Retours du test indépendant — 1er octobre 2026

## Éléments disponibles

Le propriétaire a transmis le rapport texte complet du test du 30 septembre.
Les captures et le journal restent sur son Mac, hors des fichiers accessibles
sur ce VPS. Le test porte sur le projet `84f6dc504f9f55863c3bbcf8c3c05c25`,
vidéo France 24 de 1 min 54. Aucun traitement de ce projet n’est relancé.

Le rapport démontre le parcours jusqu’au lien High, la conservation des
retouches et les archives. Il ne démontre pas la réception/décodage des fichiers,
le son ou la synchronisation du MP4, ni une reconnexion finale par l’agent.
Ses trois formats sont des dimensions de fenêtre, sans téléphone ni clavier
virtuel. Un accès Mac refusé n’est pas un échec applicatif démontré.

## Correctifs

- Qualité conservée dans la session du navigateur par compte et projet. Sans
  choix mémorisé, la dernière demande d’export de cette génération fournit le
  défaut après chargement des jobs. Aucun secret ou texte n’est ajouté à ce
  stockage. Si le stockage navigateur est interdit, le défaut serveur subsiste.
- Le bouton de création attend le premier chargement des jobs et est désactivé
  pendant tout export actif de la génération, quelle que soit la qualité choisie.
  La qualité du traitement en cours est nommée. Les rendus actuels de l’autre
  qualité restent accessibles avec un lien explicite.
- Le serveur refuse atomiquement un export concurrent d’une autre qualité ou
  version. La même demande peut être répétée sans créer un doublon. Les reprises
  de jobs passent également par cette barrière. Aucune migration SQL.
- Après retouche, l’interface explique qu’un nouveau rendu est nécessaire. La
  comparaison utilise le dernier rendu réussi et la version du texte ; un ancien
  job historique n’entretient pas le message après une création à jour. Les
  rendus périmés ne sont pas présentés comme des téléchargements actuels.
- Le lecteur agrandi mobile réserve moins de hauteur à la vidéo
  (`min(24dvh, 180px)`). Le suivi repositionne le segment après agrandissement ou
  changement des options, après mesure de la hauteur réservée. La suspension
  du suivi pendant saisie, le choix Suivi et les sauts Haut/Bas sont conservés.

## Découpage de relecture et preuves audiovisuelles

Le montant « 45 » / « 000 euros » signalé est un découpage des segments éditables.
Le regroupement S1 d’export est distinct. Cette livraison ne retime pas les
segments et ne conclut pas que ce montant apparaît séparé dans le MP4 : le
fichier exporté du test indépendant n’a pas été examiné. Vérifier ce cas sur le
SRT/MP4 reçu reste utile ; fusionner les champs de relecture n’est pas une
correction sûre sans examiner leurs horodatages et les conséquences de saisie.

## Vérifications

- Tests Go avec détecteur de courses : réussis, dont le nouveau test de
  concurrence entre qualités et de répétition idempotente.
- `go vet` et compilation TypeScript/Vite : réussis.
- Suite navigateur finale : **92 tests réussis (7,6 min)**, dont conservation
  de qualité/état occupé aux trois formats, absence de lien périmé et visibilité
  complète du segment actif sur les deux formats mobiles.
- Sauvegarde/restauration PostgreSQL sur base isolée : contrôle `DO` réussi.
  La session shell a rendu 143 après ces contrôles et le nettoyage des conteneurs ;
  aucun échec de test n’apparaît dans le journal final. Ce statut n’est pas
  présenté comme un code zéro de `make`.
- Captures mobiles examinées : segment actif entièrement au-dessus du lecteur
  agrandi, sans débordement horizontal.

Les premières exécutions ont permis de corriger des sélecteurs de statut devenus
ambigus, un mauvais timecode dans la fixture mobile et le refus trop large de
la répétition idempotente par le nouveau garde-fou. Le journal final correspond
au code corrigé, sans échec de scénario.

Preuves locales : `web/.cache/independent-feedback-20261001/final-tests-2.log`,
`targeted-tests.log`, captures dans `web/frontend/test-results/` et copie
`targeted-ui-results/` dans le dossier de preuves. Les scénarios de navigation
utilisent des jobs simulés ; les tests serveur utilisent PostgreSQL isolé et
les contrôles de rendu existants utilisent des médias synthétiques réels.
Aucun crédit IA consommé.

## Déploiement autorisé — 1er octobre

Le propriétaire autorise la livraison et accepte de laisser la vérification
particulière du découpage « 45 000 euros » en dehors de ce correctif.

- Code testé : `e7d22a8`.
- Recette : `web/deploy/preview/active-export-flow-20261001.yml`, validée et
  planifiée avant activation ; aucune migration ni changement de protections.
- Image API/frontend :
  `preview.local/atelier/web@sha256:3429fbd3df71e0934a9c3b49a32430e59f7615208c660335dae88d425fa8d91d`.
- Worker, egress, Keycloak et qualification : images précédentes vérifiées
  dans Docker et réimportées aux mêmes digests. Le worker n’a pas besoin du
  nouveau garde-fou HTTP ; ses prompts et son modèle restent inchangés.
- Sauvegarde des deux bases avant livraison : `pv-job-backup-ff22d289`, réussie.
- Révision : `0fa38772176fd118`, six services prêts, application publique
  `https://tarjama.runagen.com`.
- Qualification : `pv-job-preview-check-38144af8`, réussie (statut succeeded=1,
  failed=0). Le job configuré contrôle notamment les SHA256 des assets servis,
  le regroupement partagé et la provenance de recherche. Les journaux du
  courtier sont bornés ; la réussite du job est attestée par son statut.
- Retour applicatif possible : `vps-preview rollback atelier --revision
  ca9549d24112a828`, compatible avec cette livraison sans migration. Pas de
  restauration des données implicite ; retour non exécuté.

Preuves complémentaires dans le même dossier : `build-deploy.log`,
`import-*.json`, `backup-run.json`, `status-backup.json`, `validate-deploy.json`,
`plan-deploy.json`, `deploy.json`, `check-run.json`, `status-after-deploy.json`.
Aucun nouveau traitement IA ou projet utilisateur exécuté pour ce déploiement.
