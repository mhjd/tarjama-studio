# Simplifications proposées — 30 septembre 2026

Statut : **les six propositions sont validées par le propriétaire et implémentées**.

Code : `b10cabe`. Résultats de vérification et déploiement : `docs/UI_SIMPLIFICATION_RELEASE_20260930.md`.

Revue après livraison `c657ab0187c67e07`. Douze captures nouvelles, six étapes, aux largeurs 393 et 1440 px, sur fixtures locales du frontend déployé. Aucun appel IA ni donnée personnelle. Captures et script reproductible : `web/.cache/ui-copy-audit-20260930/`. Galerie autonome : `index.html` dans ce dossier.

## 1. Mes projets

Lisible ; actions secondaires trop présentes.

Déplacer Archiver dans un menu Actions du projet, accessible aussi dans l’éditeur. Remplacer ainsi le grand bloc « Ranger ce projet » au bas des pages de traduction et d’export. Conserver une confirmation distincte pour la suppression définitive.

## 2. Nouvelle vidéo par lien

Formulaire clair ; contexte répété.

Lorsque le formulaire est ouvert, masquer le bouton « Nouvelle vidéo », les filtres et la liste des projets. Conserver un seul titre « Nouvelle vidéo » et un retour vers les projets. La route dédiée existe déjà.

## 3. Import depuis l’appareil

Avertissement utile mais long sur téléphone.

Raccourcir à : « Vidéo conservée 7 jours. Ensuite, réimportez-la pour exporter. Vos textes restent disponibles. » Conserver la limite 1 Go / 3 h et la consigne de garder la page ouverte pendant l’envoi.

## 4. Clés personnelles

Facultatif mais présenté comme une fonction principale ; nom du modèle obsolète.

Placer « Clés API (facultatif) » dans un menu Compte. Introduction : « Utilisez vos propres clés pour vos traitements. » Remplacer « OpenRouter · DeepSeek » par « OpenRouter · correction et traduction ». Le service actif utilise Luna. Garder les liens d’aide, les labels et l’état de chaque clé.

## 5. Relecture

Textes lisibles ; indication d’étape répétée.

Retirer la petite ligne « Relire la traduction » au-dessus du titre du projet, déjà indiquée par les étapes et le titre de section. Même principe pour « Exporter la vidéo » sur l’étape suivante. Conserver les étapes cliquables, les timecodes, le suivi et l’état d’enregistrement.

## 6. Export vidéo et sous-titres

Deux actions bien distinctes ; explications encore répétitives.

Renommer les qualités « Fichier léger » et « Haute qualité », puis retirer le paragraphe explicatif de Low. Raccourcir la rétention à « Vidéo disponible 7 jours. Sous-titres conservés. » Renommer le bouton SRT « Télécharger les sous-titres » : le format est déjà expliqué et le français est la seule langue proposée.

## Limites et informations à préserver

La revue couvre la présentation des six écrans capturés, pas les erreurs réseau, une nouvelle qualification IA, ni les navigateurs mobiles physiques. Pas de certification WCAG. Préserver labels accessibles, confirmations destructives, timecodes, sauvegardes et état du suivi. Ne pas confondre simplification de texte et suppression d’une information utile à une décision.
