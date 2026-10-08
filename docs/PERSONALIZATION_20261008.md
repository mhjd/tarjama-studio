# Instructions personnelles — 8 octobre 2026

Implémenté sur `web-vps`, sans déploiement et sans appel IA payant.
La demande du propriétaire remplace la décision historique « aucun prompt
personnalisé » pour cet ajout précis : deux compléments personnels, sans édition
ni remplacement des consignes de base.

## Parcours

Compte → Personnalisation (`/compte/personnalisation`). Deux champs distincts :
correction de l’arabe et traduction en français. Exemples concrets dans les
champs, vocabulaire ordinaire, sauvegarde à la sortie du champ uniquement si
modifié. Une navigation ou déconnexion attend la sauvegarde. Les modifications
faites pendant une sauvegarde sont ensuite enregistrées sans être remplacées
par sa réponse. Une erreur conserve la saisie et empêche la navigation ; on peut
réessayer. Chaque champ peut être effacé pour revenir au comportement habituel.
Les textes existants ne sont pas modifiés et aucune génération n’est déclenchée
par la sauvegarde.

## Contrat serveur

- Migration additive `006_personalization.sql`, une ligne par identité
  (`owner_id`), correction et traduction séparées. GET/PUT
  `/api/personalization` derrière authentification et protection CSRF existantes.
  Le client ne choisit pas le propriétaire. Limite : 2 000 caractères et
  8 000 octets par champ, sans caractères de contrôle dangereux.
- Un compte sans préférences, ou avec des champs blancs, conserve exactement
  le texte système et la requête fournisseur précédents. Aucun complément,
  même vide, n’est ajouté. Les fichiers de consignes de base restent inchangés.
- Pour un traitement personnalisé seulement, le worker ajoute le texte
  correspondant après les consignes de base, avec un rappel de leur priorité.
  Le texte est encodé comme une chaîne JSON. Les outils, le modèle, le niveau de
  raisonnement, les délais et le schéma JSON restent identiques. IDs, nombre de
  segments et contenu de sortie sont toujours revalidés par le serveur.
- Le complément est figé dans le champ privé `text_instructions` de l’entrée du
  job à son lancement. Changements ultérieurs, redémarrages et réessais ne
  changent pas les consignes des blocs restants de ce job. Les anciens jobs sans
  ce champ restent standards. Un nouveau traitement prend les nouvelles consignes.
  Pour la correction automatique, le lancement est la mise en file du nettoyage,
  après la transcription, et non la création initiale du projet.
- Ce champ ne fait pas partie des projets ni des jobs renvoyés au navigateur.
  Il reste dans PostgreSQL pour la reprise opérationnelle. La version des blocs
  personnalisés porte le suffixe `+personalized-v1` ; aucune consigne personnelle
  n’est ajoutée aux logs. Internet reste désactivé pour les agents.

Ce mécanisme garantit la séparation des configurations et les contraintes
techniques. Il ne prétend pas garantir qu’un modèle respectera parfaitement une
consigne de style ou qu’une mauvaise consigne personnelle sera sans effet sur la
qualité du texte de son auteur.

## Vérifications

- Suite studio sur PostgreSQL éphémère et réseau Docker interne : 262 résultats
  PASS, aucun FAIL ni SKIP. API privée, absence de configuration, effacement,
  CSRF, requêtes invalides, non-écrasement après erreur, complément approprié,
  reprise du worker sur plusieurs blocs, absence de fuite dans les jobs publics.
- Fournisseur HTTP simulé : requêtes identiques pour instructions vides/blanches ;
  consignes de base conservées en préfixe pour les deux traitements ; aucun autre
  paramètre fournisseur changé. Aucun appel OpenRouter ou Groq.
- Tests cmd/research/references, vet et build backend réussis. TypeScript et
  build Vite réussis ; vérification du prompt de traduction et diff sans erreur.
- Navigateur Chromium : page, sauvegarde, rechargement, sortie directe depuis
  un champ, effacement indépendant, retour au défaut, panne de sauvegarde et
  reprise. Ordinateur 1280 × 960 et viewport Pixel 412 × 915 ; pas un téléphone
  matériel. Trois tests de personnalisation et six régressions navigation/clés
  passent ; décodage complet des deux MP4 vérifié. Vidéos et captures dans `web/review/personalization/`.

Logs serveur : `web/.cache/personalization-validation-20261008/`.
Les preuves antérieures n’ont pas été remplacées. Les fixtures navigateur
utilisent deux comptes synthétiques et une base éphémère, sans clés ni données
utilisateur et sans réseau externe.

## Préparation de mise en service

Aucune recette ou protection de production modifiée. Après autorisation séparée,
conserver la recette effective et le canal YouTube administré, sauvegarder puis
appliquer la migration 006 avant de démarrer les nouvelles images web/worker.
La readiness refuse une base sans cette migration. Ne pas mélanger un frontend
avec personnalisation et un ancien worker qui ignorerait les compléments.
Les changements Internet désactivé et `cleanup-v3` précédemment préparés doivent
également être conservés dans le prochain build.

Retour : conserver la table et les entrées de jobs (migration additive), revenir
aux images compatibles antérieures selon le processus administré. L’ancien
worker ignorera les compléments des jobs personnalisés ; coordonner l’arrêt/reprise
et prévenir les utilisateurs concernés si ce retour est nécessaire. Ne supprimer
ni données personnelles, ni preuves, ni sauvegardes pour effectuer un retour.
