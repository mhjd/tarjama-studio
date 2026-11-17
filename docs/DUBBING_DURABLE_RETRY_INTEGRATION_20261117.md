# Reprise durable des fragments vocaux : candidat applicatif

Ce candidat part de `46d9ee2` et ne change ni recette active, ni migration,
ni service, ni profil du courtier. Il ne contient aucune commande, identité
ou exception de schéma du banc R6. Le doublage public reste désactivé.

## Contrat de reprise

- La prise vocale adaptative possède une clé par feuille. Une interruption
  mémoire du courtier est authentifiée contre la feuille en attente de
  l'arbre enregistré, l'opération distante, le bail, le propriétaire, le
  projet et sa version/génération. L'opération distante doit être terminale,
  sans sortie, puis acquittée avant une nouvelle tentative.
- La chaîne des anciens jetons de reprise est chargée de la base. Seule la
  feuille interrompue reçoit une nouvelle clé ; les feuilles achevées
  conservent leur clé et leur fichier audio. Le domaine de dérivation
  historique reste inchangé parce qu'il entre dans les clés déjà persistées.
- Le résultat attesté conserve sa clé d'artefact avec son nœud. Après un
  crash entre enregistrement et ACK, le worker vérifie cet artefact,
  reprend l'ACK et assemble sans régénérer la voix.
- Les limites existantes de deux tentatives mémoire, d'admission, de pin,
  de bail, de taille/durée et de séparation des tenants restent en place.
  L'annulation explicite et le changement du projet restent bloquants.

## Preuves

Sur PostgreSQL isolé, les tests ciblés vérifient deux interruptions
successives d'une feuille avec une feuille sœur déjà achevée, les deux
ACK/retraits, les trois clés distinctes et la conservation du pin ;
ils refusent une annulation explicite et une version de projet devenue
périmée. Les tests courts vérifient la relecture d'un résultat durable
après crash avant ACK, l'absence de nouvelle synthèse et l'assemblage
WAV de sorties historiques et reprises. Aucun appel modèle n'est lancé.
La compilation de tous les paquets Go et `go vet ./internal/studio`
passent. Ce sont des preuves du contrat applicatif, pas une validation
d'une conférence complète ni de la qualité audio.

## Intégration avant publication

1. Revoir ce diff contre la source de release retenue. Si celle-ci a
   évolué depuis `46d9ee2`, fusionner les huit fichiers applicatifs et
   le test PostgreSQL sans importer les commandes privées de qualification.
2. Tester la migration de la base publique sur copie cohérente, puis
   qualifier le worker avec les profils définitifs et une source longue.
3. Vérifier interruption mémoire réelle, reprise autonome, annulation
   utilisateur, panne après résultat avant ACK, nettoyage, vidéo finale
   et les deux exports complètement décodés. Mesurer le pic mémoire et
   la durée sur la configuration du VPS.
4. Ne préparer une recette de publication qu'après ces preuves, avec
   retour arrière et validation distincte. Ce candidat n'autorise pas
   l'activation du doublage public.
