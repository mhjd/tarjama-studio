# Simplification de l’interface — 30 septembre 2026

Le propriétaire a validé les six propositions de `UI_COPY_AUDIT_20260930.md`
et autorisé leur déploiement. Code applicatif : `b10cabe`.

## Comportement

- Les cartes des projets ont un bouton « Actions » qui ouvre l’archivage ou la
  restauration. Dans l’éditeur, le même bouton se trouve en haut, à côté du
  retour vers les projets. Le grand bloc d’archivage en bas est retiré.
- La suppression définitive est disponible dans les actions de l’éditeur,
  avec un dialogue natif distinct. Le focus initial est sur « Garder le projet » ;
  Échap annule et rend le focus au bouton Actions. Une erreur de suppression est
  affichée dans le dialogue ; l’utilisateur peut annuler sans perdre ses textes.
- `/projets/nouveau` affiche uniquement le formulaire et le retour aux projets.
  Un seul titre, pas de liste, de filtres ou de second bouton de création.
- L’import conserve les limites 1 Go / 3 h et la consigne de garder la page
  ouverte pendant l’envoi. La notice de rétention tient en trois phrases courtes.
- « Compte » regroupe « Clés API (facultatif) » et « Déconnexion ». Les clés
  gardent leur route, leur état, leur saisie masquée et leurs liens d’aide.
  OpenRouter est présenté par son usage, correction et traduction, sans nom
  de modèle obsolète. Les fournisseurs et le modèle actif ne changent pas.
- Les petits titres d’étape au-dessus du titre du projet sont retirés. Le menu
  des quatre étapes, la progression des traitements, l’enregistrement, le suivi,
  les timecodes et les champs de relecture restent explicites.
- L’export propose « Fichier léger » et « Haute qualité ». Les valeurs transmises
  restent `low` et `high`. La notice est « Vidéo disponible 7 jours. Sous-titres
  conservés. » Le bouton SRT est « Télécharger les sous-titres ».

Les menus sont des disclosures avec boutons natifs, accessibles par Tab/Entrée,
avec `aria-expanded`, fermeture au clic extérieur, à la sortie du focus et par
Échap. Ils n’adoptent pas le rôle ARIA menu qui imposerait une navigation dédiée
aux flèches. Les cibles tactiles ont une hauteur minimale de 44 px.

Le passage vers une autre page, la déconnexion, l’archivage et la suppression
conservent l’attente des sauvegardes existantes. Ni schéma de base, ni rétention,
ni regroupement des sous-titres, ni protection réseau/identité ne changent.

## Vérifications

- Suite complète `make web-test` : succès, tests Go avec détecteur de courses,
  analyse statique, compilation TypeScript/Vite, 87 tests Playwright et contrôle
  sauvegarde/restauration PostgreSQL sur base isolée.
- Keycloak isolé : 4 tests navigateur réussis, configuration native du profil
  validée et sauvegarde/restauration de la base identité validée.
- Captures examinées sur mobile et ordinateur ; export vidéo et SRT visibles
  dans deux cartes distinctes. Tests supplémentaires des menus au clavier et
  de la suppression (annulation, erreur serveur et conservation des brouillons).
- Sauvegarde avant déploiement : `pv-job-backup-75208ee2`, réussie.
- Recette : `web/deploy/preview/active-simplified-ui-20260930.yml` ; validation
  et plan réussis avant activation. Aucun changement de schéma ni migration.
- Image web :
  `preview.local/atelier/web@sha256:85fc83d1005dee6b12ac821d0b591e2a8b3622fb79b51214f3a41fdec14f54ca`.
- Déploiement : révision `ca9549d24112a828`, six services prêts sur
  `https://tarjama.runagen.com`. Les autres images et la configuration publique
  administrateur sont conservées. Le premier démarrage web attend la découverte
  OIDC pendant le redémarrage Keycloak ; le redémarrage automatique a rétabli
  la disponibilité sans seconde activation.
- Qualification déployée : `pv-job-preview-check-f7730fc7`, réussie,
  six tests (empreintes des fichiers frontend servis, regroupement S1,
  formats partagés, annulation/échappement et provenance de recherche).

Preuves dans `web/.cache/ui-simplification-release-20260930/`.
La qualification déployée vérifie les services internes et les fichiers servis ;
elle ne remplace pas un nouveau parcours personnel depuis le Mac.
Les tests métier et navigateur utilisent des données synthétiques ; aucun appel
IA facturé ni export d’un projet utilisateur n’est relancé pour cette livraison.
