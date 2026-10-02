# Intervention administrateur complète autorisée — 2 octobre 2026

## Accord du propriétaire

Le propriétaire a demandé pourquoi les essais tardaient et a approuvé, par
« okay vasy », la proposition suivante : une intervention administrateur complète
regroupant installation/qualification du filtre dédié, observation limitée de
BotGuard puis essai réel de téléchargement audio+vidéo, avec arrêt et compte rendu
en cas de blocage. Cet accord remplace les attentes d'accords séparés pour ces
étapes de qualification uniquement. Il n'autorise pas une bascule en production,
un élargissement du filtre partagé ou la suppression des protections.

Cette consigne est préparée dans le dépôt ; elle n'a pas été envoyée automatiquement
à un agent administrateur. Aucun essai réseau n'a été lancé par Tarjama.

## Consigne à transmettre

Réalise maintenant l'intervention complète de qualification BgUtils, autorisée
par le propriétaire le2octobre, sans nouvelle demande pour chaque sous-étape.

Lis ces deux passations :

- `/home/codex/.tarjama-youtube-admin-20261001/BGUTILS_BROKER_RESULT.md` ;
- `/home/codex/projects/tarjama-studio/docs/YOUTUBE_BGUTIL_OBSERVATION_20261001.md`,
  source applicative commit2dc3b9d.

Candidate finale importée :
`preview.local/atelier/media@sha256:14859b35ca24578b4a9814cc170443aba2e878fe6a8bb598fa4026b61db56e24`.
Docker ID :
`sha256:f762458989cab0e36072860759eed556351adff478452bd66a64701f98086923`.
Ne pas utiliser les candidates antérieures ou le tag local mutable.

Dans cette même intervention :

1. Finalise le filtre/relais dédié, notamment la borne DNS. Installe et vérifie
   son confinement et son accès exclusif au profil administrateur candidat.
   Conserve proxy WARP obligatoire, TLS, destinations publiques épinglées,
   limites et protections du contrat. Aucun changement au filtre Tarjama partagé.
2. Qualifie la collecte de l'output observation.json, puis lance une observation
   réseau limitée avec la commande fixe sans arguments :
   `/usr/local/yt-dlp/bin/python3 /app/admin/bgutil-observe.py`.
   Elle s'arrête avant de récupérer l'interpréteur : pas de média ni token.
3. Si un hôte est obtenu, examine le nom exact et sa justification pendant
   l'intervention. Tu es autorisé à l'ajouter au seul filtre candidat après cette
   revue, ainsi que jnn-pa.googleapis.com:443 pour l'essai complet. Aucun wildcard
   Google/gstatic, aucun ajout automatique à partir de réponses distantes et
   aucun accès à www.google.com/sorry. Si le besoin dépasse ce périmètre, arrête
   et rapporte le blocage précis.
4. Lance un véritable essai audio+vidéo sur
   `https://www.youtube.com/watch?v=b1MKJ5gHig0`, en utilisant le collecteur fixe
   `/usr/local/yt-dlp/bin/python3 /app/admin/bgutil-collector.py` et les arguments
   exacts validés par le wrapper. Si ce premier parcours réussit, effectue une
   confirmation sur Sirat `https://www.youtube.com/watch?v=YuV8IY-Bgoc`.
   Pas de boucle de réessais externes, d'appel IA ou d'export utilisateur.
5. Vérifie que le résultat final comporte son et image, ainsi que durée,
   empreinte et décodage au début/milieu/fin. Conserve les diagnostics filtrés
   et les outputs avant ACK, puis nettoie les opérations temporaires. Ne
   journalise aucun token, binding, challenge, corps, cookie ou cache, même
   sous forme d'empreinte.

Garde le profil de production, les recettes et les données utilisateur inchangés.
L'autorisation porte sur l'environnement administrateur de qualification : aucune
bascule applicative implicite. Sur échec, conserve les diagnostics avant ACK et
termine avec la cause observée, les inconnues et la proposition concrète suivante,
sans contourner les restrictions.

Retour attendu : résultat réel audio+vidéo, destinations exactes revues, image
effectivement utilisée, durées, preuves filtrées et état final du nettoyage et
de la production. Un succès isolé n'est pas une garantie de fiabilité durable,
mais il permet enfin de juger cette piste sur un téléchargement réel.
